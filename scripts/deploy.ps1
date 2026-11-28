#requires -Version 5.1
[CmdletBinding()]
param([string]$Tag, [string]$EnvFile = ".env.deploy.local")
Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

function Read-DeployEnv([string]$Path) {
    $result = @{}
    foreach ($line in [IO.File]::ReadAllLines($Path)) {
        if ($line -match "^\s*(#.*)?$") { continue }
        if ($line -notmatch "^([A-Z][A-Z0-9_]*)=(.*)$") { throw "Invalid env line; expected KEY=literal-value" }
        $key = $Matches[1]; $value = $Matches[2]
        if ($result.ContainsKey($key) -or $value -match "[\x00-\x1f\x7f]") { throw "Duplicate key or control character in deployment env" }
        $result[$key] = $value
    }
    return $result
}

function Quote-NativeArgument([string]$Value) {
    # Windows CommandLineToArgvW quoting, including trailing backslashes.
    return '"' + [regex]::Replace([regex]::Replace($Value, '(\\*)"', '$1$1\"'), '(\\+)$', '$1$1') + '"'
}

function Quote-Shell([string]$Value) {
    return "'" + $Value.Replace("'", "'" + '"' + "'" + '"' + "'") + "'"
}

function Format-SafeErrorSummary([string]$Text) {
    if (-not $Text) { return "" }
    $lines = @($Text -split "`r?`n" | ForEach-Object { $_.Trim() } | Where-Object { $_ -ne "" })
    if ($lines.Count -eq 0) { return "" }
    $last = $lines[-1]
    if ($last -match "(?i)(postgres(ql)?://|password|secret|token|key=|cookie|BEGIN [A-Z ]*PRIVATE KEY)") {
        return "output suppressed to protect secrets"
    }
    if ($last.Length -gt 200) { $last = $last.Substring(0, 200) + "..." }
    return $last
}

