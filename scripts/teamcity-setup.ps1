$ErrorActionPreference = "Stop"
Set-Location -LiteralPath (Split-Path $PSScriptRoot -Parent)

$toolchain = $env:MARS_CI_TOOLCHAIN_DIR
if (-not $toolchain -or -not [IO.Path]::IsPathRooted($toolchain)) {
    throw "Set MARS_CI_TOOLCHAIN_DIR to an absolute build-local directory"
}

$goDirective = Select-String -LiteralPath go.mod -Pattern '^go\s+([0-9]+\.[0-9]+\.[0-9]+)\s*$'
if (-not $goDirective) {
    throw "go.mod must pin an exact Go version"
}
$goVersion = $goDirective.Matches[0].Groups[1].Value
$package = Get-Content -LiteralPath package.json -Raw | ConvertFrom-Json
if ($package.engines.node -notmatch '\^(24\.[0-9]+\.[0-9]+)') {
    throw "package.json engines.node must declare a Node 24.x baseline version"
}
$nodeVersion = $Matches[1]
if ($package.packageManager -notmatch '^pnpm@[0-9]+\.[0-9]+\.[0-9]+$') {
    throw "package.json must pin an exact pnpm version"
}

$windowsTar = Join-Path $env:SystemRoot "System32\tar.exe"

function Install-Archive([string]$Name, [string]$Uri) {
    $destination = Join-Path $toolchain $Name
    $archive = Join-Path $toolchain "$Name.zip"
    New-Item -ItemType Directory -Path $destination -Force | Out-Null
    Invoke-WebRequest -Uri $Uri -UseBasicParsing -OutFile $archive
    & $windowsTar -xf $archive -C $destination --strip-components 1
    if ($LASTEXITCODE -ne 0) {
        throw "Could not extract $archive"
    }
    Remove-Item -LiteralPath $archive
}

$ProgressPreference = "SilentlyContinue"
Write-Host "##teamcity[progressMessage 'Installing Go $goVersion']"
Install-Archive "go" "https://go.dev/dl/go$goVersion.windows-amd64.zip"

Write-Host "##teamcity[progressMessage 'Installing Node.js $nodeVersion']"
Install-Archive "node" "https://nodejs.org/dist/v$nodeVersion/node-v$nodeVersion-win-x64.zip"

Write-Host "##teamcity[progressMessage 'Installing $($package.packageManager)']"
$npm = Join-Path $toolchain "node\npm.cmd"
$pnpmPrefix = Join-Path $toolchain "pnpm"
$npmCache = Join-Path $toolchain "npm-cache"
& $npm install --global --prefix $pnpmPrefix --cache $npmCache --no-audit --no-fund $package.packageManager
if ($LASTEXITCODE -ne 0) {
    throw "Could not install $($package.packageManager)"
}
Write-Host "##teamcity[buildStatus text='{build.status.text}, Go $goVersion, Node.js $nodeVersion, $($package.packageManager) ready']"
