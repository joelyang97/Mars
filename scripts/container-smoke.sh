#!/usr/bin/env bash
set -euo pipefail
umask 077

version=${1:?Pass the expected API version}
: "${API_IMAGE:?Set API_IMAGE}" "${WEB_IMAGE:?Set WEB_IMAGE}"
scratch=$(mktemp -d)
compose=(docker compose --project-name "mars-smoke-$(openssl rand -hex 6)" --file "$(dirname "$0")/compose.smoke.yml")
cleanup() {
    "${compose[@]}" down --volumes --timeout 5
    rm -f "$scratch/"{cookies.txt,home.html,login.html,response.json}
    rmdir "$scratch"
}
trap cleanup EXIT

echo 'Starting PostgreSQL and Nitro, then migrating the test database'
"${compose[@]}" up --detach --wait --wait-timeout 60 db web
web_container=$("${compose[@]}" ps --quiet web)
SMOKE_WEB_IP=$(docker inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$web_container")
export SMOKE_WEB_IP
: "${SMOKE_WEB_IP:?Find the Nitro container IP}"
"${compose[@]}" run --rm -T api migrate
password=$(openssl rand -hex 24)
email=container-smoke@mars.local
printf '%s\n' "$password" | "${compose[@]}" run --rm -T api user-create --email "$email" --password-stdin
"${compose[@]}" up --detach api

api="http://$("${compose[@]}" port api 8080)"
web="http://$("${compose[@]}" port web 3000)"
request=(curl --silent --show-error --noproxy '*' --max-time 10)
wait_for=("${request[@]}" --fail --retry 20 --retry-connrefused --retry-delay 1 --retry-max-time 40)

echo 'Checking API readiness, build version, and the Nitro login page'
"${wait_for[@]}" "$api/readyz" | jq -e '.status == "ready"' >/dev/null
"${request[@]}" --fail "$api/healthz" | jq -e --arg version "$version" '.status == "ok" and .version == $version' >/dev/null
"${wait_for[@]}" --output "$scratch/login.html" "$web/login"
grep -q 'name="email"' "$scratch/login.html"

echo 'Checking anonymous access, same-origin login, and authentication during SSR'
status=$("${request[@]}" --output "$scratch/response.json" --write-out '%{http_code}' "$web/api/auth/me")
[[ $status == 401 ]]
jq -e '.error.code == "unauthorized"' "$scratch/response.json" >/dev/null
jq -nc --arg email "$email" --arg password "$password" '{email: $email, password: $password}' |
    "${request[@]}" --fail --header "Origin: $web" --header 'Content-Type: application/json' \
        --data-binary @- --cookie-jar "$scratch/cookies.txt" --output "$scratch/response.json" "$web/api/auth/login"
jq -e --arg email "$email" '.user.email == $email' "$scratch/response.json" >/dev/null
awk '$1 ~ /^#HttpOnly_/ && $3 == "/" && $6 == "mars_sid" && length($7) { found = 1 } END { exit !found }' "$scratch/cookies.txt"
"${request[@]}" --fail --cookie "$scratch/cookies.txt" "$web/api/auth/me" |
    jq -e --arg email "$email" '.user.email == $email' >/dev/null
"${request[@]}" --fail --cookie "$scratch/cookies.txt" --output "$scratch/home.html" "$web/"
grep -Fq -- ">$email</span>" "$scratch/home.html"
