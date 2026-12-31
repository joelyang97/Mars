#requires -Version 5.1
# 初始化新建的 git worktree：从主仓库复制 .env.local（如目标缺失）并通过 pnpm install --offline
# 安装依赖，避免对 node_modules 创建 junction 触发 pnpm ERR_PNPM_UNSAFE_MODULES_DIR。
param(
    [string]$WorktreePath = (Split-Path -Parent $PSScriptRoot),
    [switch]$SkipEnvCopy,
    [switch]$SkipInstall
)

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$targetRoot = (Resolve-Path -LiteralPath $WorktreePath).Path
Set-Location $targetRoot

# 通过 git rev-parse --git-common-dir 定位主仓库根目录
$commonDirRaw = (git rev-parse --git-common-dir).Trim()
if ($LASTEXITCODE -ne 0 -or -not $commonDirRaw) {
    throw "无法解析 git common dir，请确认 $targetRoot 位于有效的 git worktree 内"
}
if ([System.IO.Path]::IsPathRooted($commonDirRaw)) {
    $commonDir = (Resolve-Path -LiteralPath $commonDirRaw).Path
} else {
    $commonDir = (Resolve-Path -LiteralPath (Join-Path $targetRoot $commonDirRaw)).Path
}
$mainRoot = Split-Path -Parent $commonDir

if (-not $SkipEnvCopy) {
    $srcEnv = Join-Path $mainRoot '.env.local'
    $dstEnv = Join-Path $targetRoot '.env.local'
    if ($mainRoot -ne $targetRoot -and (Test-Path -LiteralPath $srcEnv) -and -not (Test-Path -LiteralPath $dstEnv)) {
        Copy-Item -LiteralPath $srcEnv -Destination $dstEnv
        Write-Host "[worktree-setup] 已复制 .env.local 到 $targetRoot"
    } elseif (Test-Path -LiteralPath $dstEnv) {
        Write-Host "[worktree-setup] .env.local 已存在，跳过复制"
    } else {
        Write-Host "[worktree-setup] 未在主仓库找到 .env.local，跳过复制"
    }
}

if (-not $SkipInstall) {
    $nodeModules = Join-Path $targetRoot 'node_modules'
    if (Test-Path -LiteralPath $nodeModules) {
        $item = Get-Item -LiteralPath $nodeModules -Force
        if ($item.Attributes -band [System.IO.FileAttributes]::ReparsePoint) {
            throw "检测到 $nodeModules 为 junction/symlink，请先移除它，勿对 node_modules 创建目录联接"
        }
    }

    Write-Host "[worktree-setup] 执行 pnpm install --offline ..."
    pnpm install --offline
    if ($LASTEXITCODE -ne 0) {
        Write-Host "[worktree-setup] 离线缓存未命中，回退执行 pnpm install --prefer-offline ..."
        pnpm install --prefer-offline
        if ($LASTEXITCODE -ne 0) {
            exit $LASTEXITCODE
        }
    }
}

Write-Host "[worktree-setup] 完成：$targetRoot"
