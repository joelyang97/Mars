#requires -Version 5.1
<#
.SYNOPSIS
    本地同时启动 Mars Go API 与 Nuxt Web 开发服务。
.DESCRIPTION
    编译并运行 Go API（services/api/cmd/api），待 /healthz 就绪后启动 Nuxt 开发服务器，
    在当前终端合并输出 [api] / [web] 日志；按 Ctrl+C 或任一进程退出时自动清理双方进程树。
.EXAMPLE
    powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\dev.ps1
.EXAMPLE
    powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\dev.ps1 -Migrate -ApiPort 8081 -WebPort 3001
#>
[CmdletBinding()]
param(
    [int]$ApiPort = 8080,
    [int]$WebPort = 3000,
    [switch]$Migrate,
    [switch]$DisableRssPoll
)

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

function Invoke-NativeQuiet {
    param([string]$FilePath, [string[]]$Arguments = @())
    $previous = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try { & $FilePath @Arguments 2>&1 | Out-Null } finally { $ErrorActionPreference = $previous }
}

function Get-EnvValueFromFile {
    param([string]$Path, [string]$Key)
    if (-not (Test-Path $Path)) { return $null }
    foreach ($line in (Get-Content -Path $Path -Encoding UTF8)) {
        $trimmed = $line.Trim()
        if (-not $trimmed -or $trimmed.StartsWith('#')) { continue }
        if ($trimmed -match "^(?:export\s+)?$([regex]::Escape($Key))\s*=\s*(.*)$") {
            $value = $Matches[1].Trim()
            if ($value.StartsWith('"') -or $value.StartsWith("'")) {
                $end = $value.IndexOf($value[0], 1)
                if ($end -gt 0) {
                    return $value.Substring(1, $end - 1)
                }
            }
            return ($value -replace '(?:^|\s+)#.*$', '').TrimEnd()
        }
    }
    return $null
}

function Assert-PortFree {
    param([int]$Port, [string]$Label, [string]$HintFlag)
    $owners = Get-NetTCPConnection -LocalPort $Port -State Listen -ErrorAction SilentlyContinue |
        Select-Object -ExpandProperty OwningProcess -Unique
    foreach ($procId in $owners) {
        if ($procId -le 0) { continue }
        $existing = Get-Process -Id $procId -ErrorAction SilentlyContinue
        $name = if ($existing) { $existing.ProcessName } else { 'unknown' }
        throw "${Label}端口 $Port 已被占用 (pid=$procId, process=$name)；可先结束占用进程，或使用 $HintFlag 换端口。"
    }
}

function Start-ManagedProcess {
    param(
        [string]$FilePath,
        [string]$Arguments,
        [string]$WorkingDirectory,
        [string]$Tag,
        [ConsoleColor]$Color
    )
    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $FilePath
    $psi.Arguments = $Arguments
    $psi.WorkingDirectory = $WorkingDirectory
    $psi.UseShellExecute = $false
    $psi.CreateNoWindow = $true
    $psi.RedirectStandardOutput = $true
    $psi.RedirectStandardError = $true
    $psi.StandardOutputEncoding = [System.Text.Encoding]::UTF8
    $psi.StandardErrorEncoding = [System.Text.Encoding]::UTF8

    $proc = New-Object System.Diagnostics.Process
    $proc.StartInfo = $psi
    if (-not $proc.Start()) {
        throw "启动 $Tag 进程失败: $FilePath $Arguments"
    }
    return [pscustomobject]@{
        Tag       = $Tag
        Color     = $Color
        Process   = $proc
        OutTask   = $proc.StandardOutput.ReadLineAsync()
        ErrTask   = $proc.StandardError.ReadLineAsync()
        OutClosed = $false
        ErrClosed = $false
    }
}

function Drain-ManagedProcess {
    param($Entry)
    if (-not $Entry) { return }

    while (-not $Entry.OutClosed -and $Entry.OutTask -and $Entry.OutTask.IsCompleted) {
        $line = $Entry.OutTask.GetAwaiter().GetResult()
        if ($null -eq $line) {
            $Entry.OutClosed = $true
            $Entry.OutTask = $null
        } else {
            Write-Host ("[{0}] {1}" -f $Entry.Tag, $line) -ForegroundColor $Entry.Color
            $Entry.OutTask = $Entry.Process.StandardOutput.ReadLineAsync()
        }
    }

    while (-not $Entry.ErrClosed -and $Entry.ErrTask -and $Entry.ErrTask.IsCompleted) {
        $line = $Entry.ErrTask.GetAwaiter().GetResult()
        if ($null -eq $line) {
            $Entry.ErrClosed = $true
            $Entry.ErrTask = $null
        } else {
            Write-Host ("[{0}] {1}" -f $Entry.Tag, $line) -ForegroundColor $Entry.Color
            $Entry.ErrTask = $Entry.Process.StandardError.ReadLineAsync()
        }
    }
}

