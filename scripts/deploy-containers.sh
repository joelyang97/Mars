#!/usr/bin/env bash
set -euo pipefail
umask 077

config_dir=/etc/mars-containers
state_dir=/var/lib/mars-containers
repository=ghcr.io/joelyang97/mars
source_url=https://github.com/joelyang97/Mars
export DOCKER_CONFIG="$config_dir/docker"

fail() {
    printf '%s\n' "$*" >&2
    exit 1
}

[[ $(uname -m) == x86_64 ]] || fail 'This release requires an amd64 Linux host.'
[[ -r $config_dir/api.env && -r $config_dir/compose.yml && -r $config_dir/public-origin ]] ||
    fail 'Install compose.yml, api.env and public-origin in /etc/mars-containers.'
public_origin=$(<"$config_dir/public-origin")
[[ $public_origin =~ ^https://[a-zA-Z0-9][a-zA-Z0-9.-]*$ ]] ||
    fail 'public-origin must contain the HTTPS origin with no trailing slash.'

workspace=$(mktemp -d "$state_dir/deploy.XXXXXXXX")
trap 'rm -f "$workspace/"{input.json,release.json,requested.json,body}; rmdir "$workspace"' EXIT
request="$workspace/release.json"
highest="$state_dir/requested.json"
current="$state_dir/current.json"
exec 9>"$state_dir/deploy.lock"
flock -w 120 9 || fail 'Another deployment holds the production lock.'

head -c 4097 > "$workspace/input.json"
(( $(wc -c < "$workspace/input.json") <= 4096 )) || fail 'Release manifest exceeds 4096 bytes.'
jq -eS --slurp --arg repository "$repository" '
    def image($name):
        ($repository + "-" + $name + "@sha256:") as $prefix |
        if type == "string" and startswith($prefix)
        then ltrimstr($prefix) | test("\\A[0-9a-f]{64}\\z")
        else false end;
    if length != 1 then empty else .[0] end |
    select(type == "object" and
           (.version | type == "string" and test("\\Av(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\z")) and
           (.commit | type == "string" and test("\\A[0-9a-f]{40}\\z")) and
           (.images.api | image("api")) and (.images.web | image("web"))) |
    {version, commit, images: (.images | {api, web})}
' "$workspace/input.json" > "$request" 2>/dev/null || fail 'Invalid release manifest.'

version=$(jq -r '.version' "$request")
commit=$(jq -r '.commit' "$request")
if [[ -f $highest ]]; then
    highest_version=$(jq -er '.version' "$highest")
    if [[ $version == "$highest_version" ]]; then
        cmp -s "$request" "$highest" || fail 'This version was already requested with a different manifest.'
    elif [[ $(printf '%s\n' "$version" "$highest_version" | LC_ALL=C sort -V | tail -n 1) != "$version" ]]; then
        fail "Ignoring $version because $highest_version was already requested."
    fi
fi

compose=(docker compose --project-name mars --project-directory "$config_dir" --env-file /dev/null --file "$config_dir/compose.yml")
with_release() {
    local manifest=$1 api_image web_image
    shift
    api_image=$(jq -er '.images.api' "$manifest") || return 1
    web_image=$(jq -er '.images.web' "$manifest") || return 1
    MARS_API_IMAGE=$api_image MARS_WEB_IMAGE=$web_image "${compose[@]}" "$@"
}

http=(curl --silent --noproxy '*' --connect-timeout 3 --max-time 5)
check_web() {
    local origin=$1 status
    "${http[@]}" --fail --output "$workspace/body" "$origin/login" &&
        grep -q 'name="email"' "$workspace/body" || return 1
    status=$("${http[@]}" --output "$workspace/body" --write-out '%{http_code}' "$origin/api/auth/me") || return 1
    [[ $status == 401 ]] && jq -e '.error.code == "unauthorized"' "$workspace/body" >/dev/null 2>&1
}

verify_release() {
    local manifest=$1 expected running attempt
    expected=$(jq -er '.version' "$manifest") || return 1
    for attempt in {1..12}; do
        if running=$(with_release "$manifest" ps --status running --services 2>/dev/null) &&
            grep -qx 'api' <<< "$running" && grep -qx 'web' <<< "$running" &&
            "${http[@]}" --fail http://127.0.0.1:8080/healthz |
                jq -e --arg version "$expected" '.status == "ok" and .version == $version' >/dev/null 2>&1 &&
            "${http[@]}" --fail http://127.0.0.1:8080/readyz |
                jq -e '.status == "ready"' >/dev/null 2>&1 &&
            check_web http://127.0.0.1:3000 && check_web "$public_origin"; then
            return 0
        fi
        if ((attempt < 12)); then sleep 2; fi
    done
    return 1
}

if [[ -f $current ]] && cmp -s "$request" "$current" && verify_release "$current"; then
    printf '%s is already healthy in production.\n' "$version"
    exit 0
fi

echo "Pulling and checking both images for $version."
for ref in "$(jq -r '.images.api' "$request")" "$(jq -r '.images.web' "$request")"; do
    docker image pull --platform linux/amd64 "$ref" >/dev/null
    docker image inspect --format '{{json .Config.Labels}}' "$ref" |
        jq -e --arg version "$version" --arg commit "$commit" --arg source "$source_url" '
            .["org.opencontainers.image.version"] == $version and
            .["org.opencontainers.image.revision"] == $commit and
            (.["org.opencontainers.image.source"] | ascii_downcase) == ($source | ascii_downcase)
        ' >/dev/null || fail 'The pulled image does not match the release metadata.'
done

cp -- "$request" "$workspace/requested.json"
mv -f -- "$workspace/requested.json" "$highest"
echo "Applying database migrations for $version."
with_release "$request" run --rm --no-deps -T api migrate > "$state_dir/migrate.log" 2>&1 ||
    fail 'Migration failed. The running services were not switched. Inspect migrate.log on the host.'

echo "Starting and verifying $version."
if with_release "$request" up --detach --wait --wait-timeout 45 > "$state_dir/activate.log" 2>&1 &&
    verify_release "$request"; then
    mv -f -- "$request" "$current"
    printf '%s is healthy in production.\n' "$version"
    exit 0
fi

echo "Activation or health checks failed for $version. Inspect activate.log on the host." >&2
if [[ -f $current ]]; then
    if with_release "$current" up --detach --wait --wait-timeout 45 > "$state_dir/restore.log" 2>&1 &&
        verify_release "$current"; then
        fail 'Restored the last healthy images. The database remains at its migrated schema.'
    fi
    fail 'Could not verify the restore. Inspect restore.log, the Mars containers and the proxy on the host.'
fi
with_release "$request" down --timeout 10 > "$state_dir/restore.log" 2>&1 ||
    fail 'Could not stop the failed first deployment. Inspect restore.log on the host.'
fail 'Stopped the failed first deployment. Inspect the host before retrying.'
