#requires -Version 5.1
# 端到端冒烟测试：起服务 → 建临时账号 → 断言 → 清理临时账号。
# 依赖已启动的本地 Postgres 与仓库根目录的 .env.local。
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [System.Text.Encoding]::UTF8

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$env:GOPATH = Join-Path $root '.cache\go'
$env:GOCACHE = Join-Path $root '.cache\go-build'
$env:GOMODCACHE = Join-Path $root '.cache\go-mod'
$env:GOTOOLCHAIN = 'local'
# 冒烟要发多次登录请求，放宽 IP 维度；账号维度保持默认，用来验证 429
$env:LOGIN_IP_LIMIT = '100'
$env:APP_ENV = 'dev'
$env:COOKIE_NAME = 'mars_sid'
$env:COOKIE_SECURE = 'false'
$env:RSS_POLL_INTERVAL = '0'
$env:FX_POLL_INTERVAL = '0'
$env:ALLOWED_ORIGINS = 'http://smoke-allowlist.invalid'
$env:TRUSTED_PROXIES = '127.0.0.1,::1'
$env:NUXT_TRUSTED_PROXIES = ''
if (-not $env:GOPROXY) { $env:GOPROXY = 'https://goproxy.cn,direct' }

# Windows PowerShell 5.1 会把原生命令写到 stderr 的内容包成 ErrorRecord；只要发生重定向
# （`2>&1`、`2>$null` 都算），`$ErrorActionPreference = 'Stop'` 就直接终止脚本，pwsh 7 则不会。
# “允许失败、只看其余断言”的原生调用统一走这里，免得换个 shell 结果就不同。
function Invoke-NativeQuiet {
    param([string]$FilePath, [string[]]$Arguments = @())
    $previous = $ErrorActionPreference
    $ErrorActionPreference = 'Continue'
    try { & $FilePath @Arguments 2>&1 | Out-Null } finally { $ErrorActionPreference = $previous }
}

$runID = [guid]::NewGuid().ToString('N')
$cacheDir = [System.IO.Path]::GetFullPath((Join-Path $root '.cache'))
$binDir = Join-Path $cacheDir "smoke-$runID"
New-Item -ItemType Directory -Force -Path $binDir | Out-Null
$exe = Join-Path $binDir 'api.exe'
# 默认 8080；已被其他程序占用时可用 $env:SMOKE_PORT 换一个
$port = if ($env:SMOKE_PORT) { [int]$env:SMOKE_PORT } else { 8080 }
$env:APP_ADDR = ":$port"
$base = "http://127.0.0.1:$port"
$respFile = Join-Path $binDir 'resp.json'
$cookieJar = Join-Path $binDir 'cookies.txt'
Remove-Item $respFile, $cookieJar -ErrorAction SilentlyContinue

$alphabet = 'abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789'
$password = -join (1..24 | ForEach-Object { $alphabet[(Get-Random -Maximum $alphabet.Length)] })
$email = "smoke-$runID@mars.local"
$created = $false
$proc = $null
$webProc = $null
$webPort = if ($env:SMOKE_WEB_PORT) { [int]$env:SMOKE_WEB_PORT } else { 3001 }
$webBase = "http://127.0.0.1:$webPort"
$env:NUXT_API_ORIGIN = $base
$env:NITRO_HOST = '127.0.0.1'
$env:NITRO_PORT = "$webPort"

