#Requires -Version 5.1
param(
    [switch]$UseBinary
)

$ErrorActionPreference = 'Stop'
Push-Location -LiteralPath $PSScriptRoot
try {
    if ($UseBinary) {
        $server = if ($env:OS -eq 'Windows_NT') { './webridge-server.exe' } else { './webridge-server' }
        if (-not (Test-Path -LiteralPath $server -PathType Leaf)) {
            throw "Missing $server. Build it with: go build -o $server ./apps/server"
        }
        & $server
    } else {
        if (-not (Get-Command go -CommandType Application -ErrorAction SilentlyContinue)) {
            throw 'Install Go or run start.ps1 -UseBinary with a compiled WeBridge server.'
        }
        & go run ./apps/server
    }
    exit $LASTEXITCODE
} finally {
    Pop-Location
}
