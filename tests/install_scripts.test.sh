#!/bin/bash
# Behavioral test for scripts/install.sh: with GitHub unreachable, the
# installer must fetch from git.gay and must refuse a tampered binary before
# installing it. The network is replaced by a recording curl stub.
set -euo pipefail

cd "$(dirname "$0")/.."
export TMPDIR="$(cd .. && pwd)/.tmp"
mkdir -p "$TMPDIR"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

platform=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$(uname -m)" in
    x86_64|amd64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    *) echo "unsupported test architecture" >&2; exit 1 ;;
esac
asset="xsh-${platform}-${arch}"
sum=$(printf 'fake-binary' | sha256sum)
sum=${sum%% *}

cat > "$work/curl" <<'STUB'
#!/bin/bash
set -euo pipefail
url=""
out=""
args=("$@")
for ((i = 0; i < ${#args[@]}; i += 1)); do
    case "${args[$i]}" in
        -o) out="${args[$((i + 1))]}"; ((i += 1)) ;;
        -*) ;;
        *) url="${args[$i]}" ;;
    esac
done
echo "$url" >> "$CURL_LOG"
case "$url" in
    *github.com*) echo "stub: github blocked" >&2; exit 1 ;;
    */tags?per_page=100) printf '[{"name":"v9.9.9"}]' ;;
    */checksums.txt) printf '%s  %s\n' "$EXPECTED_SUM" "$ASSET_NAME" ;;
    */releases/download/*) printf 'fake-binary' ;;
    *) echo "stub: unexpected URL $url" >&2; exit 1 ;;
esac | if [ -n "$out" ]; then cat > "$out"; else cat; fi
STUB
chmod +x "$work/curl"

export PATH="$work:$PATH"
export CURL_LOG="$work/urls.txt"
export EXPECTED_SUM="$sum"
export ASSET_NAME="$asset"

install_dir="$work/install"
mkdir -p "$install_dir"
XSH_INSTALL_DIR="$install_dir" bash scripts/install.sh > "$work/run1.out" 2>&1 || {
    echo "FAIL: install from git.gay failed" >&2; cat "$work/run1.out" >&2; exit 1
}
[ "$(cat "$install_dir/xsh")" = "fake-binary" ] || { echo "FAIL: wrong binary installed" >&2; exit 1; }
grep -q 'git.gay' "$CURL_LOG" || { echo "FAIL: git.gay never contacted" >&2; exit 1; }
if grep -q 'github.com' "$CURL_LOG"; then echo "FAIL: GitHub was contacted" >&2; exit 1; fi

# Tampered asset: checksum no longer matches. Nothing may be installed.
export EXPECTED_SUM=$(printf '%064d' 0)
bad_dir="$work/bad-install"
mkdir -p "$bad_dir"
if XSH_INSTALL_DIR="$bad_dir" bash scripts/install.sh > "$work/run2.out" 2>&1; then
    echo "FAIL: tampered binary accepted" >&2; exit 1
fi
if [ -e "$bad_dir/xsh" ]; then echo "FAIL: tampered binary installed" >&2; exit 1; fi

# macOS path: no GNU sha256sum, only shasum -a 256.
export EXPECTED_SUM="$sum"
macos_bin="$work/macos-bin"
mkdir -p "$macos_bin"
for cmd in uname tr grep sed sort tail mktemp chmod mv rm awk head cat dirname basename; do
    ln -sf "$(command -v "$cmd")" "$macos_bin/$cmd"
done
cat > "$macos_bin/shasum" <<'SHASUM'
#!/bin/bash
file="${@: -1}"
printf '%s  %s\n' "$(/usr/bin/sha256sum "$file" | awk '{print $1}')" "$file"
SHASUM
chmod +x "$macos_bin/shasum"

macos_dir="$work/macos-install"
mkdir -p "$macos_dir"
PATH="$macos_bin:$work" XSH_INSTALL_DIR="$macos_dir" /bin/bash scripts/install.sh > "$work/macos.out" 2>&1 || {
    echo "FAIL: macOS shasum fallback failed" >&2; cat "$work/macos.out" >&2; exit 1
}
[ "$(cat "$macos_dir/xsh")" = "fake-binary" ] || { echo "FAIL: macOS install wrong binary" >&2; exit 1; }

echo "PASS: installer uses git.gay, rejects tampered assets, works without GNU coreutils"
