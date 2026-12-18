#!/usr/bin/env bash
# Sobe o backend Rust num banco NOVO em /tmp e grava as respostas estáveis
# em backend/go/cmd/contract/testdata. Não toca no banco do usuário.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"
bin="$root/backend/rust/target/debug/gdownloader-backend"
if [ ! -x "$bin" ]; then
  (cd backend/rust && cargo build -q)
fi
db="$(mktemp -d)/gdownloader.db"
log="$(mktemp)"
"$bin" "$db" >"$log" 2>&1 &
pid=$!
cleanup() { kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; }
trap cleanup EXIT
port=""
for _ in $(seq 1 40); do
  if grep -q 'READY:' "$log"; then
    port="$(python3 -c 'import json,re,pathlib; t=pathlib.Path("'"$log"'").read_text(errors="replace"); m=re.search(r"READY:(\{.*\})", t); print(json.loads(m.group(1))["port"])')"
    break
  fi
  sleep 0.25
done
if [ -z "$port" ]; then
  echo "Rust não ficou pronto" >&2
  cat "$log" >&2
  exit 1
fi
base="http://127.0.0.1:${port}"
out="$root/backend/go/cmd/contract/testdata"
mkdir -p "$out"
python3 - "$base" "$out" << 'PY'
import json, pathlib, sys, urllib.request
base, out = sys.argv[1], pathlib.Path(sys.argv[2])
volatile = {"id","created_at","createdAt","updated_at","updatedAt","timestamp","cached_at","cachedAt","last_checked_at","lastCheckedAt","last_used_at","lastUsedAt","port","dbPath","outputDir","output_dir","version","applied_at","appliedAt","caCertPath"}

def norm(v):
    if isinstance(v, dict):
        return {k: norm(x) for k, x in v.items() if k not in volatile}
    if isinstance(v, list):
        return [norm(x) for x in v]
    return v

def grab(name, path, method="GET", body=None, expect=(200,)):
    data = body.encode() if body is not None else None
    req = urllib.request.Request(base+path, data=data, method=method)
    if data is not None:
        req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=8) as resp:
            status, raw = resp.status, resp.read()
    except urllib.error.HTTPError as err:
        status, raw = err.code, err.read()
    record = {"status": status, "body": raw.decode("utf-8", "replace")}
    try:
        record["json"] = norm(json.loads(record["body"]))
        del record["body"]
    except json.JSONDecodeError:
        pass
    (out/f"{name}.json").write_text(json.dumps(record, ensure_ascii=False, indent=2)+"\n")
    print(f"{name} {status}")

grab("health", "/health")
grab("providers", "/providers")
grab("detect-mega", "/detect?url=https://mega.nz/file/abc")
grab("detect-unknown", "/detect?url=https://example.com/arquivo.bin")
grab("stats", "/stats/realtime")
grab("packages", "/packages")
grab("history", "/history")
grab("history-hosts", "/history/hosts")
grab("config-public", "/config/public")
grab("legacy-migrations", "/config/legacy-migrations")
grab("downloads-empty", "/downloads")
grab("duplicates-empty", "/downloads/duplicates")
grab("known-urls", "/downloads/known-urls", "POST", '{"urls":["https://example.com/a.bin"]}')
grab("file-info-cache-stats", "/file-info/cache/stats")
grab("intercept-status", "/intercept/status")
grab("missing-download", "/downloads/nao-existe/events")
PY
echo "gravado em $out (pid rust $pid)"
