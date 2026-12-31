#requires -Version 5.1
# 发布前一致性自检：校验根目录与前端 package.json 版本号、CHANGELOG.md 章节、
# git 工作区干净状态（杜绝遗漏 untracked 文件），以及 -ldflags 注入的 api version。
param(
    [Parameter(Mandatory = $true)]
    [string]$Version,
    [switch]$AllowDirty,
    [switch]$SkipBinaryCheck
)

$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$ver = $Version.Trim() -replace '^v', ''
if ($ver -notmatch '^\d+\.\d+\.\d+$') {
    throw "版本号格式无效：$Version（期望如 0.3.10 或 v0.3.10）"
}
$tag = "v$ver"
$errors = New-Object System.Collections.Generic.List[string]

# 1. 校验 package.json 与 apps/web/package.json 版本一致
foreach ($rel in @('package.json', 'apps/web/package.json')) {
    $pkgPath = Join-Path $root $rel
    if (-not (Test-Path -LiteralPath $pkgPath)) {
        $errors.Add("缺少文件：$rel")
        continue
    }
    $pkg = Get-Content -LiteralPath $pkgPath -Raw -Encoding UTF8 | ConvertFrom-Json
    if ($pkg.version -ne $ver) {
        $errors.Add("$rel version 为 '$($pkg.version)'，期望 '$ver'")
    } else {
        Write-Host "[ok] $rel version = $ver"
    }
}

# 2. 校验 CHANGELOG.md 包含对应版本章节
$changelogPath = Join-Path $root 'CHANGELOG.md'
if (-not (Test-Path -LiteralPath $changelogPath)) {
    $errors.Add('缺少文件：CHANGELOG.md')
} else {
    $escaped = [regex]::Escape($ver)
    $pattern = "(?m)^## \[$escaped\] - \d{4}-\d{2}-\d{2}\r?$"
    $changelog = Get-Content -LiteralPath $changelogPath -Raw -Encoding UTF8
    if ($changelog -notmatch $pattern) {
        $errors.Add("CHANGELOG.md 缺少 '## [$ver] - YYYY-MM-DD' 章节")
    } else {
        Write-Host "[ok] CHANGELOG.md 包含 [$ver] 发布章节"
    }
}

# 3. 校验工作区干净（无未提交修改或遗漏的 untracked 文件）
if (-not $AllowDirty) {
    $porcelain = @(git status --porcelain)
    if ($LASTEXITCODE -ne 0) {
        $errors.Add('git status --porcelain 执行失败')
    } elseif ($porcelain.Count -gt 0) {
        $errors.Add("工作区不干净（存在未提交或未跟踪文件）：`n" + ($porcelain -join "`n"))
    } else {
        Write-Host '[ok] git 工作区干净（无未提交或未跟踪文件）'
    }
}

# 4. 校验 -ldflags 注入的 api version 与目标 tag 一致
if (-not $SkipBinaryCheck) {
    $cacheDir = Join-Path $root '.cache'
    if (-not (Test-Path -LiteralPath $cacheDir)) {
        New-Item -ItemType Directory -Path $cacheDir | Out-Null
    }
    $tmpBin = Join-Path $cacheDir "api-release-check-$ver.exe"
    try {
        go build -ldflags "-X github.com/joelabx/mars/services/api/internal/buildinfo.Version=$tag" -o $tmpBin ./services/api/cmd/api
        if ($LASTEXITCODE -ne 0) {
            $errors.Add('go build 注入版本号失败')
        } else {
            $actual = (& $tmpBin version).Trim()
            if ($actual -ne $tag) {
                $errors.Add("api version 输出为 '$actual'，期望 '$tag'")
            } else {
                Write-Host "[ok] api version = $actual"
            }
        }
    } finally {
        if (Test-Path -LiteralPath $tmpBin) {
            Remove-Item -LiteralPath $tmpBin -Force
        }
    }
}

if ($errors.Count -gt 0) {
    Write-Host ''
    Write-Host '[release-check] 发现以下阻塞项：' -ForegroundColor Red
    foreach ($e in $errors) {
        Write-Host "  - $e" -ForegroundColor Red
    }
    exit 1
}

Write-Host "[release-check] 全部通过：$tag" -ForegroundColor Green
