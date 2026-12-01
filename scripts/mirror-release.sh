#!/bin/bash
# Publish one GitHub release (assets + checksums.txt) to git.gay via the
# Forgejo API. Idempotent: existing assets with the same name are replaced.
set -euo pipefail

tag="${1:?usage: mirror-release.sh <tag> <assets-dir>}"
assets_dir="${2:?usage: mirror-release.sh <tag> <assets-dir>}"
api="${GITGAY_API_BASE:-https://git.gay/api/v1/repos/starbyte/xsh}"
token="${GITGAY_TOKEN:?GITGAY_TOKEN is required}"
# Some secret stores hand the value back wrapped in quotes or with whitespace.
token="${token#$'\''}"; token="${token%$'\''}"
token="${token#\"}"; token="${token%\"}"
token="$(printf '%s' "$token" | tr -d '[:space:]')"
echo "git.gay token length: ${#token}"

script_dir="$(cd "$(dirname "$0")" && pwd)"
source "$script_dir/checksums.sh"

[ -d "$assets_dir" ] || { echo "assets directory not found: $assets_dir" >&2; exit 1; }

write_checksums "$assets_dir" "$assets_dir/checksums.txt"

auth=(-H "Authorization: token $token")
tmpdir="${TMPDIR:-/tmp}"

status=$(curl -sS -o "$tmpdir/mirror-release-tag.$$.json" -w '%{http_code}' \
    "${auth[@]}" "$api/releases/tags/$tag")
release_json=$(cat "$tmpdir/mirror-release-tag.$$.json")
rm -f "$tmpdir/mirror-release-tag.$$.json"

if [ "$status" = "404" ]; then
    payload=$(printf '{"tag_name":"%s","name":"%s","body":"Mirrored from GitHub Releases"}' "$tag" "$tag")
    release_json=$(curl -sS -X POST "${auth[@]}" -H 'Content-Type: application/json' \
        -d "$payload" "$api/releases")
fi

release_id=$(printf '%s' "$release_json" | grep -o '"id"[[:space:]]*:[[:space:]]*[0-9]*' | head -1 | grep -o '[0-9]*' | head -1)
[ -n "$release_id" ] || { echo "could not resolve release id for $tag" >&2; exit 1; }

current=$(curl -sS "${auth[@]}" "$api/releases/$release_id/assets")
while IFS=$'\t' read -r asset_id asset_name; do
    [ -n "$asset_id" ] || continue
    [ -f "$assets_dir/$asset_name" ] || continue
    code=$(curl -sS -o /dev/null -w '%{http_code}' -X DELETE "${auth[@]}" \
        "$api/releases/$release_id/assets/$asset_id")
    case "$code" in
        2*) ;;
        *) echo "failed to delete stale asset $asset_name (HTTP $code)" >&2; exit 1 ;;
    esac
done < <(printf '%s' "$current" | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{for(const a of JSON.parse(s)) console.log(a.id+"\t"+a.name)})')

for file in "$assets_dir"/*; do
    [ -f "$file" ] || continue
    name=$(basename "$file")
    code=$(curl -sS -o /dev/null -w '%{http_code}' -X POST "${auth[@]}" \
        -H 'Content-Type: application/octet-stream' --data-binary @"$file" \
        "$api/releases/$release_id/assets?name=$name")
    case "$code" in
        2*) ;;
        *) echo "failed to upload $name (HTTP $code)" >&2; exit 1 ;;
    esac
done

echo "mirrored $tag -> release $release_id"
