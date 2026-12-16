# Tests the code, compiles it for Lambda on arm64, and packs it into function.zip.
# Go runs inside a throwaway Docker container, so Windows needs only Docker Desktop.
# The gomodcache volume keeps downloaded Go modules between runs, so later builds are faster.

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

docker info *> $null
if ($LASTEXITCODE -ne 0) { throw "Docker is not running. Start Docker Desktop and try again." }

# Go 1.24 and build-lambda-zip v1.52.0 work together. The newest build-lambda-zip needs Go 1.26.
$script = @'
set -e
go mod tidy
go test -v ./...
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -tags lambda.norpc -o bootstrap .
go install github.com/aws/aws-lambda-go/cmd/build-lambda-zip@v1.52.0
build-lambda-zip -o function.zip bootstrap
'@
# Git on Windows can check this file out with CRLF line endings, and sh fails on the extra `r.
$script = $script -replace "`r", ""

docker run --rm -v "${PSScriptRoot}:/src" -v gomodcache:/go/pkg/mod -w /src golang:1.24 sh -c $script
if ($LASTEXITCODE -ne 0) { throw "Build failed. Read the output above." }

$zip = Get-Item function.zip
"Built function.zip, $([math]::Round($zip.Length / 1MB, 1)) MB"
