#!/bin/bash
# Generate a release checksum manifest: one "<sha256>  <basename>" line per
# asset, sorted by filename, with no absolute paths.

write_checksums() {
    local assets_dir="$1"
    local output="$2"
    local tmp
    tmp=$(mktemp "${TMPDIR:-/tmp}/xsh-checksums-XXXXXX") || return 1
    : > "$tmp"

    local file name digest output_name
    output_name=$(basename "$output")
    while IFS= read -r -d '' file; do
        name=$(basename "$file")
        # Never checksum a manifest left by a previous run.
        [ "$name" = "$output_name" ] && continue
        digest=$(sha256sum "$file") || { rm -f "$tmp"; return 1; }
        digest=${digest%% *}
        printf '%s  %s\n' "$digest" "$name" >> "$tmp"
    done < <(find "$assets_dir" -maxdepth 1 -type f -print0)

    LC_ALL=C sort -k2,2 "$tmp" > "$output"
    local status=$?
    rm -f "$tmp"
    return $status
}

if [ "${BASH_SOURCE[0]}" = "$0" ]; then
    write_checksums "${1:?usage: checksums.sh <assets-dir> <output>}" "${2:?usage: checksums.sh <assets-dir> <output>}"
fi