try {
Write-Host '== build =='
go build -o $exe ./services/api/cmd/api
if ($LASTEXITCODE -ne 0) { throw 'build failed' }
& pnpm.cmd build:web
if ($LASTEXITCODE -ne 0) { throw 'frontend build failed' }

Write-Host '== user-create =='
$password | & $exe user-create --email $email --name 'Dev Test' --password-stdin
if ($LASTEXITCODE -ne 0) { throw 'user-create failed' }
$created = $true

Write-Host '== 清理旧实例 =='
# 端口被上一轮遗留的实例占用时，新进程会绑定失败，请求会打到旧二进制上，
# 测试结果会“看起来在跑但测的是旧代码”。这里只清理自己的进程，其他进程直接报错。
$stale = Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue |
    Select-Object -ExpandProperty OwningProcess -Unique
$smokeExePattern = '^' + [regex]::Escape($cacheDir) + '\\smoke-[a-f0-9]{32}\\api\.exe$'
foreach ($procId in $stale) {
    $existing = Get-Process -Id $procId -ErrorAction SilentlyContinue
    if (-not $existing) { continue }  # 进程刚退出，端口即将释放
    if ($existing.Path -match $smokeExePattern) {
        Invoke-NativeQuiet 'taskkill.exe' @('/PID', "$procId", '/T', '/F')
        Write-Host "  已清理旧实例 pid=$procId"
    } else {
        throw "端口 $port 被其他进程占用: pid=$procId $($existing.ProcessName)；可用 `$env:SMOKE_PORT 换端口"
    }
}
for ($i = 0; $i -lt 20; $i++) {
    if (-not (Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue)) { break }
    Start-Sleep -Milliseconds 250
}
$webBusy = Get-NetTCPConnection -LocalPort $webPort -State Listen -ErrorAction SilentlyContinue |
    Select-Object -ExpandProperty OwningProcess -Unique
foreach ($procId in $webBusy) {
    $existingWeb = Get-Process -Id $procId -ErrorAction SilentlyContinue
    if ($existingWeb) {
        throw "前端端口 $webPort 被其他进程占用: pid=$procId $($existingWeb.ProcessName)；可用 `$env:SMOKE_WEB_PORT 换端口"
    }
}

$outLog = Join-Path $binDir 'api.out.log'
$errLog = Join-Path $binDir 'api.err.log'
Remove-Item $outLog, $errLog -ErrorAction SilentlyContinue

Write-Host '== serve =='
$proc = Start-Process -FilePath $exe -ArgumentList 'serve' -WorkingDirectory $root -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput $outLog -RedirectStandardError $errLog
$webProc = Start-Process -FilePath (Get-Command node.exe).Source -ArgumentList '.output/server/index.mjs' `
    -WorkingDirectory (Join-Path $root 'apps\web') -PassThru -WindowStyle Hidden `
    -RedirectStandardOutput (Join-Path $binDir 'web.out.log') -RedirectStandardError (Join-Path $binDir 'web.err.log')

$results = New-Object System.Collections.ArrayList
function Check([string]$name, $ok, $detail = '') {
    if ($ok) { [void]$results.Add("PASS  $name") } else { [void]$results.Add("FAIL  $name  ($detail)") }
}
function Invoke-Curl {
    param([string]$Method, [string]$Path, [string]$Body, [string[]]$Headers, [switch]$Jar, [string]$BaseURL = $base)
    Remove-Item $respFile -ErrorAction SilentlyContinue
    $a = @('-s', '--max-time', '10', '-o', $respFile, '-w', '%{http_code}', '-X', $Method, "$BaseURL$Path")
    if ($Body) {
        # PS 5.1 传参会吞掉内嵌双引号，所以 body 一律走文件
        $reqFile = Join-Path $binDir 'req.json'
        [System.IO.File]::WriteAllText($reqFile, $Body, (New-Object System.Text.UTF8Encoding($false)))
        $a += @('-H', 'Content-Type: application/json', '--data-binary', "@$reqFile")
    }
    if ($Headers) { foreach ($h in $Headers) { $a += @('-H', $h) } }
    if ($Jar) { $a += @('-b', $cookieJar, '-c', $cookieJar) }
    $code = (& curl.exe @a) -join ''
    $content = ''
    if (Test-Path $respFile) { $content = Get-Content $respFile -Raw -ErrorAction SilentlyContinue }
    return [pscustomobject]@{ Status = [int]$code; Body = [string]$content }
}
function Json-Body([string]$e, [string]$p) { "{`"email`":`"$e`",`"password`":`"$p`"}" }

    $ready = $false
    for ($i = 0; $i -lt 60; $i++) {
        Start-Sleep -Milliseconds 250
        $h = Invoke-Curl -Method GET -Path '/healthz'
        if ($h.Status -eq 200) { $ready = $true; break }
    }
    if (-not $ready) { throw "server not ready; stderr: $(Get-Content $errLog -Raw -ErrorAction SilentlyContinue)" }
    $webReady = $false
    for ($index = 0; $index -lt 60; $index++) {
        $response = Invoke-Curl -Method GET -Path '/api/auth/me' -BaseURL $webBase
        if ($response.Status -eq 401) { $webReady = $true; break }
        Start-Sleep -Milliseconds 250
    }
    if (-not $webReady) { throw 'frontend proxy not ready' }

    $r = Invoke-Curl -Method GET -Path '/api/auth/me'
    Check '未登录 /me 返回 401' ($r.Status -eq 401) $r.Status

    $r = Invoke-Curl -Method POST -Path '/api/auth/login' -Body (Json-Body $email 'definitely-wrong-1')
    Check '错误密码 401 + invalid_credentials' (($r.Status -eq 401) -and ($r.Body -match 'invalid_credentials')) "$($r.Status) $($r.Body)"

    $r = Invoke-Curl -Method POST -Path '/api/auth/login' -Body (Json-Body 'nobody@mars.local' 'definitely-wrong-1')
    Check '未知账号与错误密码响应一致' (($r.Status -eq 401) -and ($r.Body -match 'invalid_credentials')) "$($r.Status) $($r.Body)"

    $r = Invoke-Curl -Method POST -Path '/api/auth/login' -Body (Json-Body $email $password) -Jar
    Check '登录成功 200' ($r.Status -eq 200) "$($r.Status)"
    $jarText = Get-Content $cookieJar -Raw -ErrorAction SilentlyContinue
    $sidLine = ($jarText -split "`n" | Where-Object { $_ -match 'mars_sid' } | Select-Object -First 1)
    $sid = if ($sidLine) { ($sidLine.TrimEnd() -split "`t")[-1] } else { '' }
    Check '响应体不含会话明文' ($sid -and (-not $r.Body.Contains($sid)))
    Check '下发 mars_sid cookie' ($null -ne $sidLine) ''
    Check 'cookie 带 HttpOnly 标记' ($sidLine -like '#HttpOnly_*')
    Check 'cookie 路径为 /' ($sidLine -match "`t/`t")

    $r = Invoke-Curl -Method GET -Path '/api/auth/me' -Jar
    Check '已登录 /me 200' ($r.Status -eq 200) "$($r.Status) $($r.Body)"
    Check '/me 返回正确邮箱' ($r.Body -match [regex]::Escape($email)) $r.Body
    Check '/me 不泄露 password_hash' (-not ($r.Body -match 'password')) $r.Body

    $todoBody = '{"kind":"recurring","title":"smoke-monthly","note":"","startDate":"2026-12-01","recurrence":{"type":"monthly_last_day"}}'
    $r = Invoke-Curl -Method POST -Path '/api/todo/items' -Body $todoBody -Jar
    $todoId = ''
    if ($r.Status -eq 201 -and $r.Body) {
        try { $todoId = ($r.Body | ConvertFrom-Json).item.id } catch {}
    }
    Check '新建周期待办 201' (($r.Status -eq 201) -and [bool]$todoId) "$($r.Status) $($r.Body)"
    $r = Invoke-Curl -Method GET -Path '/api/todo/recurring' -Jar
    Check '周期规则列表可见新建项' (($r.Status -eq 200) -and ($r.Body -match 'smoke-monthly')) "$($r.Status)"
    if ($todoId) {
        $r = Invoke-Curl -Method DELETE -Path "/api/todo/items/$todoId" -Jar
        Check '删除周期待办 204' ($r.Status -eq 204) "$($r.Status)"
    } else {
        Check '删除周期待办 204' $false 'create failed'
    }

    $r = Invoke-Curl -Method POST -Path '/api/auth/login' -Body (Json-Body $email $password) `
        -BaseURL $webBase -Headers @("Origin: $webBase")
    Check '经 Nitro 反代的同源写请求放行' ($r.Status -eq 200) "$($r.Status) $($r.Body)"

    $r = Invoke-Curl -Method POST -Path '/api/auth/login' -Body (Json-Body $email $password) -Headers @('Origin: http://evil.example')
    Check '跨站 Origin 被拒 403' ($r.Status -eq 403) $r.Status

    $r = Invoke-Curl -Method POST -Path '/api/auth/logout' -Jar
    Check '登出 204' ($r.Status -eq 204) $r.Status
    $r = Invoke-Curl -Method GET -Path '/api/auth/me' -Jar
    Check '登出后 /me 401' ($r.Status -eq 401) $r.Status

    $statuses = @()
    for ($i = 0; $i -lt 6; $i++) {
        $rr = Invoke-Curl -Method POST -Path '/api/auth/login' -Body (Json-Body 'ratelimit@mars.local' 'definitely-wrong-1')
        $statuses += $rr.Status
    }
    Check '连续失败触发 429' ($statuses -contains 429) ($statuses -join ',')

    Start-Sleep -Milliseconds 400
    $logPaths = @($outLog, $errLog, (Join-Path $binDir 'web.out.log'), (Join-Path $binDir 'web.err.log'))
    $logs = ($logPaths | ForEach-Object { Get-Content -LiteralPath $_ -Raw -ErrorAction SilentlyContinue }) -join "`n"
    Check '服务日志不含明文密码' (-not ($logs.Contains($password)))
    # 取不到 token 本身就是失败，不能让这条断言在缺少样本时空转。
    Check '服务日志不含会话明文' ($sid -and (-not $logs.Contains($sid)))
}
finally {
    foreach ($started in @($webProc, $proc)) {
        if ($started -and -not $started.HasExited) {
            Stop-Process -InputObject $started -Force -ErrorAction SilentlyContinue
            [void]$started.WaitForExit(3000)
        }
    }
    if ($created) { Invoke-NativeQuiet $exe @('user-delete', '--email', $email, '--yes') }
    if ([System.IO.Path]::GetDirectoryName([System.IO.Path]::GetFullPath($binDir)) -eq $cacheDir -and
        [System.IO.Path]::GetFileName($binDir) -eq "smoke-$runID") {
        Remove-Item -LiteralPath $binDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}

Write-Host ''
$results | ForEach-Object { Write-Host $_ }
$failed = @($results | Where-Object { $_ -like 'FAIL*' }).Count
Write-Host ''
Write-Host "结果: $($results.Count - $failed)/$($results.Count) 通过"
if ($failed -gt 0) { exit 1 }
