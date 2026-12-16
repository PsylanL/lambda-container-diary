# Uploads function.zip to the Lambda function, waits for the update, and runs one test call.
# The AWS CLI uses the credentials from `aws login`. Run build.ps1 first.

param(
    [string]$FunctionName = "myFirstFunct",
    [string]$Region = "us-east-2",
    [string]$Name = "Dylan"
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

if (-not (Test-Path function.zip)) { throw "function.zip is missing. Run .\build.ps1 first." }

"Uploading function.zip to $FunctionName in $Region"
aws lambda update-function-code --function-name $FunctionName --region $Region `
    --zip-file fileb://function.zip --query "{Sha256: CodeSha256, Size: CodeSize}" --output table
if ($LASTEXITCODE -ne 0) { throw "Upload failed." }

# Lambda rejects a second change or an invoke during an update, so wait for it to finish.
aws lambda wait function-updated --function-name $FunctionName --region $Region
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
aws lambda invoke --function-name $FunctionName --region $Region `
    --payload fileb://event.json out.json --query "{Status: StatusCode, Error: FunctionError}" --output table
Remove-Item event.json
if ($LASTEXITCODE -ne 0) { throw "Invoke failed." }

$response = Get-Content out.json -Raw -Encoding utf8 | ConvertFrom-Json
$response.body