function Stop-ManagedProcess {
    param($Entry)
    if (-not $Entry -or -not $Entry.Process) { return }
    try {
        if (-not $Entry.Process.HasExited) {
            Invoke-NativeQuiet 'taskkill.exe' @('/PID', "$($Entry.Process.Id)", '/T', '/F')
            [void]$Entry.Process.WaitForExit(3000)
        }
    } catch {
        # 进程已退出时忽略
    } finally {
        $Entry.Process.Dispose()
    }
}

# ---- 1. 检查依赖与环境 ----
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw '未找到 go 命令，请确认 Go 1.25+ 已加入 PATH。'
}
$pnpmCmd = Get-Command pnpm.cmd -ErrorAction SilentlyContinue
if (-not $pnpmCmd) { $pnpmCmd = Get-Command pnpm -ErrorAction SilentlyContinue }
if (-not $pnpmCmd) {
    throw '未找到 pnpm 命令，请先安装 pnpm。'
}

$envLocal = Join-Path $root '.env.local'
if (-not (Test-Path $envLocal) -and -not $env:POSTGRES_URL) {
    throw '未找到 .env.local 且未设置 POSTGRES_URL。请先复制 .env.example 为 .env.local 并填写数据库连接。'
}

# 解析实际端口：显式传参优先，其次环境变量 / .env.local
$configuredAddr = if ($env:APP_ADDR) { $env:APP_ADDR } else { Get-EnvValueFromFile -Path $envLocal -Key 'APP_ADDR' }
$effectiveApiPort = $ApiPort
$bindHost = ''
if ($configuredAddr) {
    if ($configuredAddr -notmatch '^(\[[^\]]+\]|[^:]*):(\d+)$') {
        throw 'APP_ADDR 须包含端口，例如 127.0.0.1:8080 或 [::1]:8080。'
    }
    $bindHost = $Matches[1]
    if (-not $PSBoundParameters.ContainsKey('ApiPort')) {
        $effectiveApiPort = [int]$Matches[2]
    }
}
$effectiveWebPort = $WebPort

Assert-PortFree -Port $effectiveApiPort -Label 'Go API ' -HintFlag '-ApiPort'
Assert-PortFree -Port $effectiveWebPort -Label 'Nuxt Web ' -HintFlag '-WebPort'

# ---- 2. 配置子进程环境变量 ----
$env:GOTOOLCHAIN = 'local'
$env:APP_ADDR = "${bindHost}:$effectiveApiPort"
$apiHost = switch ($bindHost) {
    '' { '127.0.0.1' }
    '0.0.0.0' { '127.0.0.1' }
    '[::]' { '[::1]' }
    default { $bindHost }
}
$apiOrigin = "http://${apiHost}:$effectiveApiPort"
$env:NUXT_API_ORIGIN = $apiOrigin
$env:PORT = "$effectiveWebPort"
if ($DisableRssPoll) {
    $env:RSS_POLL_INTERVAL = '0'
}
if ($effectiveWebPort -ne 3000 -and -not (Test-Path Env:ALLOWED_ORIGINS) -and
    $null -eq (Get-EnvValueFromFile -Path $envLocal -Key 'ALLOWED_ORIGINS')) {
    $env:ALLOWED_ORIGINS = "http://localhost:$effectiveWebPort,http://127.0.0.1:$effectiveWebPort"
}

# ---- 3. 构建 Go API（避免 go run 产生孤儿临时进程占端口） ----
$devDir = Join-Path $root '.cache\dev'
New-Item -ItemType Directory -Force -Path $devDir | Out-Null
$apiExe = Join-Path $devDir 'api.exe'

Write-Host '==> 编译 Go API...' -ForegroundColor White
& go build -o $apiExe ./services/api/cmd/api
if ($LASTEXITCODE -ne 0) {
    throw 'Go API 编译失败。'
}

