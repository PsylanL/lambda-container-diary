# Container Diary: an AWS Lambda cold start and scaling demo in Go

Container Diary is a beginner example for learning how AWS Lambda runs your code. It is one Go function, about 200 lines, called through a Lambda Function URL. Every response reports whether the request was a cold start or a warm start, which execution environment served it, and how many requests that environment has handled. Send 20 requests at once and you can watch Lambda scale out and hit its concurrency limit.

It covers these topics: the execution environment lifecycle, the init phase, cold start and warm start, reuse of global variables and `/tmp`, concurrency and HTTP 429 throttling, the invocation context and timeout, and structured logs in CloudWatch Logs Insights. [REAL-RUN.md](REAL-RUN.md) explains a real session with real numbers, so you can learn from it without an AWS account.

Every call reports these values:

| What you see | Lambda concept it shows |
|---|---|
| `❄️ COLD start` vs `🔥 WARM start` | Execution environment lifecycle: the init phase runs once, then the environment is reused |
| A random container name ("Turbo Capybara") | Package-level vars live as long as the environment does. New names mean new environments |
| `times_invoked` | State persists between warm invocations (so don't rely on it, and don't leak it) |
| `guestbook_last_5` stored in `/tmp` | Ephemeral storage survives warm starts and disappears with the container |
| `ms_left_before_timeout`, `request_id` | The invocation `context` (deadline + metadata) |
| Many names under a burst | Scaling out: one environment handles one request at a time |
| JSON log line per visit | CloudWatch Logs + Logs Insights |

The function reads two optional query parameters:

| Parameter | Example | What it does |
|---|---|---|
| `name` | `?name=Sam` | Puts the name you choose in the greeting and signs the guestbook with it. Use your own name, a nickname, or anything up to 40 characters. Without it, you are "mysterious stranger". |
| `nap` | `?nap=300` | Sleeps 300 ms before answering, up to 10 seconds, so you can watch `ms_left_before_timeout` drop. |

Combine them with `&`, for example `?name=Sam&nap=300`.

Browsers also request `/favicon.ico` after every page load. The function answers that request with an empty 204 response and doesn't count it as a visit.

To see what a real session looks like before you deploy anything, read [A real run, step by step](REAL-RUN.md). It follows 43 requests through 11 execution environments, with times and numbers taken from CloudWatch Logs.

## Quick path with the scripts

If the function already exists in your project, two scripts handle building and uploading:

```powershell
.\build.ps1    # runs the tests and builds function.zip inside Docker. Needs only Docker Desktop.
.\deploy.ps1 -FunctionName container-diary -Region us-east-2 -AwsProfile default
```

`deploy.ps1` uploads the zip, waits for Lambda to finish updating, and makes one test call. The test call uses the name "World". Add `-Name` with any name to change it, for example `-Name Sam`. The sections below do the same steps by hand and also create the function.

---

## 1. Build (PowerShell on Windows)

```powershell
go mod tidy
$env:GOOS="linux"; $env:GOARCH="arm64"; $env:CGO_ENABLED="0"
go build -tags lambda.norpc -o bootstrap .
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED

# Windows zips don't keep the Linux "executable" bit, so use AWS's helper:
go install github.com/aws/aws-lambda-go/cmd/build-lambda-zip@latest
build-lambda-zip -o function.zip bootstrap
```

(macOS/Linux: `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap . && zip function.zip bootstrap`)

## 2. Deploy (AWS CLI)

```powershell
$fn = "container-diary"

# Execution role (lets the function write CloudWatch logs)
'{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}' | Out-File -Encoding ascii trust.json
$roleArn = aws iam create-role --role-name "$fn-role" --assume-role-policy-document file://trust.json --query Role.Arn --output text
aws iam attach-role-policy --role-name "$fn-role" --policy-arn arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole
Start-Sleep 10   # IAM role propagation

aws lambda create-function --function-name $fn `
  --runtime provided.al2023 --architectures arm64 --handler bootstrap `
  --zip-file fileb://function.zip --role $roleArn --timeout 5 --memory-size 128

# Public Function URL (demo only)
aws lambda create-function-url-config --function-name $fn --auth-type NONE
aws lambda add-permission --function-name $fn --statement-id url-public `
  --action lambda:InvokeFunctionUrl --principal "*" --function-url-auth-type NONE
aws lambda add-permission --function-name $fn --statement-id url-invoke `
  --action lambda:InvokeFunction --principal "*" --invoked-via-function-url

$url = aws lambda get-function-url-config --function-name $fn --query FunctionUrl --output text
```

> Easier path: create the function in the console, upload `function.zip`, then go to **Configuration → Function URL → Auth type NONE**. The console sets up the permissions for you.

## 3. Play with it

```powershell
$me = "Sam"   # change this to any name you like

# 1) Cold, then warm: same critter, and the counter goes up
irm "$url`?name=$me"
irm "$url`?name=$me&nap=400"

# 2) Scale-out: 20 parallel calls should spawn several new critters (PowerShell 7+)
1..20 | ForEach-Object -Parallel { (irm "$using:url`?name=bot$_").container.name } -ThrottleLimit 20 |
  Group-Object | Sort-Object Count -Descending | Format-Table Count, Name

# 3) Force cold starts: any config change retires the old environments
aws lambda update-function-configuration --function-name $fn --environment "Variables={BUMP=$(Get-Random)}"

# 4) Hit the timeout: the function's timeout is 5 s, so this gets killed mid-nap
irm "$url`?nap=8000"
```

Then open **CloudWatch → Logs Insights** on `/aws/lambda/container-diary`:

```
fields @timestamp, container, cold, invocation, visitor
| filter event = "visit"
| stats count(*) as hits by container, cold
```

Look for `Init Duration` in the `REPORT` lines. It only appears on cold starts.

## 4. Experiments worth trying

- **Move work into init**: add a `time.Sleep(2 * time.Second)` at package level and compare `Init Duration` against the warm request latency.
- **Memory = CPU**: redeploy with `--memory-size 1024` and compare cold-start times.
- **Provisioned Concurrency**: publish a version, set PC = 2, and notice that calls *never* report COLD (the environments were pre-initialized).
- **Reserved concurrency = 1**: rerun the burst and you'll get 429 throttles instead of new critters.

## 5. Clean up

```powershell
aws lambda delete-function-url-config --function-name $fn
aws lambda delete-function --function-name $fn
aws iam detach-role-policy --role-name "$fn-role" --policy-arn arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole
aws iam delete-role --role-name "$fn-role"
```

Run `go test -v` to see a simulated cold → warm sequence locally, no AWS needed.
