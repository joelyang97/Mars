#requires -Version 5.1
# 本地数据库回归测试：自动从 .env.local 读取 POSTGRES_URL 注入 MARS_TEST_POSTGRES_URL，
# 绝不打印或泄露连接串。可用 -Packages 覆盖包路径，用 -Run 过滤单个用例（便于 TDD 快速回归）。
param(
    [string[]]$Packages = @(
        './services/api/internal/modules/auth',
        './services/api/internal/modules/calendar',
        './services/api/internal/modules/todo',
        './services/api/internal/modules/rss',
        './services/api/internal/modules/worldclock',
        './services/api/internal/modules/ledger'
    ),
    [string]$Run = ''
)

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not $env:MARS_TEST_POSTGRES_URL) {
    $envFile = Join-Path $root '.env.local'
    if (-not (Test-Path $envFile)) {
        throw '未设置 MARS_TEST_POSTGRES_URL 且未找到 .env.local'
    }
    $line = Get-Content -LiteralPath $envFile | Where-Object { $_ -match '^POSTGRES_URL=' } | Select-Object -First 1
    if (-not $line) {
        throw '.env.local 中未找到 POSTGRES_URL'
    }
    $env:MARS_TEST_POSTGRES_URL = ($line -replace '^POSTGRES_URL=', '').Trim().Trim('"').Trim("'")
}

$pkgList = @()
foreach ($p in $Packages) {
    foreach ($part in ($p -split ',')) {
        $trimmed = $part.Trim()
        if ($trimmed) { $pkgList += $trimmed }
    }
}

$goArgs = @('test', '-count=1')
if ($Run) {
    $goArgs += @('-run', $Run)
}
$goArgs += $pkgList

& go @goArgs
exit $LASTEXITCODE
