#!/bin/bash
# Behavioral test for scripts/checksums.sh: the manifest must contain the
# real SHA-256 of each asset, use basenames only, and be sorted by filename.
set -euo pipefail

cd "$(dirname "$0")/.."
export TMPDIR="$(cd .. && pwd)/.tmp"
mkdir -p "$TMPDIR"

# The implementation does not exist yet; the missing function must be the
# reason this test fails, not a missing source file.
source scripts/checksums.sh 2>/dev/null || true

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
assets="$work/assets"
mkdir -p "$assets"
out="$work/checksums.txt"

printf 'hello' > "$assets/greeting.txt"
write_checksums "$assets" "$out"

expected_hello='2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824  greeting.txt'
if [ "$(cat "$out")" != "$expected_hello" ]; then
    echo "FAIL: single-file digest mismatch" >&2
    echo "got: $(cat "$out")" >&2
    exit 1
fi

printf 'world' > "$assets/a.txt"
write_checksums "$assets" "$out"

expected_two='486ea46224d1bb4fb680f34f7c9ad96a8f24ec88be73ea8e5a6c65260e9cb8a7  a.txt
2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824  greeting.txt'
if [ "$(cat "$out")" != "$expected_two" ]; then
    echo "FAIL: manifest not sorted or wrong digest" >&2
    echo "got: $(cat "$out")" >&2
    exit 1
fi

if grep -q "$work" "$out"; then
    echo "FAIL: manifest contains an absolute path" >&2
    exit 1
fi

echo "PASS: checksums manifest"
