$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot
& node (Join-Path $PSScriptRoot 'node_modules\ts-node\dist\bin.js') (Join-Path $PSScriptRoot 'src\index.ts') --auto-detect
exit $LASTEXITCODE
