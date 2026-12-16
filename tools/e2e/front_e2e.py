#!/usr/bin/env python3
"""Teste ponta a ponta da porta de entrada: Rust interno + Go na frente, binários reais.

Sobe os dois processos com banco e portas temporários (não toca no banco do
usuário nem no app aberto), exercita rotas, download completo com WebSocket,
CORS, configuração e a queda/volta do Rust.

Uso (da raiz do repositório):
  (cd backend/go && go build -o ../../out/gdownloader-go .)
  (cd backend/rust && cargo build)
  python3 tools/e2e/front_e2e.py                       # motor Go desligado (Rust baixa)
  E2E_ENGINE="Direct HTTP" python3 tools/e2e/front_e2e.py   # motor Go baixa esse host

Variáveis: E2E_RUST_BIN e E2E_GO_BIN trocam os binários. Precisa de `node` 22+
(WebSocket embutido). Não apaga nada fora do diretório temporário que cria.
"""
import hashlib, json, os, re, shutil, signal, subprocess, sys, tempfile, threading, time
import http.server, socketserver, urllib.request, urllib.error

REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
RUST = os.environ.get("E2E_RUST_BIN", os.path.join(REPO, "backend/rust/target/debug/gdownloader-backend"))
GO = os.environ.get("E2E_GO_BIN", os.path.join(REPO, "out/gdownloader-go"))
TOKEN = "token-e2e"
ENGINE = os.environ.get("E2E_ENGINE", "")  # ex.: "Direct HTTP"

root = tempfile.mkdtemp(prefix="gdl-e2e-")  # removido no fim
dbdir = os.path.join(root, "database")
os.makedirs(dbdir)
db = os.path.join(dbdir, "gdownloader.db")
dest = os.path.join(root, "dl")
os.makedirs(dest)
procs, results = [], []
node = None


def check(name, ok, detail=""):
    results.append(ok)
    print(("  OK   " if ok else "  FALHA") + " " + name + (f"  [{detail}]" if detail and not ok else ""))


def start(binary, env_extra):
    env = {**os.environ, "GDOWNLOADER_DB_PATH": db, "GDOWNLOADER_HELPER_TOKEN": TOKEN,
           "GDL_ENGINE_PROVIDERS": ENGINE, **env_extra}
    p = subprocess.Popen([binary, db], env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                         text=True, preexec_fn=os.setsid)
    procs.append(p)
    deadline = time.time() + 20
    while time.time() < deadline:
        line = p.stdout.readline()
        m = re.search(r'READY:\{.*?"port":(\d+)', line or "")
        if m:
            return p, int(m.group(1))
    raise SystemExit(f"{binary} não ficou pronto")


def req(port, method, path, body=None, headers=None):
    data = json.dumps(body).encode() if body is not None else None
    r = urllib.request.Request(f"http://127.0.0.1:{port}{path}", data=data, method=method,
                               headers={"Content-Type": "application/json", **(headers or {})})
    try:
        with urllib.request.urlopen(r, timeout=15) as resp:
            return resp.status, resp.read(), dict(resp.headers)
    except urllib.error.HTTPError as e:
        return e.code, e.read(), dict(e.headers)


def jget(port, path):
    status, body, _ = req(port, "GET", path)
    return status, (json.loads(body) if body else None)


# servidor de arquivo local (a "origem" do download)
payload = os.urandom(8 * 1024 * 1024)
sha = hashlib.sha256(payload).hexdigest()


