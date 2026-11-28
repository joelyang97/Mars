#!/bin/bash
set -euo pipefail
umask 077

fail() { printf "%s\n" "$1" >&2; exit 1; }
[[ ( $# == 11 || $# == 12 ) && $EUID == 0 ]] || fail "Expected root and eleven or twelve deployment arguments"
stage=$1; root=$2; service_user=$3; node=$4; tag=$5; commit=$6; checksum=$7; arch=$8; api_addr=$9; web_port=${10}; public_origin=${11}; verify_public=${12-true}
[[ $verify_public == true || $verify_public == false ]] || fail "DEPLOY_VERIFY_PUBLIC must be true or false"
[[ $stage =~ ^/tmp/mars-deploy-[a-f0-9]{32}$ ]] || fail "Invalid staging path"
[[ $root =~ ^/(opt|srv)/[a-zA-Z0-9_-]+$ ]] || fail "Invalid installation root"
[[ $service_user =~ ^[a-z_][a-z0-9_-]*$ && $service_user != root ]] || fail "Use an existing unprivileged service user"
[[ $node =~ ^/([a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]+$ ]] || fail "Invalid Node path"
[[ $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ && $commit =~ ^[a-f0-9]{40,64}$ && $checksum =~ ^[a-f0-9]{64}$ ]] || fail "Invalid release identity"
[[ $api_addr =~ ^127\.0\.0\.1:([0-9]{1,5})$ ]] || fail "Invalid API address"
api_port=${BASH_REMATCH[1]}
[[ $web_port =~ ^[0-9]{1,5}$ && $public_origin =~ ^https://[a-zA-Z0-9][a-zA-Z0-9.-]*(:[0-9]{1,5})?$ ]] || fail "Invalid web port or public origin"
(( 10#$api_port >= 1 && 10#$api_port <= 65535 && 10#$web_port >= 1 && 10#$web_port <= 65535 && 10#$api_port != 10#$web_port )) || fail "Invalid port range"
for tool in systemctl systemd-run curl tar sha256sum flock getent install readlink grep; do command -v "$tool" >/dev/null || fail "Missing prerequisite: $tool"; done
[[ -d /run/systemd/system && -x $node ]] || fail "systemd and executable Node required"
case "$arch:$(uname -m)" in amd64:x86_64|arm64:aarch64) ;; *) fail "Target architecture mismatch" ;; esac
"$node" -e 'const [a,b,c]=process.versions.node.split(".").map(Number); if(!((a===22&&(b>22||(b===22&&c>=3)))||(a===24&&(b>15||(b===15&&c>=0)))||a>=26)) process.exit(1)' || fail "Unsupported server Node version"
service_group=$(id -gn "$service_user")
[[ $(id -u "$service_user") != 0 ]] || fail "Service user must be unprivileged"
[[ -d $stage && ! -L $stage && $(stat -c %a "$stage") == 700 ]] || fail "Staging must be a private directory"
for file in artifacts.tar.gz api.env web.env; do
    [[ -f $stage/$file && ! -L $stage/$file ]] || fail "Missing regular staging file"
done
[[ ! -L $root && ! -L /opt && ! -L /srv ]] || fail "Installation paths may not be symlinks"
if [[ -e $root ]]; then
    [[ -d $root && $(stat -c %u "$root") == 0 ]] || fail "Existing installation root must be root-owned"
    mode=$(stat -c %a "$root")
    (( (8#$mode & 8#022) == 0 )) || fail "Installation root must not be writable by group or others"
else
    install -d -m 755 -o root -g root "$root"
fi
exec 9>"$root/.deploy.lock"
flock -n 9 || fail "Another deployment is in progress"
[[ ! -L $root/releases ]] || fail "releases may not be a symlink"
if [[ -L $root/current ]]; then
    [[ $(readlink -f "$root/current") == "$root/releases/"* ]] || fail "current must resolve into releases"
elif [[ -e $root/current ]]; then
    fail "current must be a symlink"
fi
for unit in mars-api mars-web; do
    fragment=$(systemctl show --property=FragmentPath --value "$unit.service")
    if [[ -n $fragment ]]; then
        grep -Fxq "# Managed by Mars deployment at $root" "$fragment" || fail "Refusing to overwrite another installation or unmanaged service"
    fi
done
install -d -m 755 -o root -g root "$root/releases"
release="$root/releases/$tag-$commit-${stage##*-}"
[[ ! -e $release ]] || fail "Release already exists"
install -d -m 755 -o root -g root "$release"
# Copy user-owned uploads into root-owned storage before checking and extracting.
install -m 600 -o root -g root "$stage/artifacts.tar.gz" "$release/artifacts.tar.gz"
printf "%s  %s\n" "$checksum" "$release/artifacts.tar.gz" | sha256sum --check --status || fail "Artifact checksum mismatch"
tar -tzf "$release/artifacts.tar.gz" | while IFS= read -r entry; do
    [[ $entry != /* && $entry != ../* && $entry != */../* && $entry != */.. ]] || exit 1
    case "$entry" in api|web|web/*|release.txt) ;; *) exit 1 ;; esac
done || fail "Unsafe archive member"
# The artifact is generated locally from the selected tag; refuse links and devices.
tar -tvzf "$release/artifacts.tar.gz" | while IFS= read -r entry; do
    [[ ${entry:0:1} == - || ${entry:0:1} == d ]] || exit 1
done || fail "Archive must contain only regular files and directories"
tar -xzf "$release/artifacts.tar.gz" --no-same-owner --no-same-permissions -C "$release"
rm -- "$release/artifacts.tar.gz"
chmod -R u=rwX,go=rX "$release"
chmod 755 "$release/api"
[[ -f $release/web/server/index.mjs && $("$release/api" version) == "$tag" ]] || fail "Artifact version or Nitro entry mismatch"
[[ $(sed -n '1p' "$release/release.txt") == "$tag" && $(sed -n '2p' "$release/release.txt") == "$commit" ]] || fail "Release manifest mismatch"
install -m 600 -o root -g root "$stage/api.env" "$release/api.env"
install -m 600 -o root -g root "$stage/web.env" "$release/web.env"
# EnvironmentFile is parsed by systemd, never sourced by a shell.
install -m 600 /dev/null "$release/migrate.log"
if ! systemd-run --quiet --wait --collect --unit="mars-migrate-${stage##*-}" --uid="$service_user" --gid="$service_group" \
    --property="WorkingDirectory=$release" --property="EnvironmentFile=$release/api.env" \
    --property="StandardOutput=append:$release/migrate.log" --property="StandardError=append:$release/migrate.log" \
    "$release/api" migrate >/dev/null 2>&1; then
    fail "Migration failed; current release unchanged. Inspect root-only migrate.log privately"
fi

write_unit() {
    local name=$1 executable=$2 envfile=$3
    cat >"$release/$name.service" <<UNIT
# Managed by Mars deployment at $root
[Unit]
Description=Mars $name
After=network-online.target
Wants=network-online.target
[Service]
Type=simple
User=$service_user
Group=$service_group
WorkingDirectory=$root/current
EnvironmentFile=$root/current/$envfile
ExecStart=$executable
Restart=on-failure
RestartSec=3
TimeoutStopSec=30
UMask=0077
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
[Install]
WantedBy=multi-user.target
UNIT
    install -m 644 -o root -g root "$release/$name.service" "/etc/systemd/system/$name.service"
}
write_unit mars-api "$root/current/api serve" api.env
write_unit mars-web "$node $root/current/web/server/index.mjs" web.env
previous=$(readlink "$root/current" 2>/dev/null || true)
if [[ -n $previous ]]; then printf "%s\n" "$previous" >"$release/previous-release.txt"; fi
[[ ! -e $root/current || -L $root/current ]] || fail "current must be a symlink"
ln -s "$release" "$root/current.next"
mv -Tf "$root/current.next" "$root/current"
systemctl daemon-reload
systemctl enable mars-api.service mars-web.service >/dev/null 2>&1
systemctl restart mars-api.service mars-web.service
healthy=false
for ((attempt=0; attempt<30; attempt++)); do
    if systemctl is-active --quiet mars-api.service mars-web.service && \
        curl --noproxy '*' -fsS --max-time 5 "http://$api_addr/healthz" 2>/dev/null | "$node" -e 'let s="";process.stdin.on("data",c=>s+=c);process.stdin.on("end",()=>{try{const j=JSON.parse(s);process.exit(j.status==="ok"&&j.version===process.argv[1]?0:1)}catch{process.exit(1)}})' "$tag" && \
        curl --noproxy '*' -fsS --max-time 5 "http://$api_addr/readyz" >/dev/null 2>&1 && \
        curl --noproxy '*' -fsS --max-time 5 "http://127.0.0.1:$web_port/login" >/dev/null 2>&1 && \
        [[ $(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' --max-time 5 "http://127.0.0.1:$web_port/api/auth/me" 2>/dev/null) == 401 ]]; then
        healthy=true; break
    fi
    sleep 2
done
[[ $healthy == true ]] || fail "Local health checks failed; inspect services and choose a schema-compatible rollback"
if [[ $verify_public == true ]]; then
    public_ok=false
    for ((attempt=0; attempt<5; attempt++)); do
        if curl --noproxy '*' -fsS --max-time 20 "$public_origin/login" >/dev/null 2>&1 && \
            [[ $(curl --noproxy '*' -sS -o /dev/null -w '%{http_code}' --max-time 20 "$public_origin/api/auth/me" 2>/dev/null) == 401 ]]; then
            public_ok=true; break
        fi
        sleep 2
    done
    [[ $public_ok == true ]] || fail "Public HTTPS verification failed"
fi

# Retain the newest 5 releases (plus current and previous) to avoid unbounded disk and old env growth.
keep_releases=5
current_real=$(readlink -f "$root/current" 2>/dev/null || true)
previous_real=""
if [[ -n $previous ]]; then previous_real=$(readlink -f "$previous" 2>/dev/null || true); fi
kept=0
while IFS= read -r entry; do
    [[ -n $entry && -d $entry && ! -L $entry ]] || continue
    entry_real=$(readlink -f "$entry" 2>/dev/null || true)
    if [[ $entry_real == "$current_real" || ( -n $previous_real && $entry_real == "$previous_real" ) ]]; then
        kept=$((kept + 1))
        continue
    fi
    kept=$((kept + 1))
    if (( kept > keep_releases )); then
        rm -rf -- "$entry"
    fi
done < <(find "$root/releases" -mindepth 1 -maxdepth 1 -type d -printf '%T@ %p\n' 2>/dev/null | sort -rn | cut -d' ' -f2-)

if [[ $verify_public == true ]]; then
    printf "Healthy release %s (%s): local services and public HTTPS verified\n" "$tag" "$commit"
else
    printf "Healthy release %s (%s): local services only; public HTTPS verification skipped\n" "$tag" "$commit"
fi