if ($Migrate) {
    Write-Host '==> 执行数据库迁移...' -ForegroundColor White
    & $apiExe migrate
    if ($LASTEXITCODE -ne 0) {
        throw '数据库迁移失败。'
    }
}

# ---- 4. 启动 Go API 与 Nuxt Web ----
$apiEntry = $null
$webEntry = $null
$exitCode = 0

try {
    Write-Host "==> 启动 Go API ($apiOrigin)..." -ForegroundColor Cyan
    $apiEntry = Start-ManagedProcess `
        -FilePath $apiExe `
        -Arguments 'serve' `
        -WorkingDirectory $root `
        -Tag 'api' `
        -Color ([ConsoleColor]::Cyan)

    # 等待 Go API /healthz 就绪（最多 20 秒），期间实时输出日志
    $healthUrl = "$apiOrigin/healthz"
    $apiReady = $false
    $deadline = [DateTime]::UtcNow.AddSeconds(20)
    while ([DateTime]::UtcNow -lt $deadline) {
        Drain-ManagedProcess $apiEntry
        if ($apiEntry.Process.HasExited) {
            Drain-ManagedProcess $apiEntry
            throw "Go API 启动失败并提前退出（exit=$($apiEntry.Process.ExitCode)）。"
        }
        try {
            $resp = Invoke-WebRequest -Uri $healthUrl -UseBasicParsing -TimeoutSec 1 -ErrorAction Stop
            if ($resp.StatusCode -eq 200) {
                $apiReady = $true
                break
            }
        } catch {
            Start-Sleep -Milliseconds 150
        }
    }
    if (-not $apiReady) {
        throw "等待 Go API 就绪超时: $healthUrl"
    }

    Write-Host "==> 启动 Nuxt Web (http://localhost:$effectiveWebPort)..." -ForegroundColor Green
    $webCommand = $pnpmCmd.Source
    $webArgs = "--filter @mars/web exec nuxt dev --port $effectiveWebPort"
    switch ([System.IO.Path]::GetExtension($webCommand)) {
        { $_ -in '.cmd', '.bat' } {
            $webArgs = "/d /c `"`"$webCommand`" $webArgs`""
            $webCommand = if ($env:ComSpec) { $env:ComSpec } else { 'cmd.exe' }
        }
        '.ps1' {
            $webArgs = "-NoProfile -ExecutionPolicy Bypass -File `"$webCommand`" $webArgs"
            $webCommand = (Get-Process -Id $PID).Path
        }
    }
    $webEntry = Start-ManagedProcess `
        -FilePath $webCommand `
        -Arguments $webArgs `
        -WorkingDirectory $root `
        -Tag 'web' `
        -Color ([ConsoleColor]::Green)

    Write-Host ''
    Write-Host '==> 本地开发环境已启动（按 Ctrl+C 同时停止前后端）' -ForegroundColor White
    Write-Host "    Web: http://localhost:$effectiveWebPort" -ForegroundColor Green
    Write-Host "    API: $apiOrigin" -ForegroundColor Cyan
    Write-Host ''

    while ($true) {
        Drain-ManagedProcess $apiEntry
        Drain-ManagedProcess $webEntry

        if ($apiEntry.Process.HasExited) {
            Start-Sleep -Milliseconds 100
            Drain-ManagedProcess $apiEntry
            $exitCode = $apiEntry.Process.ExitCode
            Write-Host "==> Go API 已退出 (exit=$exitCode)，正在停止 Nuxt Web..." -ForegroundColor Yellow
            break
        }
        if ($webEntry.Process.HasExited) {
            Start-Sleep -Milliseconds 100
            Drain-ManagedProcess $webEntry
            $exitCode = $webEntry.Process.ExitCode
            Write-Host "==> Nuxt Web 已退出 (exit=$exitCode)，正在停止 Go API..." -ForegroundColor Yellow
            break
        }
        Start-Sleep -Milliseconds 50
    }
} finally {
    Write-Host ''
    Write-Host '==> 正在清理本地服务进程...' -ForegroundColor Yellow
    Stop-ManagedProcess $webEntry
    Stop-ManagedProcess $apiEntry
    Write-Host '==> 已停止 Go API 与 Nuxt Web。' -ForegroundColor Yellow
}

if ($exitCode -ne 0) {
    exit $exitCode
}
