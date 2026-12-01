#!/bin/bash
# Behavioral test for scripts/mirror-release.sh against a local Forgejo-like
# API: release creation, 13 asset uploads, and idempotent replacement.
set -euo pipefail

cd "$(dirname "$0")/.."
export TMPDIR="$(cd .. && pwd)/.tmp"
mkdir -p "$TMPDIR"

work=$(mktemp -d)
trap 'kill "${server_pid:-}" 2>/dev/null || true; rm -rf "$work"' EXIT

port=$((18000 + RANDOM % 1000))
log="$work/requests.jsonl"
server="$work/server.mjs"

cat > "$server" <<'NODE'
import http from 'node:http';
import fs from 'node:fs';

const [logPath, portArg] = process.argv.slice(2);
const port = Number(portArg);
const assets = new Map();
let releaseCreated = false;
let firstTagLookup = true;

const base = '/api/v1/repos/starbyte/xsh';

const server = http.createServer((req, res) => {
  const url = new URL(req.url, `http://127.0.0.1:${port}`);
  let body = '';
  req.on('data', chunk => { body += chunk; });
  req.on('end', () => {
    fs.appendFileSync(logPath, JSON.stringify({
      method: req.method,
      path: url.pathname,
      name: url.searchParams.get('name'),
      auth: req.headers.authorization || null,
      body: req.method === 'POST' && url.pathname.endsWith('/releases') ? body : null,
    }) + '\n');

    if (req.headers.authorization !== 'token test') {
      res.writeHead(401); res.end('{}'); return;
    }
    if (req.method === 'GET' && url.pathname === `${base}/releases/tags/v9.9.9`) {
      if (firstTagLookup) { firstTagLookup = false; res.writeHead(404); res.end('{}'); return; }
      const list = [...assets.entries()].map(([name, id]) => ({ id, name }));
      res.writeHead(200, {'content-type':'application/json'});
      res.end(JSON.stringify({id: 7, tag_name: 'v9.9.9', assets: list}));
      return;
    }
    if (req.method === 'POST' && url.pathname === `${base}/releases`) {
      releaseCreated = true;
      res.writeHead(201, {'content-type':'application/json'});
      res.end(JSON.stringify({id: 7, tag_name: JSON.parse(body).tag_name}));
      return;
    }
    if (req.method === 'GET' && url.pathname === `${base}/releases/7/assets`) {
      const list = [...assets.entries()].map(([name, id]) => ({ id, name }));
      res.writeHead(200, {'content-type':'application/json'});
      res.end(JSON.stringify(list));
      return;
    }
    if (req.method === 'POST' && url.pathname === `${base}/releases/7/assets`) {
      const name = url.searchParams.get('name');
      const id = assets.has(name) ? assets.get(name) : assets.size + 1;
      assets.set(name, id);
      res.writeHead(201, {'content-type':'application/json'});
      res.end(JSON.stringify({id, name}));
      return;
    }
    if (req.method === 'DELETE' && url.pathname.startsWith(`${base}/releases/7/assets/`)) {
      const id = Number(url.pathname.split('/').pop());
      for (const [name, value] of assets) if (value === id) assets.delete(name);
      res.writeHead(204); res.end(); return;
    }
    res.writeHead(404); res.end('{}');
  });
});

server.listen(port, '127.0.0.1', () => fs.writeFileSync(logPath + '.ready', 'ok'));
if (!releaseCreated) { /* state lives for the whole server process */ }
NODE

node "$server" "$log" "$port" >"$work/server.out" 2>&1 &
server_pid=$!
for _ in $(seq 1 100); do
    [ -f "$log.ready" ] && break
    sleep 0.05
done
[ -f "$log.ready" ] || { echo "FAIL: mock server did not start"; cat "$work/server.out"; exit 1; }

assets="$work/assets"
mkdir -p "$assets"
for i in $(seq 1 12); do printf 'asset-%s' "$i" > "$assets/xsh-target-$i"; done

base="http://127.0.0.1:$port/api/v1/repos/starbyte/xsh"
GITGAY_API_BASE="$base" GITGAY_TOKEN=test bash scripts/mirror-release.sh v9.9.9 "$assets"
GITGAY_API_BASE="$base" GITGAY_TOKEN=test bash scripts/mirror-release.sh v9.9.9 "$assets"

node --input-type=module - "$log" <<'NODE'
import fs from 'node:fs';
const rows = fs.readFileSync(process.argv[2], 'utf8').trim().split('\n').filter(Boolean).map(JSON.parse);
const fail = (msg) => { console.error('FAIL: ' + msg); process.exit(1); };
if (!rows.some(r => r.method === 'GET' && r.path.endsWith('/releases/tags/v9.9.9'))) fail('no release lookup');
if (rows.filter(r => r.method === 'POST' && r.path.endsWith('/releases')).length !== 1) fail('release created more than once');
const uploads = rows.filter(r => r.method === 'POST' && r.path.endsWith('/releases/7/assets'));
if (uploads.length !== 26) fail(`expected 26 uploads (13 x 2), got ${uploads.length}`);
const names = new Set(uploads.slice(0, 13).map(r => r.name));
if (names.size !== 13 || !names.has('checksums.txt')) fail('first run did not upload 12 assets + checksums.txt');
if (rows.some(r => r.auth !== 'token test')) fail('missing or wrong authorization header');
if (rows.some(r => r.method === 'POST' && r.body && !JSON.parse(r.body).tag_name)) fail('release body missing tag_name');
console.log('PASS: release mirror (create + 13 assets + idempotent replacement)');
NODE
