#!/usr/bin/env bash
set -euo pipefail

output=${1:?Pass the path for the release image manifest}
: "${VERSION:?Set VERSION}" "${COMMIT:?Set COMMIT}" "${API_IMAGE:?Set API_IMAGE}" "${WEB_IMAGE:?Set WEB_IMAGE}"
inspection_error=$(mktemp)
trap 'rm -f "$inspection_error"' EXIT

remote_digest() {
    local image=$1 digest
    if digest=$(docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$image" 2>"$inspection_error"); then
        if [[ ! $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
            printf 'Unexpected manifest digest for %s\n' "$image" >&2
            return 1
        fi
        printf '%s\n' "$digest"
    elif grep -Eqi 'manifest unknown|name unknown|: not found$|404 Not Found' "$inspection_error"; then
        return 3
    else
        printf 'Failed to inspect %s in GHCR.\n' "$image" >&2
        cat "$inspection_error" >&2
        return 1
    fi
}

verify_image() {
    local image=$1 digest=$2 local_id=$3 remote_id
    remote_id=$(docker buildx imagetools inspect --raw "${image%:*}@$digest" | jq -er '.config.digest') || return 1
    if [[ $remote_id != "$local_id" ]]; then
        printf '%s already points to a different image. Use the tested archive from the original run.\n' "$image" >&2
        return 1
    fi
}

images=("$API_IMAGE" "$WEB_IMAGE")
local_ids=()
digests=()
for index in "${!images[@]}"; do
    image=${images[$index]}
    local_ids[$index]=$(docker image inspect --format '{{.Id}}' "$image")
    if digest=$(remote_digest "$image"); then
        verify_image "$image" "$digest" "${local_ids[$index]}"
        digests[$index]=$digest
    else
        status=$?
        if ((status != 3)); then
            exit "$status"
        fi
        digests[$index]=''
    fi
done

for index in "${!images[@]}"; do
    image=${images[$index]}
    if [[ -z ${digests[$index]} ]]; then
        docker image push "$image"
        digests[$index]=$(remote_digest "$image")
        verify_image "$image" "${digests[$index]}" "${local_ids[$index]}"
    fi
done

jq -n \
    --arg version "$VERSION" \
    --arg commit "$COMMIT" \
    --arg api "${API_IMAGE%:*}@${digests[0]}" \
    --arg web "${WEB_IMAGE%:*}@${digests[1]}" \
    '{version: $version, commit: $commit, images: {api: $api, web: $web}}' > "$output"