function Invoke-Native {
    param([string]$File, [string[]]$Arguments, [string]$Directory, [hashtable]$ExtraEnv = @{}, [string]$InputText = "", [switch]$ShowSafeError)
    $start = New-Object Diagnostics.ProcessStartInfo
    $start.FileName = $File
    if ([IO.Path]::GetExtension($File) -eq ".cmd") {
        if ($File -match '[%!^&|<>"\r\n]' -or @($Arguments | Where-Object { $_ -notmatch "^[a-zA-Z0-9:._=-]+$" }).Count -gt 0) { throw "Unsafe cmd arguments" }
        $start.FileName = [Environment]::GetEnvironmentVariable("COMSPEC")
        $start.Arguments = '/d /v:off /s /c ""' + $File + '" ' + ($Arguments -join " ") + '"'
    } else {
        $start.Arguments = (($Arguments | ForEach-Object { Quote-NativeArgument $_ }) -join " ")
    }
    $start.WorkingDirectory = $Directory
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    $start.RedirectStandardInput = $true
    $start.EnvironmentVariables.Clear()
    foreach ($name in @("SystemRoot", "SystemDrive", "WINDIR", "PATH", "PATHEXT", "TEMP", "TMP", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)", "ProgramData", "COMSPEC")) {
        $value = [Environment]::GetEnvironmentVariable($name)
        if ($null -ne $value) { $start.EnvironmentVariables[$name] = $value }
    }
    if (-not $start.EnvironmentVariables["SystemDrive"] -and $start.EnvironmentVariables["SystemRoot"]) {
        $start.EnvironmentVariables["SystemDrive"] = [IO.Path]::GetPathRoot($start.EnvironmentVariables["SystemRoot"]).TrimEnd("\")
    }
    foreach ($name in $ExtraEnv.Keys) { $start.EnvironmentVariables[$name] = $ExtraEnv[$name] }
    $process = New-Object Diagnostics.Process
    $process.StartInfo = $start
    try {
        [void]$process.Start()
        $out = $process.StandardOutput.ReadToEndAsync()
        $err = $process.StandardError.ReadToEndAsync()
        $inputBytes = (New-Object Text.UTF8Encoding($false)).GetBytes($InputText)
        $process.StandardInput.BaseStream.Write($inputBytes, 0, $inputBytes.Length)
        $process.StandardInput.Close()
        $process.WaitForExit()
        $text = $out.GetAwaiter().GetResult()
        $errText = $err.GetAwaiter().GetResult()
        if ($process.ExitCode -ne 0) {
            $detail = "output suppressed to protect secrets"
            if ($ShowSafeError) {
                $summary = Format-SafeErrorSummary $errText
                if ($summary) { $detail = $summary }
            }
            throw "Native command failed: $([IO.Path]::GetFileName($File)) (exit $($process.ExitCode)); $detail"
        }
        return $text.Trim()
    } finally { $process.Dispose() }
}

function ConvertTo-SystemdEnv([hashtable]$Config, [string[]]$Keys) {
    return (($Keys | ForEach-Object {
        $value = $Config[$_].Replace("\", "\\").Replace('"', '\"')
        $_ + '="' + $value + '"'
    }) -join "`n") + "`n"
}

function Assert-DeployConfig([hashtable]$Config) {
    if (-not $Config.ContainsKey("DEPLOY_VERIFY_PUBLIC")) { $Config["DEPLOY_VERIFY_PUBLIC"] = "true" }
    if ($Config.DEPLOY_VERIFY_PUBLIC -cnotin @("true", "false")) { throw "DEPLOY_VERIFY_PUBLIC must be true or false" }
    $required = @("SSH_HOST", "SSH_USER", "SSH_PORT", "SSH_KEY_PATH", "SSH_KNOWN_HOSTS", "TARGET_ARCH", "INSTALL_DIR", "SERVICE_USER", "NODE_PATH", "APP_ENV", "APP_ADDR", "POSTGRES_URL", "COOKIE_NAME", "COOKIE_SECURE", "TRUSTED_PROXIES", "NUXT_TRUSTED_PROXIES", "NUXT_API_ORIGIN", "NITRO_HOST", "NITRO_PORT", "NODE_ENV", "PUBLIC_ORIGIN")
    $optional = @("DEPLOY_VERIFY_PUBLIC", "LOG_LEVEL", "SESSION_IDLE", "SESSION_ABSOLUTE", "ALLOWED_ORIGINS", "LOGIN_IP_LIMIT", "LOGIN_ACCOUNT_LIMIT", "RSS_POLL_INTERVAL", "RSS_FETCH_TIMEOUT")
    foreach ($key in $required) { if (-not $Config.ContainsKey($key) -or $Config[$key] -eq "") { throw "Missing deployment key: $key" } }
    foreach ($key in $Config.Keys) { if ($key -notin ($required + $optional)) { throw "Unknown deployment key: $key" } }
    if ($Config.SSH_HOST -notmatch "^[a-zA-Z0-9][a-zA-Z0-9.-]*$" -or $Config.SSH_USER -notmatch "^[a-z_][a-z0-9_-]*$" -or $Config.SERVICE_USER -notmatch "^[a-z_][a-z0-9_-]*$" -or $Config.SERVICE_USER -eq "root") { throw "Invalid host or Unix username" }
    foreach ($key in @("SSH_PORT", "NITRO_PORT")) { if ($Config[$key] -notmatch "^[0-9]{1,5}$" -or [int]$Config[$key] -lt 1 -or [int]$Config[$key] -gt 65535) { throw "Invalid port: $key" } }
    foreach ($key in @("INSTALL_DIR", "NODE_PATH")) { if ($Config[$key] -notmatch "^/([a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]+$" -or $Config[$key] -eq "/") { throw "Unsafe absolute path: $key" } }
    if ($Config.INSTALL_DIR -notmatch "^/(opt|srv)/[a-zA-Z0-9_-]+$") { throw "INSTALL_DIR must be /opt/name or /srv/name" }
    if ($Config.TARGET_ARCH -notin @("amd64", "arm64")) { throw "TARGET_ARCH must be amd64 or arm64" }
    if ($Config.APP_ENV -ne "prod" -or $Config.NODE_ENV -ne "production" -or $Config.COOKIE_SECURE -ne "true" -or $Config.COOKIE_NAME -notmatch "^__Host-[A-Za-z0-9_-]+$") { throw "Production mode and secure __Host- cookies are required" }
    if ($Config.APP_ADDR -notmatch "^127\.0\.0\.1:([0-9]{1,5})$") { throw "APP_ADDR must bind IPv4 loopback" }
    $apiPort = [int]$Matches[1]
    if ($apiPort -lt 1 -or $apiPort -gt 65535 -or $apiPort -eq [int]$Config.NITRO_PORT) { throw "Invalid or conflicting API port" }
    if ($Config.NITRO_HOST -ne "127.0.0.1" -or $Config.NUXT_API_ORIGIN -ne ("http://" + $Config.APP_ADDR)) { throw "Nuxt must bind loopback and proxy to APP_ADDR" }
    if ($Config.TRUSTED_PROXIES -ne "127.0.0.1") { throw "TRUSTED_PROXIES must trust only local Nitro (127.0.0.1)" }
    if ($Config.PUBLIC_ORIGIN -notmatch "^https://[A-Za-z0-9][A-Za-z0-9.-]*(:[0-9]{1,5})?$") { throw "PUBLIC_ORIGIN must be an HTTPS origin without path" }
    foreach ($proxy in $Config.NUXT_TRUSTED_PROXIES.Split(",")) {
        $ip = $null
        if (-not [Net.IPAddress]::TryParse($proxy, [ref]$ip)) { throw "NUXT_TRUSTED_PROXIES requires exact IP addresses" }
    }
    if ($Config.POSTGRES_URL -notmatch "^postgres(ql)?://") { throw "POSTGRES_URL requires a PostgreSQL URL" }
}

function Remove-DeployWork([string]$Path, [string]$Root) {
    $cache = [IO.Path]::GetFullPath((Join-Path $Root ".cache"))
    if (-not [IO.Path]::IsPathRooted($Path)) { throw "Cleanup requires an absolute deployment path" }
    $full = [IO.Path]::GetFullPath($Path)
    if ([IO.Path]::GetDirectoryName($full) -ne $cache -or [IO.Path]::GetFileName($full) -cnotmatch "^deploy-[a-f0-9]{32}$") { throw "Refusing cleanup outside the exact deployment work directory" }
    foreach ($directory in @($cache, $full)) {
        if (Test-Path -LiteralPath $directory) {
            if (((Get-Item -LiteralPath $directory -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0) { throw "Cleanup root may not be a junction or symlink" }
        }
    }
    $node = (Get-Command node.exe -ErrorAction Stop).Source
    $code = 'require("node:fs").rmSync(process.argv[1], {recursive:true,force:true,maxRetries:3,retryDelay:100})'
    [void](Invoke-Native $node @("-e", $code, "--", $full) $Root)
}

function Invoke-Deployment {
    if ($Tag -notmatch "^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$") { throw "Specify a released vX.Y.Z tag using -Tag" }
    $root = Split-Path $PSScriptRoot -Parent
    if (-not [IO.Path]::IsPathRooted($EnvFile)) { $EnvFile = Join-Path $root $EnvFile }
    $config = Read-DeployEnv $EnvFile
    Assert-DeployConfig $config
    foreach ($key in @("SSH_KEY_PATH", "SSH_KNOWN_HOSTS")) {
        if (-not [IO.Path]::IsPathRooted($config[$key])) { $config[$key] = Join-Path $root $config[$key] }
        if (-not (Test-Path -LiteralPath $config[$key] -PathType Leaf)) { throw "Missing SSH file: $key" }
    }
    $git = (Get-Command git.exe -ErrorAction Stop).Source
    $tar = (Get-Command tar.exe -ErrorAction Stop).Source
    $go = (Get-Command go.exe -ErrorAction Stop).Source
    $ssh = (Get-Command ssh.exe -ErrorAction Stop).Source
    $scp = (Get-Command scp.exe -ErrorAction Stop).Source
    $pnpm = (Get-Command pnpm.cmd -ErrorAction Stop).Source
    if ($pnpm -match '[%!^&|<>"\r\n]') { throw "Unsafe pnpm command path" }
    $commit = Invoke-Native $git @("rev-parse", "--verify", "refs/tags/$Tag^{commit}") $root
    if ($commit -notmatch "^[0-9a-f]{40,64}$") { throw "Invalid tag commit" }
    [void](Invoke-Native $git @("merge-base", "--is-ancestor", $commit, "refs/heads/main") $root)
    $id = [guid]::NewGuid().ToString("N")
    $work = Join-Path $root ".cache/deploy-$id"
    $remote = "/tmp/mars-deploy-$id"
    if ($config.SSH_KNOWN_HOSTS -match '["\r\n]') { throw "Unsafe known-hosts path" }
    $knownHostsOption = 'UserKnownHostsFile="' + $config.SSH_KNOWN_HOSTS.Replace("\", "/") + '"'
    $sshOptions = @("-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "IdentitiesOnly=yes", "-o", "ConnectTimeout=15", "-o", $knownHostsOption, "-i", $config.SSH_KEY_PATH)
    $target = $config.SSH_USER + "@" + $config.SSH_HOST
    $sshArgs = $sshOptions + @("-p", $config.SSH_PORT, $target)
    $remoteCreated = $false
    New-Item -ItemType Directory -Path $work | Out-Null
    try {
        $source = Join-Path $work "source"
        $bundle = Join-Path $work "bundle"
        New-Item -ItemType Directory -Path $source, $bundle | Out-Null
        Write-Host "Building $Tag ($commit) from an isolated git archive"
        [void](Invoke-Native $git @("archive", "--format=tar", "--output=$work/source.tar", $commit) $root)
        [void](Invoke-Native $tar @("-xf", "$work/source.tar", "-C", $source) $root)
        $envFiles = @(Get-ChildItem -LiteralPath $source -Recurse -Force -File | Where-Object { $_.Name -eq ".env" -or ($_.Name -like ".env.*" -and $_.Name -notlike "*.example") })
        if ($envFiles.Count -ne 0) { throw "Tag contains non-template env files; refusing build" }
        $package = Get-Content -LiteralPath (Join-Path $source "package.json") -Raw | ConvertFrom-Json
        if ($package.packageManager -notmatch "^pnpm@([0-9]+\.[0-9]+\.[0-9]+)$") { throw "Tag must pin pnpm" }
        $expectedPnpm = $Matches[1]
        $actualPnpm = Invoke-Native $pnpm @("--version") $source
        if ($actualPnpm -ne $expectedPnpm) { throw "Install the tag-pinned pnpm $expectedPnpm first" }
        [void](Invoke-Native $go @("build", "-trimpath", "-buildvcs=false", "-ldflags", "-X github.com/joelabx/mars/services/api/internal/buildinfo.Version=$Tag", "-o", "$bundle/api", "./services/api/cmd/api") $source @{ GOOS="linux"; GOARCH=$config.TARGET_ARCH; CGO_ENABLED="0" } -ShowSafeError)
        [void](Invoke-Native $pnpm @("install", "--frozen-lockfile") $source -ShowSafeError)
        [void](Invoke-Native $pnpm @("build:web") $source @{ NITRO_PRESET="node-server"; NODE_ENV="production" } -ShowSafeError)
        Copy-Item -LiteralPath (Join-Path $source "apps/web/.output") -Destination (Join-Path $bundle "web") -Recurse
        if (-not (Test-Path -LiteralPath "$bundle/web/server/index.mjs")) { throw "Missing Nitro node-server output" }
        if (@(Get-ChildItem -LiteralPath "$bundle/web" -Recurse -File -Filter "*.node").Count -gt 0) { throw "Nitro output contains native modules; use a Linux build workflow instead" }
        [IO.File]::WriteAllText("$bundle/release.txt", "$Tag`n$commit`n", (New-Object Text.UTF8Encoding($false)))
        [void](Invoke-Native $tar @("-czf", "$work/artifacts.tar.gz", "-C", $bundle, "api", "web", "release.txt") $root)
        $hash = (Get-FileHash -LiteralPath "$work/artifacts.tar.gz" -Algorithm SHA256).Hash.ToLowerInvariant()
        [void](Invoke-Native $ssh ($sshArgs + @("umask 077; mkdir " + (Quote-Shell $remote))) $root)
        $remoteCreated = $true
        [void](Invoke-Native $scp ($sshOptions + @("-P", $config.SSH_PORT, "$work/artifacts.tar.gz", "$PSScriptRoot/deploy-remote.sh", ($target + ":" + $remote + "/"))) $root)
        $apiKeys = @("APP_ENV", "APP_ADDR", "POSTGRES_URL", "COOKIE_NAME", "COOKIE_SECURE", "TRUSTED_PROXIES", "LOG_LEVEL", "SESSION_IDLE", "SESSION_ABSOLUTE", "ALLOWED_ORIGINS", "LOGIN_IP_LIMIT", "LOGIN_ACCOUNT_LIMIT", "RSS_POLL_INTERVAL", "RSS_FETCH_TIMEOUT") | Where-Object { $config.ContainsKey($_) }
        $webKeys = @("NUXT_API_ORIGIN", "NUXT_TRUSTED_PROXIES", "NITRO_HOST", "NITRO_PORT", "NODE_ENV")
        foreach ($item in @(@{File="api.env"; Keys=$apiKeys}, @{File="web.env"; Keys=$webKeys})) {
            $text = ConvertTo-SystemdEnv $config $item.Keys
            [void](Invoke-Native $ssh ($sshArgs + @("umask 077; cat > " + (Quote-Shell ($remote + "/" + $item.File)))) $root @{} $text)
        }
        $args = @($remote, $config.INSTALL_DIR, $config.SERVICE_USER, $config.NODE_PATH, $Tag, $commit, $hash, $config.TARGET_ARCH, $config.APP_ADDR, $config.NITRO_PORT, $config.PUBLIC_ORIGIN, $config.DEPLOY_VERIFY_PUBLIC)
        $command = "sudo -n /bin/bash " + (Quote-Shell "$remote/deploy-remote.sh") + " " + (($args | ForEach-Object { Quote-Shell $_ }) -join " ")
        Write-Host "Uploading and activating release; sensitive output is redacted"
        [void](Invoke-Native $ssh ($sshArgs + @($command)) $root -ShowSafeError)
        if ($config.DEPLOY_VERIFY_PUBLIC -eq "true") {
            Write-Host "Deployment healthy (local services and public HTTPS verified): $Tag ($commit)"
        } else {
            Write-Host "Deployment healthy (local services only; public HTTPS verification skipped): $Tag ($commit)"
        }
    } finally {
        if ($remoteCreated) {
            try { [void](Invoke-Native $ssh ($sshArgs + @("rm -rf -- " + (Quote-Shell $remote))) $root) } catch { Write-Warning "Remote staging cleanup failed; remove the private staging directory manually" -WarningAction Continue }
        }
        try { Remove-DeployWork $work $root } catch {
            Write-Warning "Local build cleanup failed; manually remove the verified work directory: $work" -WarningAction Continue
        }
    }
}

if ($MyInvocation.InvocationName -ne ".") {
    try { Invoke-Deployment } catch { Write-Error $_ -ErrorAction Continue; exit 1 }
}
