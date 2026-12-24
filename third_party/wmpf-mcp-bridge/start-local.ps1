param([string]$WorkspaceDir, [ValidatePattern('^wx[0-9a-f]{16}$')][string]$AppId)
$ErrorActionPreference = 'Stop'
$toolDir = $PSScriptRoot
$settings = Get-Content -LiteralPath (Join-Path $toolDir '.local\settings.json') -Raw | ConvertFrom-Json
$env:MCP_TOKEN = $settings.token
$env:MCP_PORT = '43827'
if ($AppId) { $env:WMPF_APP_ID = $AppId } else { Remove-Item Env:WMPF_APP_ID -ErrorAction SilentlyContinue }
if ($WorkspaceDir) {
    $resolvedWorkspace = (Resolve-Path -LiteralPath $WorkspaceDir).Path
    $projectDir = Split-Path (Split-Path (Split-Path $toolDir -Parent) -Parent) -Parent
    $relativeWorkspace = [System.IO.Path]::GetRelativePath($projectDir, $resolvedWorkspace)
    if ($relativeWorkspace -notmatch '^workspace_\d{8}\\\d+_[^\\]+(\\rounds\\[^\\]+)?$') {
        throw 'WorkspaceDir must be a dated target directory (or its round) under this project.'
    }
    $env:WMPF_WORKSPACE_DIR = $resolvedWorkspace
} else {
    Remove-Item Env:WMPF_WORKSPACE_DIR -ErrorAction SilentlyContinue
}
Set-Location -LiteralPath $toolDir
& $settings.node (Join-Path $toolDir 'dist\index.js')
exit $LASTEXITCODE