class Handler(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Length", str(len(payload)))
        self.send_header("Content-Type", "application/octet-stream")
        self.end_headers()
        self.wfile.write(payload)

    def do_HEAD(self):
        self.send_response(200)
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()

    def log_message(self, *a):
        pass


origin = socketserver.ThreadingTCPServer(("127.0.0.1", 0), Handler)
threading.Thread(target=origin.serve_forever, daemon=True).start()
origin_url = f"http://127.0.0.1:{origin.server_address[1]}/video.bin"

try:
    print(f"== subindo Rust interno e Go na frente (motor Go: '{ENGINE or 'desligado'}')")
    rust, rust_port = start(RUST, {"GDL_LEGACY_MODE": "1"})
    go, front = start(GO, {"GDL_LEGACY_PORT": str(rust_port)})
    print(f"   rust={rust_port} (interno)  go={front} (público)")

    print("== roteamento")
    s, b = jget(front, "/health")
    check("GET /health responde (Go)", s == 200, s)
    s, b = jget(front, "/downloads")
    check("GET /downloads chega ao Rust pelo Go e volta lista", s == 200 and isinstance(b, list), (s, b))
    s, b = jget(front, "/providers")
    check("GET /providers responde (Go)", s == 200 and isinstance(b, list) and len(b) > 5, s)
    s, _, h = req(front, "GET", "/downloads", headers={"Origin": "http://localhost:5173"})
    acao = [v for k, v in h.items() if k.lower() == "access-control-allow-origin"]
    check("CORS sai uma vez só (sem duplicar o do Rust)", len(acao) == 1, acao)
    s, _, _ = req(front, "POST", "/config/downloads", {"max_concurrent_downloads": 2})
    check("POST /config/downloads chega ao Rust (204)", s == 204, s)
    s, _, _ = req(front, "POST", "/config/tor-runtime", {"socks_port": None})
    check("POST /config/tor-runtime vai aos dois (204)", s == 204, s)
    s, _, _ = req(front, "GET", "/file-info/cache/stats")
    check("GET /file-info/cache/stats cai no repasse (200)", s == 200, s)
    s, _, _ = req(front, "POST", "/internal/legacy-port", {"port": 1})
    check("POST /internal/legacy-port sem token é recusado", s == 403, s)
    apiport = open(os.path.join(dbdir, "api-port")).read().strip()
    check("api-port tem a porta PÚBLICA (Go), não a do Rust", apiport == str(front), (apiport, front))

    print("== download ponta a ponta pela fila, WebSocket aberto")
    ws_log = os.path.join(root, "ws.log")
    node = subprocess.Popen(["node", "-e", f"""
const ws = new WebSocket('ws://127.0.0.1:{front}/ws'); const fs = require('fs'); const out = [];
ws.onmessage = (m) => {{ out.push(JSON.parse(m.data)); fs.writeFileSync('{ws_log}', JSON.stringify(out)); }};
setTimeout(() => process.exit(0), 25000);
"""], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    time.sleep(1.0)
    s, b, _ = req(front, "POST", "/downloads", {"url": origin_url, "dest_dir": dest, "filename": "video.bin"})
    created = json.loads(b) if s in (200, 201) else {}
    dl_id = created.get("id")
    check("POST /downloads cria o download", s in (200, 201) and bool(dl_id), (s, b[:200]))
    status = None
    for _ in range(60):
        s, items = jget(front, "/downloads")
        mine = [i for i in items if i["id"] == dl_id]
        status = mine[0]["status"] if mine else None
        if status in ("complete", "error"):
            break
        time.sleep(0.5)
    check("download termina como 'complete'", status == "complete", status)
    got = os.path.join(dest, "video.bin")
    ok_file = os.path.exists(got) and hashlib.sha256(open(got, "rb").read()).hexdigest() == sha
    check("arquivo baixado tem o mesmo sha256 da origem", ok_file)
    time.sleep(1.0)
    events = json.load(open(ws_log)) if os.path.exists(ws_log) else []
    types = {e.get("type") for e in events if e.get("id") == dl_id}
    check("WebSocket (via Go) entregou eventos do download", bool(types), types)
    check("WebSocket entregou 'complete'", "complete" in types, types)

    if ENGINE:
        print("== motor Go ligado: o download acima foi dele")
        s, items = jget(front, "/downloads")
        mine = [i for i in items if i["id"] == dl_id]
        check("item aparece na lista unificada", len(mine) == 1 and mine[0]["provider"] in ENGINE.split(","), mine)
        s2, rust_items = jget(rust_port, "/downloads")
        check("o Rust, consultado direto, NÃO conhece esse download (foi o motor Go)",
              s2 == 200 and not any(i["id"] == dl_id for i in rust_items), rust_items)
    else:
        print("== Rust cai e volta (porta nova) sem a interface precisar mudar de porta")
        os.killpg(os.getpgid(rust.pid), signal.SIGKILL)
        rust.wait()
        time.sleep(0.5)
        s, _, _ = req(front, "GET", "/downloads")
        check("com o Rust morto /downloads responde erro (502)", s in (502, 503), s)
        s, _ = jget(front, "/health")
        check("com o Rust morto /health (Go) continua de pé", s == 200, s)
        rust2, rust2_port = start(RUST, {"GDL_LEGACY_MODE": "1"})
        s, _, _ = req(front, "POST", "/internal/legacy-port", {"port": rust2_port}, {"X-Helper-Token": TOKEN})
        check("Electron avisa a porta nova do Rust (204)", s == 204, s)
        s, items = jget(front, "/downloads")
        check("depois do aviso /downloads volta a funcionar", s == 200 and isinstance(items, list), s)
        check("o download concluído sobreviveu ao reinício do Rust", any(i["id"] == dl_id for i in items))
finally:
    # Só rust e go têm sessão própria (setsid); matar o grupo deles é seguro.
    # O node divide o grupo com este script, então ele é morto direto.
    for p in procs:
        try:
            os.killpg(os.getpgid(p.pid), signal.SIGKILL)
        except Exception:
            pass
    if node is not None:
        node.kill()
    origin.shutdown()
    shutil.rmtree(root, ignore_errors=True)

print(f"\n{sum(results)}/{len(results)} verificações passaram")
sys.exit(0 if all(results) else 1)
