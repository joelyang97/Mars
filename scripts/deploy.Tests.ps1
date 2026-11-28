#requires -Version 5.1
Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"
. "$PSScriptRoot/deploy.ps1"
$root = Split-Path $PSScriptRoot -Parent
$testRoot = Join-Path $root (".cache/deploy-tests-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $testRoot | Out-Null
$script:checks = 0
function Assert([bool]$Condition, [string]$Message) {
    if (-not $Condition) { throw "FAIL: $Message" }
    $script:checks++
}
function Assert-Throws([scriptblock]$Action, [string]$Message) {
    $caught = $false
    try { & $Action } catch { $caught = $true }
    Assert $caught $Message
}
try {
    $path = Join-Path $testRoot "parse.env"
    [IO.File]::WriteAllText($path, "# comment`nVALUE= a=b # literal `nPAYLOAD=`$(bad); 'x'`n")
    $parsed = Read-DeployEnv $path
    Assert ($parsed.VALUE -eq " a=b # literal ") "literal env whitespace and equals preserved"
    Assert ($parsed.PAYLOAD -eq "`$(bad); 'x'") "shell syntax remains literal data"
    [IO.File]::WriteAllText($path, "X=1`nX=2`n")
    Assert-Throws { Read-DeployEnv $path } "duplicate env keys rejected"
    [IO.File]::WriteAllText($path, "export X=1`n")
    Assert-Throws { Read-DeployEnv $path } "shell export syntax rejected"
    [IO.File]::WriteAllText($path, "X=a" + [char]0 + "b`n")
    Assert-Throws { Read-DeployEnv $path } "NUL rejected"
    Assert ((Quote-Shell "a'b") -eq ("'a'" + '"' + "'" + '"' + "'b'")) "POSIX single quote escaping"
    Assert ((Quote-NativeArgument 'C:\space here\') -eq '"C:\space here\\"') "Windows trailing slash escaping"
    Assert ((Quote-NativeArgument 'a"b') -eq '"a\"b"') "Windows embedded quote escaping"
    $encoded = ConvertTo-SystemdEnv @{ X='a"b\c$HOME%literal' } @("X")
    Assert ($encoded -eq ('X="a\"b\\c$HOME%literal"' + "`n")) "systemd env quoting without interpolation"
    $valid = Read-DeployEnv (Join-Path $root ".env.deploy.example")
    Assert-DeployConfig $valid
    $script:checks++
    Assert ($valid.DEPLOY_VERIFY_PUBLIC -ceq "true") "template enables public HTTPS verification"
    $defaultPublic = $valid.Clone()
    $defaultPublic.Remove("DEPLOY_VERIFY_PUBLIC")
    Assert-DeployConfig $defaultPublic
    Assert ($defaultPublic.DEPLOY_VERIFY_PUBLIC -ceq "true") "missing public verification setting defaults on"
    $localOnly = $valid.Clone(); $localOnly.DEPLOY_VERIFY_PUBLIC = "false"
    Assert-DeployConfig $localOnly
    Assert ($localOnly.DEPLOY_VERIFY_PUBLIC -ceq "false") "explicit public verification false accepted"
    foreach ($change in @(@{APP_ENV="dev"}, @{COOKIE_SECURE="false"}, @{COOKIE_NAME="ordinary"}, @{APP_ADDR="0.0.0.0:8080"}, @{NITRO_HOST="0.0.0.0"}, @{INSTALL_DIR="/opt/a/../b"}, @{SERVICE_USER="root"}, @{SSH_HOST="host;evil"}, @{NUXT_TRUSTED_PROXIES="0.0.0.0/0"}, @{NUXT_API_ORIGIN="http://outside:8080"}, @{NITRO_PORT="8080"}, @{UNKNOWN="1"}, @{DEPLOY_VERIFY_PUBLIC="yes"}, @{DEPLOY_VERIFY_PUBLIC=""}, @{DEPLOY_VERIFY_PUBLIC="TRUE"})) {
        $bad = $valid.Clone()
        foreach ($key in $change.Keys) { $bad[$key] = $change[$key] }
        Assert-Throws { Assert-DeployConfig $bad } ("invalid configuration rejected: " + ($change.Keys -join ","))
    }
    # Real native boundary checks: nonzero exit and inherited production env isolation.
    $ps = Join-Path $PSHOME "powershell.exe"
    if (-not (Test-Path -LiteralPath $ps)) { $ps = Join-Path $PSHOME "pwsh.exe" }
    Assert-Throws { Invoke-Native $ps @("-NoProfile", "-NonInteractive", "-Command", "exit 23") $root } "native nonzero exit propagated"
    $safeSummary = Format-SafeErrorSummary "line1`nLocal health checks failed"
    Assert ($safeSummary -eq "Local health checks failed") "safe diagnostic stderr preserved"
    $redactedSummary = Format-SafeErrorSummary "failed: postgres://user:pass@host/db"
    Assert ($redactedSummary -eq "output suppressed to protect secrets") "secret-like stderr redacted"
    $expectedDrive = [IO.Path]::GetPathRoot($env:SystemRoot).TrimEnd("\")
    $childDrive = Invoke-Native $ps @("-NoProfile", "-NonInteractive", "-Command", '[Console]::Write($env:SystemDrive)') $root
    Assert ($childDrive -eq $expectedDrive) "Windows SystemDrive survives native environment isolation"
    $old = [Environment]::GetEnvironmentVariable("POSTGRES_URL")
    try {
        [Environment]::SetEnvironmentVariable("POSTGRES_URL", "TEST_SECRET_DO_NOT_LEAK")
        $out = Invoke-Native $ps @("-NoProfile", "-NonInteractive", "-Command", 'if ($env:POSTGRES_URL) { exit 9 }; [Console]::Write("clean")') $root
        Assert ($out -eq "clean") "native build environment strips production values"
    } finally { [Environment]::SetEnvironmentVariable("POSTGRES_URL", $old) }

    Assert-Throws { Remove-DeployWork $root $root } "cleanup refuses repository root"
    Assert-Throws { Remove-DeployWork (Join-Path $root ".cache/deploy-invalid") $root } "cleanup refuses malformed work directory"
    $node = (Get-Command node.exe -ErrorAction Stop).Source
    $deepWork = Join-Path $root (".cache/deploy-" + [guid]::NewGuid().ToString("N"))
    $linkTarget = Join-Path $testRoot "junction-target"
    $makeDeep = 'const fs=require("node:fs"),p=require("node:path"),base=process.argv[1],target=process.argv[2];fs.mkdirSync(target,{recursive:true});fs.writeFileSync(p.join(target,"keep.txt"),"keep");let deep=base;for(let i=0;i<40;i++)deep=p.join(deep,"deep-segment-"+i);fs.mkdirSync(deep,{recursive:true});fs.writeFileSync(p.join(deep,"leaf.txt"),"ok");fs.symlinkSync(target,p.join(base,"linked-target"),"junction")'
    try {
        [void](Invoke-Native $node @("-e", $makeDeep, "--", $deepWork, $linkTarget) $root)
        Remove-DeployWork $deepWork $root
        Assert (-not (Test-Path -LiteralPath $deepWork)) "real long-path and junction tree removed"
        Assert (Test-Path -LiteralPath "$linkTarget/keep.txt") "junction target preserved by cleanup"
    } finally {
        if (Test-Path -LiteralPath $deepWork) { Remove-DeployWork $deepWork $root }
    }

    # Mock every external command for orchestration; no SSH or builds occur below.
    $script:calls = New-Object Collections.Generic.List[object]
    $script:failAt = ""
    $script:failCleanup = $false
    $script:mockWorkPaths = New-Object Collections.Generic.List[string]
    function Get-Command { param([string]$Name, [string]$ErrorAction); return @{ Source=("C:\mock\" + $Name) } }
    function Invoke-Native {
        param([string]$File, [string[]]$Arguments, [string]$Directory, [hashtable]$ExtraEnv=@{}, [string]$InputText="", [switch]$ShowSafeError)
        $name = [IO.Path]::GetFileName($File)
        $script:calls.Add(@{ Name=$name; Args=$Arguments; Env=$ExtraEnv; Input=$InputText })
        if ($name -eq "git.exe" -and $Arguments[0] -eq "rev-parse") { return ("a" * 40) }
        if ($name -eq "pnpm.cmd" -and $Arguments[0] -eq "--version") { return "11.28.9" }
        if ($name -eq "tar.exe" -and $Arguments[0] -eq "-xf") {
            $source = $Arguments[3]
            New-Item -ItemType Directory -Path "$source/apps/web/.output/server" -Force | Out-Null
            [IO.File]::WriteAllText("$source/package.json", '{"packageManager":"pnpm@11.28.9"}')
            [IO.File]::WriteAllText("$source/apps/web/.output/server/index.mjs", "// mock")
        }
        if ($name -eq "go.exe") {
            if ($script:failAt -eq "build") { throw "Mock build failure" }
            [IO.File]::WriteAllText($Arguments[6], "mock binary")
        }
        if ($name -eq "tar.exe" -and $Arguments[0] -eq "-czf") { [IO.File]::WriteAllText($Arguments[1], "mock archive") }
        if ($name -eq "ssh.exe" -and $Arguments[-1] -like "sudo -n *" -and $script:failAt -eq "remote") { throw "Mock remote failure" }
        if ($name -eq "node.exe") {
            $script:mockWorkPaths.Add($Arguments[-1])
            if ($script:failCleanup) { throw "Mock cleanup failure" }
            if (Test-Path -LiteralPath $Arguments[-1]) { Remove-Item -LiteralPath $Arguments[-1] -Recurse -Force }
        }
        return ""
    }
    [IO.File]::WriteAllText("$testRoot/key", "dummy")
    [IO.File]::WriteAllText("$testRoot/known_hosts", "dummy")
    $content = [IO.File]::ReadAllText((Join-Path $root ".env.deploy.example"))
    $content = [regex]::Replace($content, '(?m)^SSH_KEY_PATH=.*$', ("SSH_KEY_PATH=" + "$testRoot/key"))
    $content = [regex]::Replace($content, '(?m)^SSH_KNOWN_HOSTS=.*$', ("SSH_KNOWN_HOSTS=" + "$testRoot/known_hosts"))
    $content = [regex]::Replace($content, '(?m)^DEPLOY_VERIFY_PUBLIC=.*\r?\n?', "")
    [IO.File]::WriteAllText("$testRoot/deploy.env", $content)
    $Tag = "v1.2.3"; $EnvFile = "$testRoot/deploy.env"
    $publicOutput = Invoke-Deployment 6>&1 | Out-String
    Assert ($publicOutput -like "*local services and public HTTPS verified*") "default-on success includes public verification"
    $remoteCommand = @($script:calls | Where-Object { $_.Name -eq "ssh.exe" -and $_.Args[-1] -like "sudo -n *" })[0].Args[-1]
    Assert ($remoteCommand -like "*'true'") "default public verification propagated to remote"
    $archive = @($script:calls | Where-Object { $_.Name -eq "git.exe" -and $_.Args[0] -eq "archive" })[0]
    Assert ($archive.Args[-1] -eq ("a" * 40) -and $archive.Args[2] -like "--output=*") "source exported by immutable commit to file"
    $build = @($script:calls | Where-Object { $_.Name -eq "go.exe" })[0]
    Assert ($build.Args[4] -like "*Version=v1.2.3" -and $build.Env.GOOS -eq "linux" -and $build.Env.CGO_ENABLED -eq "0") "cross build injects released version"
    $upload = @($script:calls | Where-Object { $_.Name -eq "scp.exe" })[0]
    Assert (($upload.Args -join " ") -notlike "*api.env*" -and ($upload.Args -join " ") -notlike "*web.env*") "credentials excluded from uploaded artifact list"
    $envWrites = @($script:calls | Where-Object { $_.Name -eq "ssh.exe" -and $_.Input -ne "" })
    Assert ($envWrites.Count -eq 2 -and $envWrites[0].Input -like "*POSTGRES_URL=*" -and $envWrites[1].Input -notlike "*POSTGRES_URL=*") "runtime config sent privately and separated"
    Assert (@($script:calls | Where-Object { $_.Name -eq "ssh.exe" -and $_.Args -contains "StrictHostKeyChecking=yes" }).Count -gt 0) "host verification required"
    $script:calls.Clear()
    [IO.File]::WriteAllText("$testRoot/deploy.env", $content + "DEPLOY_VERIFY_PUBLIC=false`n")
    $localOutput = Invoke-Deployment 6>&1 | Out-String
    $remoteCommand = @($script:calls | Where-Object { $_.Name -eq "ssh.exe" -and $_.Args[-1] -like "sudo -n *" })[0].Args[-1]
    Assert ($remoteCommand -like "*'false'") "explicit false propagated to remote"
    Assert ($localOutput -like "*local services only; public HTTPS verification skipped*" -and $localOutput -notlike "*public HTTPS verified*") "local-only success does not claim public HTTPS health"
    $script:calls.Clear(); $script:failAt = "build"
    Assert-Throws { Invoke-Deployment } "build failure propagated"
    Assert (@($script:calls | Where-Object { $_.Name -eq "ssh.exe" -or $_.Name -eq "scp.exe" }).Count -eq 0) "failed build never connects"
    $script:calls.Clear(); $script:failAt = "remote"
    Assert-Throws { Invoke-Deployment } "remote failure propagated"
    $cleanupSsh = @($script:calls | Where-Object { $_.Name -eq "ssh.exe" })[-1]
    Assert ($cleanupSsh.Args[-1] -like "rm -rf -- *") "remote failure cleans staging"
    $script:failCleanup = $true; $script:failAt = ""
    $cleanupWarning = Invoke-Deployment 3>&1 6>&1 | Out-String
    Assert ($cleanupWarning -like "*Deployment healthy*" -and $cleanupWarning -like "*Local build cleanup failed*") "cleanup failure warns while preserving deployment success"
    $script:failAt = "remote"
    $originalFailure = ""
    try { Invoke-Deployment 3>$null } catch { $originalFailure = $_.Exception.Message }
    Assert ($originalFailure -eq "Mock remote failure") "cleanup failure preserves original remote failure"
    foreach ($mockPath in $script:mockWorkPaths) {
        if (Test-Path -LiteralPath $mockPath) { Remove-Item -LiteralPath $mockPath -Recurse -Force }
    }
    Write-Host "PASS: $script:checks deployment checks (no server contacted)"
} finally {
    Remove-Item -LiteralPath $testRoot -Recurse -Force
}
