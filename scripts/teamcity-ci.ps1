$ErrorActionPreference = "Stop"
Set-Location -LiteralPath (Split-Path $PSScriptRoot -Parent)

$toolchain = $env:MARS_CI_TOOLCHAIN_DIR
if ($toolchain) {
    $env:Path = "$toolchain\go\bin;$toolchain\node;$toolchain\pnpm;$env:Path"
}

function Invoke-Check([string]$File, [string[]]$Arguments) {
    Write-Host "Running $File $($Arguments -join ' ')"
    & $File @Arguments
    if ($LASTEXITCODE -ne 0) {
        throw "$File exited with code $LASTEXITCODE"
    }
}

$package = Get-Content -LiteralPath package.json -Raw | ConvertFrom-Json
if ($package.packageManager -notmatch "^pnpm@([0-9]+\.[0-9]+\.[0-9]+)$") {
    throw "package.json must pin an exact pnpm version"
}
$expectedPnpm = $Matches[1]
$actualPnpm = & pnpm.cmd --version
if ($LASTEXITCODE -ne 0 -or $actualPnpm -ne $expectedPnpm) {
    throw "Install pnpm $expectedPnpm before running CI"
}

Write-Host "##teamcity[progressMessage 'Building and testing the Go API']"
Invoke-Check go.exe @("build", "./...")
Invoke-Check go.exe @("test", "./...")
Invoke-Check go.exe @("vet", "./...")

$env:CI = "true"
$env:NITRO_PRESET = "node-server"
Write-Host "##teamcity[progressMessage 'Installing locked web dependencies']"
Invoke-Check pnpm.cmd @("install", "--frozen-lockfile")
Write-Host "##teamcity[progressMessage 'Running web and SSR tests']"
Invoke-Check pnpm.cmd @("test:web")
Invoke-Check pnpm.cmd @("--filter", "@mars/web", "test:ssr")
