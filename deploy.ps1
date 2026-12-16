# Uploads function.zip to the Lambda function, waits for the update, and runs one test call.
# The AWS CLI uses the credentials saved by `aws login --profile <name>`. Run build.ps1 first.
# Example: .\deploy.ps1 -FunctionName container-diary -Region us-east-2 -AwsProfile default

param(
    [string]$FunctionName = "container-diary",
    [string]$Region = "us-east-2",
    [string]$AwsProfile = "default",
    [string]$Name = "World"
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

if (-not (Test-Path function.zip)) { throw "function.zip is missing. Run .\build.ps1 first." }

# Every AWS CLI call below gets these arguments.
$aws = @("--region", $Region, "--profile", $AwsProfile)

# The aws login session lasts up to 12 hours. Check it first so an expired session gives a clear message.
aws sts get-caller-identity @aws --query Account --output text *> $null
if ($LASTEXITCODE -ne 0) { throw "The '$AwsProfile' profile has no valid session. Run: aws login --profile $AwsProfile" }

"Uploading function.zip to $FunctionName in $Region with profile $AwsProfile"
aws lambda update-function-code --function-name $FunctionName @aws `
    --zip-file fileb://function.zip --query "{Sha256: CodeSha256, Size: CodeSize}" --output table
if ($LASTEXITCODE -ne 0) { throw "Upload failed." }

# Lambda rejects a second change or an invoke during an update, so wait for it to finish.
aws lambda wait function-updated --function-name $FunctionName @aws
if ($LASTEXITCODE -ne 0) { throw "The function did not finish updating." }

# The handler expects a Function URL event, so the test call sends that shape.
$testEvent = @{
    version               = "2.0"
    rawPath               = "/"
    queryStringParameters = @{ name = $Name }
    requestContext        = @{ http = @{ method = "GET"; path = "/" } }
} | ConvertTo-Json -Depth 5 -Compress
[IO.File]::WriteAllText("$PSScriptRoot\event.json", $testEvent)

"Calling $FunctionName with name=$Name"
aws lambda invoke --function-name $FunctionName @aws `
    --payload fileb://event.json out.json --query "{Status: StatusCode, Error: FunctionError}" --output table
Remove-Item event.json
if ($LASTEXITCODE -ne 0) { throw "Invoke failed." }

$response = Get-Content out.json -Raw -Encoding utf8 | ConvertFrom-Json
$response.body
