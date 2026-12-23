#!/usr/bin/env python3
"""Teste ponta a ponta da porta de entrada: Rust interno + Go na frente, binários reais.

Sobe os dois processos com banco e portas temporários (não toca no banco do
usuário nem no app aberto), exercita rotas, download completo com WebSocket,
CORS, configuração e a queda/volta do Rust.

Também prova o motor Go ponta a ponta (§1.2 do prompt de migração): partes
paralelas (com e sem Range), pausa/retomada, limite de velocidade, rate limit,
hash errado, captcha, rota Tor por SOCKS local, reinício do Go no meio do
download e retomada entre backends (Rust começa, Go termina).

Uso (da raiz do repositório):
  (cd backend/go && go build -o ../../out/gdownloader-go .)
  (cd backend/rust && cargo build)
  python3 tools/e2e/front_e2e.py                       # usa a lista de src/main/engine-providers.ts
  E2E_ENGINE="" python3 tools/e2e/front_e2e.py         # força o motor desligado (Rust baixa)
  E2E_ENGINE="Direct HTTP" python3 tools/e2e/front_e2e.py   # motor Go baixa esse host

Variáveis: E2E_RUST_BIN e E2E_GO_BIN trocam os binários. Precisa de `node` 22+
(WebSocket embutido). Não apaga nada fora dos diretórios temporários que cria.
"""
import base64, hashlib, json, os, re, shutil, signal, socket, sqlite3, subprocess, sys, tempfile, threading, time
import http.server, socketserver, urllib.request, urllib.error, urllib.parse

REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
RUST = os.environ.get("E2E_RUST_BIN", os.path.join(REPO, "backend/rust/target/debug/gdownloader-backend"))
GO = os.environ.get("E2E_GO_BIN", os.path.join(REPO, "out/gdownloader-go"))
TOKEN = "token-e2e"


def providers_from_typescript():
    """Lê ENGINE_PROVIDERS de src/main/engine-providers.ts (regex simples)."""
    path = os.path.join(REPO, "src/main/engine-providers.ts")
    try:
        text = open(path, encoding="utf-8").read()
    except OSError:
        return ""
    match = re.search(r"ENGINE_PROVIDERS[^=]*=\s*\[(.*?)\]", text, re.S)
    if not match:
        return ""
    return ",".join(re.findall(r"['\"]([^'\"]+)['\"]", match.group(1)))


if "E2E_ENGINE" in os.environ:
    ENGINE = os.environ["E2E_ENGINE"]
else:
    ENGINE = providers_from_typescript()

ROOTS, PROCS, RESULTS = [], [], []
node = None


def check(name, ok, detail=""):
    RESULTS.append(ok)
    print(("  OK   " if ok else "  FALHA") + " " + name + (f"  [{detail}]" if detail and not ok else ""))


def new_root(label):
    root = tempfile.mkdtemp(prefix=f"gdl-e2e-{label}-")
    ROOTS.append(root)
    os.makedirs(os.path.join(root, "database"))
    os.makedirs(os.path.join(root, "dl"))
    return root


class Stack:
    """Um par Rust (interno) + Go (público) com banco próprio."""

    def __init__(self, root, engine, legacy_mode=True):
        self.root = root
        self.dbdir = os.path.join(root, "database")
        self.db = os.path.join(self.dbdir, "gdownloader.db")
        self.dest = os.path.join(root, "dl")
        self.proc_r = None
        self.proc_g = None
        self.rust_port = 0
        self.front = 0
        self.engine = engine
        self.start_rust(engine, legacy_mode)

    def _spawn(self, binary, env_extra):
        env = {**os.environ, "GDOWNLOADER_DB_PATH": self.db, "GDOWNLOADER_HELPER_TOKEN": TOKEN,
               "GDL_ENGINE_PROVIDERS": self.engine, **env_extra}
        p = subprocess.Popen([binary, self.db], env=env, stdout=subprocess.PIPE,
                             stderr=subprocess.DEVNULL, text=True, preexec_fn=os.setsid)
        PROCS.append(p)
        deadline = time.time() + 20
        while time.time() < deadline:
            line = p.stdout.readline()
            m = re.search(r'READY:\{.*?"port":(\d+)', line or "")
            if m:
                return p, int(m.group(1))
            if p.poll() is not None:
                break
        raise RuntimeError(f"{binary} não ficou pronto")

    def start_rust(self, engine, legacy_mode=True, reuse_port=None):
        extra = {"GDL_LEGACY_MODE": "1" if legacy_mode else "0"}
        self.proc_r, self.rust_port = self._spawn(RUST, extra)
        self.engine = engine

    def start_go(self, engine=None):
        if engine is not None:
            self.engine = engine
        self.proc_g, self.front = self._spawn(GO, {
            "GDL_LEGACY_PORT": str(self.rust_port),
            "GDL_PIXELDRAIN_API": ORIGIN,
            "GDL_GOFILE_API": ORIGIN,
            "GDL_MEDIAFIRE_API": ORIGIN,
            "GDL_GDRIVE_API": ORIGIN,
            "GDL_ONEDRIVE_API": ORIGIN,
            "GDL_PCLOUD_API": ORIGIN,
            "GDL_MEGA_API": ORIGIN,
            "TERABOX_PROXY_PORT": ORIGIN.rsplit(":", 1)[1],
            "GDOWNLOADER_YTDLP_BIN": os.path.join(os.path.dirname(os.path.abspath(__file__)), "fake_ytdlp.sh"),
            "FAKE_DIR": self.root,
        })

    def stop_go(self):
        if self.proc_g is not None:
            kill_tree(self.proc_g)
            try:
                self.proc_g.wait(timeout=5)
            except Exception:
                pass
            self.proc_g = None

    def stop_rust(self):
        if self.proc_r is not None:
            kill_tree(self.proc_r)
            try:
                self.proc_r.wait(timeout=5)
            except Exception:
                pass
            self.proc_r = None

    def stop(self):
        self.stop_go()
        self.stop_rust()


def kill_tree(proc):
    try:
        os.killpg(os.getpgid(proc.pid), signal.SIGKILL)
    except Exception:
        try:
            proc.kill()
        except Exception:
            pass


def req(port, method, path, body=None, headers=None, timeout=15):
    data = json.dumps(body).encode() if body is not None else None
    r = urllib.request.Request(f"http://127.0.0.1:{port}{path}", data=data, method=method,
                               headers={"Content-Type": "application/json", **(headers or {})})
    try:
        with urllib.request.urlopen(r, timeout=timeout) as resp:
            return resp.status, resp.read(), dict(resp.headers)
    except urllib.error.HTTPError as e:
        return e.code, e.read(), dict(e.headers)


def jget(port, path):
    status, body, _ = req(port, "GET", path)
    return status, (json.loads(body) if body else None)


def get_item(port, dl_id):
    _, items = jget(port, "/downloads")
    if not isinstance(items, list):
        return None
    for item in items:
        if item.get("id") == dl_id:
            return item
    return None


def wait_status(port, dl_id, wanted, timeout=25, check_every=0.1):
    wanted = set(wanted) if not isinstance(wanted, str) else {wanted}
    deadline = time.time() + timeout
    last = None
    while time.time() < deadline:
        item = get_item(port, dl_id)
        if item:
            last = item.get("status")
            if last in wanted:
                return item
        time.sleep(check_every)
    return None


def wait_until(predicate, timeout=10, every=0.05):
    deadline = time.time() + timeout
    while time.time() < deadline:
        if predicate():
            return True
        time.sleep(every)
    return False


# ---------------------------------------------------------------- origem HTTP
payloads = {}
payloads["/video.bin"] = os.urandom(8 * 1024 * 1024)
payloads["/slow.bin"] = os.urandom(8 * 1024 * 1024)
payloads["/norange.bin"] = os.urandom(512 * 1024)
payloads["/sizelimit.bin"] = os.urandom(1024 * 1024)
payloads["/ratelimit.bin"] = os.urandom(256 * 1024)
payloads["/captcha.bin"] = os.urandom(512 * 1024)
payloads["/badhash.bin"] = os.urandom(256 * 1024)
payloads["/tor.bin"] = os.urandom(512 * 1024)
payloads["/small.bin"] = os.urandom(64 * 1024)
hashes = {path: hashlib.sha256(data).hexdigest() for path, data in payloads.items()}

stats_lock = threading.Lock()
stats = {}
state_lock = threading.Lock()
rate_hits = 0
captcha_hits = 0
ETAG = '"e2e-v1"'
LAST_MODIFIED = "Wed, 21 Oct 2015 07:28:00 GMT"


def bump(path, field, nbytes=0):
    with stats_lock:
        entry = stats.setdefault(path, {"bytes": 0, "gets": 0, "ranges": 0, "heads": 0})
        entry[field] += 1
        entry["bytes"] += nbytes


def path_stats(path):
    with stats_lock:
        return dict(stats.get(path, {"bytes": 0, "gets": 0, "ranges": 0, "heads": 0}))


def reset_stats(path):
    with stats_lock:
        stats[path] = {"bytes": 0, "gets": 0, "ranges": 0, "heads": 0}


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *a):
        pass

    def _path(self):
        return self.path.split("?", 1)[0]

    def do_HEAD(self):
        path = self._path()
        data = payloads.get(path)
        if data is None:
            self.send_response(404)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        bump(path, "heads")
        self.send_response(200)
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Content-Type", "application/octet-stream")
        self.send_header("ETag", ETAG)
        self.send_header("Last-Modified", LAST_MODIFIED)
        if path != "/norange.bin":
            self.send_header("Accept-Ranges", "bytes")
        self.end_headers()

    def do_POST(self):
        path = self._path()
        length = int(self.headers.get("Content-Length", "0") or 0)
        raw = self.rfile.read(length) if length else b""
        if path == "/cs" and mega_api(self, raw):
            return
        if path == "/" and terabox_helper(self, raw):
            return
        if path == "/accounts":
            body = json.dumps({"data": {"token": "guest-e2e"}}).encode()
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            try:
                self.wfile.write(body)
            except (BrokenPipeError, ConnectionResetError):
                return
            return
        self.send_response(404)
        self.send_header("Content-Length", "0")
        self.end_headers()

    def do_GET(self):
        global rate_hits, captcha_hits
        path = self._path()
        if mega_download(self):
            return
        if terabox_files(self):
            return
        if pcloud_dispatch(self):
            return
        if onedrive_dispatch(self):
            return
        gdrive = gdrive_body(self.path)
        if gdrive is not None:
            body, ctype = gdrive
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Content-Type", ctype)
            self.send_header("Accept-Ranges", "bytes")
            self.end_headers()
            try:
                self.wfile.write(body)
            except (BrokenPipeError, ConnectionResetError):
                return
            return
        mediafire = mediafire_body(self.path)
        if mediafire is not None:
            body, ctype = mediafire
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Content-Type", ctype)
            self.send_header("Accept-Ranges", "bytes")
            self.end_headers()
            try:
                self.wfile.write(body)
            except (BrokenPipeError, ConnectionResetError):
                return
            return
        gofile = gofile_body(path)
        if gofile is not None:
            body, ctype = gofile
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Content-Type", ctype)
            self.send_header("Accept-Ranges", "bytes")
            self.end_headers()
            try:
                self.wfile.write(body)
            except (BrokenPipeError, ConnectionResetError):
                return
            return
        pixel = pixeldrain_body(path)
        if pixel is not None:
            self.send_response(200)
            self.send_header("Content-Length", str(len(pixel)))
            self.send_header("Content-Type", "application/json" if path.endswith("/info") or path.startswith("/api/list/") else "application/octet-stream")
            self.send_header("Accept-Ranges", "bytes")
            self.end_headers()
            try:
                self.wfile.write(pixel)
            except (BrokenPipeError, ConnectionResetError):
                return
            return
        data = payloads.get(path)
        if data is None:
            self.send_response(404)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        bump(path, "gets")
        if path == "/ratelimit.bin":
            with state_lock:
                rate_hits += 1
                first = rate_hits == 1
            if first:
                body = b"RATE_LIMIT:1:aguarde o host"
                self.send_response(429)
                self.send_header("Content-Length", str(len(body)))
                self.send_header("Content-Type", "text/plain")
                self.end_headers()
                self.wfile.write(body)
                return
        if path == "/captcha.bin":
            with state_lock:
                captcha_hits += 1
                first = captcha_hits == 1
            if first:
                body = b"CAPTCHA_REQUIRED:recaptcha2:sitekey:https://exemplo/captcha"
                self.send_response(403)
                self.send_header("Content-Length", str(len(body)))
                self.send_header("Content-Type", "text/plain")
                self.end_headers()
                self.wfile.write(body)
                return
        start, end = 0, len(data) - 1
        status = 200
        range_header = self.headers.get("Range")
        if path != "/norange.bin" and range_header and range_header.startswith("bytes="):
            bump(path, "ranges")
            spec = range_header[len("bytes="):].split(",", 1)[0]
            left, _, right = spec.partition("-")
            try:
                start = int(left) if left else 0
                end = int(right) if right else len(data) - 1
            except ValueError:
                start, end = 0, len(data) - 1
            if start >= len(data):
                self.send_response(416)
                self.send_header("Content-Range", f"bytes */{len(data)}")
                self.send_header("Content-Length", "0")
                self.end_headers()
                return
            end = min(end, len(data) - 1)
            status = 206
        body_len = end - start + 1
        self.send_response(status)
        self.send_header("Content-Length", str(body_len))
        self.send_header("Content-Type", "application/octet-stream")
        self.send_header("ETag", ETAG)
        self.send_header("Last-Modified", LAST_MODIFIED)
        if path != "/norange.bin":
            self.send_header("Accept-Ranges", "bytes")
        if status == 206:
            self.send_header("Content-Range", f"bytes {start}-{end}/{len(data)}")
        self.end_headers()
        slow = path == "/slow.bin"
        chunk = 16 * 1024 if slow else 64 * 1024
        pos = start
        try:
            while pos <= end:
                piece = data[pos:min(pos + chunk, end + 1)]
                self.wfile.write(piece)
                bump(path, "bytes", len(piece))
                pos += len(piece)
                if slow:
                    time.sleep(0.008)
        except (BrokenPipeError, ConnectionResetError):
            return


# Mega falso: o conteúdo (nós, chaves e bytes cifrados) vem de tools/e2e/mega_fixture.json, gerado
# por `go run ./cmd/megafake` (o Python não tem AES). O Go só chega aqui com GDL_MEGA_API.
MEGA = json.load(open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "mega_fixture.json"), encoding="utf-8"))
MEGA_CIPHER = {h: base64.b64decode(f["cipher"]) for h, f in MEGA["files"].items()}
MEGA_PLAIN = {"raiz.txt": b"mega raiz", "serie/ep1.bin": "episodio um do e2e".encode(), "serie/extras/making.bin": b"extra"}


def _send_json(handler, payload):
    body = json.dumps(payload).encode()
    handler.send_response(200)
    handler.send_header("Content-Type", "application/json")
    handler.send_header("Content-Length", str(len(body)))
    handler.end_headers()
    handler.wfile.write(body)


def mega_api(handler, raw):
    """POST /cs: comando f (listar a pasta) e g (arquivo avulso por p, arquivo da pasta por n)."""
    try:
        command = json.loads(raw)[0]
    except Exception:
        return False
    if command.get("a") == "f":
        _send_json(handler, [{"f": MEGA["nodes"]}])
        return True
    if command.get("a") == "g":
        handle = command.get("p") or command.get("n")
        entry = MEGA["files"].get(handle)
        if entry is None:
            _send_json(handler, [-9])
            return True
        reply = {"s": entry["size"]}
        if command.get("g"):
            reply["g"] = ORIGIN + "/mega-dl/" + handle
        if command.get("p"):
            reply["at"] = entry["at"]
        _send_json(handler, [reply])
        return True
    return False


def mega_download(handler):
    """GET /mega-dl/<handle>: bytes cifrados, com Range (o motor usa para retomar e para partes)."""
    path = handler._path()
    if not path.startswith("/mega-dl/"):
        return False
    data = MEGA_CIPHER.get(path.rsplit("/", 1)[1])
    if data is None:
        handler.send_response(404)
        handler.send_header("Content-Length", "0")
        handler.end_headers()
        return True
    start, end, status = 0, len(data) - 1, 200
    match = re.match(r"bytes=(\d+)-(\d*)", handler.headers.get("Range", ""))
    if match:
        start = int(match.group(1))
        end = min(int(match.group(2)), len(data) - 1) if match.group(2) else len(data) - 1
        status = 206
    handler.send_response(status)
    if status == 206:
        handler.send_header("Content-Range", f"bytes {start}-{end}/{len(data)}")
    handler.send_header("Content-Length", str(end - start + 1))
    handler.send_header("Accept-Ranges", "bytes")
    handler.end_headers()
    try:
        handler.wfile.write(data[start:end + 1])
    except (BrokenPipeError, ConnectionResetError):
        pass
    return True


# TeraBox falso: o helper do Electron (POST / com o token) e o servidor de arquivos. O Go chega aqui
# com TERABOX_PROXY_PORT. /tb-file/N exige o cookie da sessão e responde 302 para /tb-data/N (que
# aceita Range), como o d.terabox.com. TB_STATE conta o que foi salvo na conta e o que foi apagado.
TERABOX_URL = "https://www.terabox.com/portuguese/sharing/link?surl=E2E"
TERABOX_PLAIN = {"raiz.bin": b"terabox raiz", "Medio/ep1.bin": "episodio um do terabox".encode(), "Medio/extras/making.bin": b"extra"}
TERABOX_NAMES = list(TERABOX_PLAIN)
TERABOX_COOKIE = "ndus=sessao-e2e"
TB_STATE = {"prepared": 0, "released": 0, "leases": {}}


def terabox_child_url(rel):
    folder, _, name = rel.rpartition("/")
    return ("https://www.terabox.com/portuguese/sharing/link?surl=E2E&path="
            + urllib.parse.quote("/Compartilhado" + ("/" + folder if folder else ""), safe="")
            + "&gdl_file=" + urllib.parse.quote(name, safe=""))


def terabox_helper(handler, raw):
    """POST /: ações do helper (terabox_file_info, terabox_prepare_file, terabox_release_file)."""
    if handler.headers.get("X-GDownloader-Token") != TOKEN:
        return False
    try:
        body = json.loads(raw)
    except Exception:
        return False
    action = body.get("action")
    if action == "terabox_file_info":
        children = [{"filename": rel.rsplit("/", 1)[-1], "size": len(data), "isFolder": False, "path": rel,
                     "sourceUrl": terabox_child_url(rel)} for rel, data in TERABOX_PLAIN.items()]
        _send_json(handler, {"filename": "Compartilhado", "size": sum(len(v) for v in TERABOX_PLAIN.values()),
                             "is_folder": True, "children": children})
        return True
    if action == "terabox_prepare_file":
        index = next((i for i, rel in enumerate(TERABOX_NAMES) if terabox_child_url(rel) == body.get("url")), -1)
        if index < 0:
            _send_json(handler, {"error": "Error: arquivo não encontrado"})
            return True
        with state_lock:
            TB_STATE["prepared"] += 1
            TB_STATE["leases"][body.get("lease")] = TB_STATE["leases"].get(body.get("lease"), 0) + 1
        rel = TERABOX_NAMES[index]
        _send_json(handler, {"url": f"{ORIGIN}/tb-file/{index}", "headers": {"Cookie": TERABOX_COOKIE, "User-Agent": "e2e"},
                             "size": len(TERABOX_PLAIN[rel]), "filename": rel.rsplit("/", 1)[-1], "fsId": str(index), "owned": True})
        return True
    if action == "terabox_release_file":
        with state_lock:
            released = TB_STATE["leases"].pop(body.get("lease"), 0)
            TB_STATE["released"] += released
        _send_json(handler, {"released": released})
        return True
    return False


def terabox_files(handler):
    """GET /tb-file/N (pede o cookie, redireciona) e /tb-data/N (bytes, com Range)."""
    path = handler._path()
    if not path.startswith(("/tb-file/", "/tb-data/")):
        return False
    index = int(path.rsplit("/", 1)[1])
    data = TERABOX_PLAIN[TERABOX_NAMES[index]]
    if path.startswith("/tb-file/"):
        if handler.headers.get("Cookie") != TERABOX_COOKIE:
            body = b'{"error_code":31045}'
            handler.send_response(403)
            handler.send_header("Content-Length", str(len(body)))
            handler.end_headers()
            handler.wfile.write(body)
            return True
        handler.send_response(302)
        handler.send_header("Location", f"/tb-data/{index}")
        handler.send_header("Content-Length", "0")
        handler.end_headers()
        return True
    start, end, status = 0, len(data) - 1, 200
    match = re.match(r"bytes=(\d+)-(\d*)", handler.headers.get("Range", ""))
    if match:
        start = int(match.group(1))
        end = min(int(match.group(2)), len(data) - 1) if match.group(2) else len(data) - 1
        status = 206
    handler.send_response(status)
    if status == 206:
        handler.send_header("Content-Range", f"bytes {start}-{end}/{len(data)}")
    handler.send_header("Content-Length", str(end - start + 1))
    handler.send_header("Accept-Ranges", "bytes")
    handler.end_headers()
    try:
        handler.wfile.write(data[start:end + 1])
    except (BrokenPipeError, ConnectionResetError):
        pass
    return True


def pcloud_dispatch(handler):
    """Pasta pública falsa. O Go só chega aqui com GDL_PCLOUD_API."""
    path = urllib.parse.unquote(handler._path())
    if path == "/publink/show":
        code = urllib.parse.parse_qs(urllib.parse.urlparse(handler.path).query).get("code", [""])[0]
        if code != "e2e":
            return False
        html = (
            '<html><script>var publinkData = {"result":0,"metadata":{"name":"PCloudAlbum",'
            '"isfolder":true,"contents":[{"name":"c.bin","isfolder":false,"fileid":1,"size":4},'
            '{"name":"extra","isfolder":true,"contents":[{"name":"d.bin","isfolder":false,'
            '"fileid":2,"size":4}]}]}};</script></html>'
        )
        body = html.encode()
        handler.send_response(200)
        handler.send_header("Content-Type", "text/html")
        handler.send_header("Content-Length", str(len(body)))
        handler.end_headers()
        handler.wfile.write(body)
        return True
    if path == "/getpublinkdownload":
        file_id = urllib.parse.parse_qs(urllib.parse.urlparse(handler.path).query).get("fileid", [""])[0]
        host = ORIGIN.split("://", 1)[1]
        body = json.dumps({"result": 0, "hosts": [host], "path": "/pcloud-bytes/" + file_id}).encode()
        handler.send_response(200)
        handler.send_header("Content-Type", "application/json")
        handler.send_header("Content-Length", str(len(body)))
        handler.end_headers()
        handler.wfile.write(body)
        return True
    if path == "/pcloud-bytes/1":
        body = b"cccc"
        handler.send_response(200)
        handler.send_header("Content-Type", "application/octet-stream")
        handler.send_header("Content-Length", str(len(body)))
        handler.end_headers()
        handler.wfile.write(body)
        return True
    if path == "/pcloud-bytes/2":
        body = b"dddd"
        handler.send_response(200)
        handler.send_header("Content-Type", "application/octet-stream")
        handler.send_header("Content-Length", str(len(body)))
        handler.end_headers()
        handler.wfile.write(body)
        return True
    return False


ONEDRIVE_ROOT = "/personal/e2e/Documents/Album"


def onedrive_dispatch(handler):
    """Pasta :f: falsa. O Go só chega aqui com GDL_ONEDRIVE_API."""
    path = urllib.parse.unquote(handler._path())
    if "/:f:/" in path:
        handler.send_response(302)
        handler.send_header("Set-Cookie", "FedAuth=anon; Path=/")
        handler.send_header("Location", "/personal/e2e/_layouts/15/onedrive.aspx?id=" + urllib.parse.quote(ONEDRIVE_ROOT))
        handler.send_header("Content-Length", "0")
        handler.end_headers()
        return True
    if path.startswith("/personal/e2e/_layouts/15/onedrive.aspx"):
        handler.send_response(200)
        handler.send_header("Content-Length", "0")
        handler.end_headers()
        return True
    needs_cookie = "GetFolderByServerRelativeUrl('" in path or path.endswith("/download.aspx")
    if needs_cookie and "FedAuth=anon" not in (handler.headers.get("Cookie") or ""):
        body = b"sem cookie"
        handler.send_response(401)
        handler.send_header("Content-Length", str(len(body)))
        handler.end_headers()
        handler.wfile.write(body)
        return True
    if "GetFolderByServerRelativeUrl('" in path:
        body = json.dumps({"d": {"results": onedrive_rows(path)}}).encode()
        handler.send_response(200)
        handler.send_header("Content-Type", "application/json;odata=verbose")
        handler.send_header("Content-Length", str(len(body)))
        handler.end_headers()
        handler.wfile.write(body)
        return True
    if path.endswith("/download.aspx"):
        source = urllib.parse.parse_qs(urllib.parse.urlparse(handler.path).query).get("SourceUrl", [""])[0]
        files = {
            ONEDRIVE_ROOT + "/a.bin": b"aaaa",
            ONEDRIVE_ROOT + "/extra/b.bin": b"bbbb",
        }
        body = files.get(source)
        if body is None:
            handler.send_response(404)
            handler.send_header("Content-Length", "0")
            handler.end_headers()
            return True
        handler.send_response(200)
        handler.send_header("Content-Type", "application/octet-stream")
        handler.send_header("Content-Length", str(len(body)))
        handler.end_headers()
        handler.wfile.write(body)
        return True
    return False


def onedrive_rows(path):
    marker = "GetFolderByServerRelativeUrl('"
    rest = path.split(marker, 1)[1]
    folder, _, kind = rest.partition("')/")
    if folder == ONEDRIVE_ROOT and kind == "Files":
        return [{"Name": "a.bin", "ServerRelativeUrl": ONEDRIVE_ROOT + "/a.bin", "Length": "4"}]
    if folder == ONEDRIVE_ROOT and kind == "Folders":
        return [
            {"Name": "Forms", "ServerRelativeUrl": ONEDRIVE_ROOT + "/Forms", "Length": "0"},
            {"Name": "extra", "ServerRelativeUrl": ONEDRIVE_ROOT + "/extra", "Length": "0"},
        ]
    if folder == ONEDRIVE_ROOT + "/extra" and kind == "Files":
        return [{"Name": "b.bin", "ServerRelativeUrl": ONEDRIVE_ROOT + "/extra/b.bin", "Length": "4"}]
    return []


def gdrive_body(raw_path):
    """Páginas falsas do Google Drive. O Go só usa isto com GDL_GDRIVE_API."""
    path, _, query = raw_path.partition("?")
    qs = urllib.parse.parse_qs(query)
    if path == "/drive/folders/e2edir":
        ivd = ('[[["a",["x"],"a.bin","text/plain",0,null,0,0,0,0,0,null,null,4],'
               '["e2esub",["x"],"extra","application/vnd.google-apps.folder",0,null,0,0,0,0,0,null,null,0]]]')
        html = "<title>DriveAlbum - Google Drive</title>window['_DRIVE_ivd'] = '" + ivd + "';"
        return html.encode(), "text/html"
    if path == "/drive/folders/e2esub":
        ivd = '[[["b",["x"],"b.bin","text/plain",0,null,0,0,0,0,0,null,null,4]]]'
        html = "<title>extra</title>window['_DRIVE_ivd'] = '" + ivd + "';"
        return html.encode(), "text/html"
    file_id = (qs.get("id") or [""])[0]
    if path == "/uc" and file_id == "a":
        return b"aaaa", "application/octet-stream"
    if path == "/uc" and file_id == "b":
        return b"bbbb", "application/octet-stream"
    return None


def mediafire_body(raw_path):
    """API e páginas falsas do MediaFire. O Go só usa isto com GDL_MEDIAFIRE_API."""
    path, _, query = raw_path.partition("?")
    qs = urllib.parse.parse_qs(query)
    key = (qs.get("folder_key") or [""])[0]
    kind = (qs.get("content_type") or [""])[0]
    if path == "/api/1.4/folder/get_info.php" and key == "e2edir":
        return json.dumps({"response": {"folder_info": {"name": "Album"}}}).encode(), "application/json"
    if path == "/api/1.4/folder/get_content.php" and key == "e2edir" and kind == "files":
        return json.dumps({"response": {"folder_content": {
            "files": [{
                "filename": "a.bin", "size": "4", "mimetype": "text/plain",
                "links": {"normal_download": "https://www.mediafire.com/file/a/a.bin"},
            }],
            "more_chunks": "no",
        }}}).encode(), "application/json"
    if path == "/api/1.4/folder/get_content.php" and key == "e2edir" and kind == "folders":
        return json.dumps({"response": {"folder_content": {
            "folders": [{"folderkey": "e2esub", "name": "extra"}],
            "more_chunks": "no",
        }}}).encode(), "application/json"
    if path == "/api/1.4/folder/get_content.php" and key == "e2esub" and kind == "files":
        return json.dumps({"response": {"folder_content": {
            "files": [{
                "filename": "b.bin", "size": "4",
                "links": {"normal_download": "https://www.mediafire.com/file/b/b.bin"},
            }],
            "more_chunks": "no",
        }}}).encode(), "application/json"
    if path == "/api/1.4/folder/get_content.php" and key == "e2esub" and kind == "folders":
        return json.dumps({"response": {"folder_content": {"folders": [], "more_chunks": "no"}}}).encode(), "application/json"
    if path == "/file/a/a.bin":
        return f'<a id="downloadButton" href="{ORIGIN}/mf/a.bin">baixar</a>'.encode(), "text/html"
    if path == "/file/b/b.bin":
        return f'<a id="downloadButton" href="{ORIGIN}/mf/b.bin">baixar</a>'.encode(), "text/html"
    if path == "/mf/a.bin":
        return b"aaaa", "application/octet-stream"
    if path == "/mf/b.bin":
        return b"bbbb", "application/octet-stream"
    return None


def gofile_body(path):
    """API falsa do Gofile. O Go só usa isto quando GDL_GOFILE_API aponta para ORIGIN."""
    if path == "/contents/e2efile":
        return json.dumps({
            "status": "ok",
            "data": {
                "children": {
                    "f1": {
                        "type": "file", "id": "f1", "name": "foto.bin", "size": 11,
                        "mimetype": "application/octet-stream",
                        "link": ORIGIN + "/gofile/foto.bin",
                    },
                },
            },
        }).encode(), "application/json"
    if path == "/contents/e2edir":
        return json.dumps({
            "status": "ok",
            "data": {
                "name": "Album",
                "children": {
                    "a1": {"type": "file", "id": "a1", "name": "a.bin", "size": 4, "mimetype": "text/plain", "link": ORIGIN + "/gofile/a.bin"},
                    "b2": {"type": "file", "id": "b2", "name": "b.bin", "size": 4, "link": ORIGIN + "/gofile/b.bin"},
                },
            },
        }).encode(), "application/json"
    if path == "/gofile/foto.bin":
        return b"gofile-file", "application/octet-stream"
    if path == "/gofile/a.bin":
        return b"aaaa", "application/octet-stream"
    if path == "/gofile/b.bin":
        return b"bbbb", "application/octet-stream"
    return None


def pixeldrain_body(path):
    """Respostas da API do PixelDrain para o e2e não bater no site real.

    O Go só usa isto quando GDL_PIXELDRAIN_API aponta para ORIGIN.
    """
    if path == "/api/file/e2e/info":
        return json.dumps({"name": "pixel.bin", "size": 11, "mime_type": "application/octet-stream"}).encode()
    if path == "/api/file/e2e":
        return b"pixel-bytes"
    if path == "/api/list/e2e":
        return json.dumps({
            "title": "Pacote",
            "files": [
                {"id": "a1", "name": "a.bin", "size": 4, "mime_type": "text/plain"},
                {"id": "b2", "name": "b.bin", "size": 4, "mime_type": "application/octet-stream"},
            ],
        }).encode()
    if path == "/api/file/a1":
        return b"aaaa"
    if path == "/api/file/b2":
        return b"bbbb"
    return None


class ThreadingServer(socketserver.ThreadingMixIn, http.server.HTTPServer):
    daemon_threads = True
    allow_reuse_address = True


origin = ThreadingServer(("127.0.0.1", 0), Handler)
threading.Thread(target=origin.serve_forever, daemon=True).start()
ORIGIN = f"http://127.0.0.1:{origin.server_address[1]}"


# --------------------------------------------------------------- SOCKS5 falso
class Socks5Server:
    """SOCKS5 local com usuário/senha; prova que o download passou por ele."""

    def __init__(self):
        self.users = []
        self.forwarded = 0
        self.sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        self.sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self.sock.bind(("127.0.0.1", 0))
        self.sock.listen(16)
        self.port = self.sock.getsockname()[1]
        threading.Thread(target=self._accept, daemon=True).start()

    def _accept(self):
        while True:
            try:
                conn, _ = self.sock.accept()
            except OSError:
                return
            threading.Thread(target=self._serve, args=(conn,), daemon=True).start()

    @staticmethod
    def _read(conn, n):
        buf = b""
        while len(buf) < n:
            piece = conn.recv(n - len(buf))
            if not piece:
                raise EOFError
            buf += piece
        return buf

    def _serve(self, conn):
        try:
            head = self._read(conn, 2)
            self._read(conn, head[1])
            conn.sendall(b"\x05\x02")
            ver = self._read(conn, 1)
            ulen = self._read(conn, 1)[0]
            user = self._read(conn, ulen).decode("utf-8", "replace")
            plen = self._read(conn, 1)[0]
            self._read(conn, plen)
            self.users.append(user)
            conn.sendall(b"\x01\x00")
            req = self._read(conn, 4)
            atyp = req[3]
            if atyp == 1:
                host = socket.inet_ntoa(self._read(conn, 4))
            elif atyp == 3:
                n = self._read(conn, 1)[0]
                host = self._read(conn, n).decode()
            else:
                host = socket.inet_ntoa(self._read(conn, 16))
            port = int.from_bytes(self._read(conn, 2), "big")
            target = socket.create_connection((host, port), timeout=10)
            conn.sendall(b"\x05\x00\x00\x01\x00\x00\x00\x00\x00\x00")
            self._relay(conn, target)
        except Exception:
            pass
        finally:
            try:
                conn.close()
            except Exception:
                pass

    def _relay(self, client, target):
        def pump(src, dst, count):
            try:
                while True:
                    data = src.recv(65536)
                    if not data:
                        break
                    dst.sendall(data)
                    count[0] += len(data)
            except Exception:
                pass
            finally:
                try:
                    dst.shutdown(socket.SHUT_WR)
                except Exception:
                    pass
        counter = [0]
        t1 = threading.Thread(target=pump, args=(client, target, counter), daemon=True)
        t2 = threading.Thread(target=pump, args=(target, client, counter), daemon=True)
        t1.start(); t2.start(); t1.join(); t2.join()
        self.forwarded += counter[0]
        try:
            target.close()
        except Exception:
            pass


def download_payload(stack, path, dest_name, extra=None, timeout=25):
    body = {"url": ORIGIN + path, "dest_dir": stack.dest, "filename": dest_name}
    if extra:
        body.update(extra)
    status, raw, _ = req(stack.front, "POST", "/downloads", body)
    if status not in (200, 201):
        raise RuntimeError(f"POST /downloads {path}: HTTP {status} {raw[:200]!r}")
    created = json.loads(raw)
    item = wait_status(stack.front, created["id"], ("complete", "error", "corrupted", "disk_full", "cancelled"), timeout)
    return created["id"], item


# ------------------------------------------------------------------- cenários
def scenario_main():
    root = new_root("main")
    stack = Stack(root, ENGINE)
    stack.start_go()
    rust, front, dest = stack.proc_r, stack.front, stack.dest
    try:
        print(f"== roteamento (motor Go: '{ENGINE or 'desligado'}')")
        s, b = jget(front, "/health")
        check("GET /health responde (Go)", s == 200, s)
        s, b = jget(front, "/downloads")
        check("GET /downloads chega ao Rust pelo Go e volta lista", s == 200 and isinstance(b, list), (s, b))
        s, b = jget(front, "/providers")
        check("GET /providers responde (Go)", s == 200 and isinstance(b, list) and len(b) > 5, s)
        s, _, h = req(front, "GET", "/downloads", headers={"Origin": "http://localhost:5173"})
        acao = [v for k, v in h.items() if k.lower() == "access-control-allow-origin"]
        check("CORS sai uma vez só (sem duplicar o do Rust)", len(acao) == 1, acao)
        s, _, _ = req(front, "POST", "/config/downloads", {"max_concurrent_downloads": 3})
        check("POST /config/downloads chega ao Rust (204)", s == 204, s)
        s, _, _ = req(front, "POST", "/config/tor-runtime", {"socks_port": None})
        check("POST /config/tor-runtime vai aos dois (204)", s == 204, s)
        s, _, _ = req(front, "GET", "/file-info/cache/stats")
        check("GET /file-info/cache/stats é atendido pelo Go (200)", s == 200, s)
        s, _, _ = req(front, "GET", "/file-info/cache?url=https://example.com/nao-existe")
        check("GET /file-info/cache sem entrada devolve 404", s == 404, s)
        s, _, _ = req(front, "DELETE", "/file-info/cache")
        check("DELETE /file-info/cache é atendido pelo Go (200)", s == 200, s)
        s, _, _ = req(front, "POST", "/internal/legacy-port", {"port": 1})
        check("POST /internal/legacy-port sem token é recusado", s == 403, s)
        apiport = open(os.path.join(stack.dbdir, "api-port")).read().strip()
        check("api-port tem a porta PÚBLICA (Go), não a do Rust", apiport == str(front), (apiport, front))

        # O Capturador de Links pede /file-info antes de enfileirar. Um link direto (host que
        # nenhum provider conhece) precisa ser respondido pelo Go: o Rust não sabe mais atendê-lo,
        # e antes deste teste esse caso só aparecia na interface, como "URL não reconhecida".
        info_url = urllib.parse.quote(ORIGIN + "/video.bin", safe="")
        s, info = jget(front, "/file-info?url=" + info_url)
        check("file-info de link direto devolve nome e tamanho (Capturador)",
              s == 200 and isinstance(info, dict) and info.get("name") == "video.bin" and info.get("size", 0) > 0,
              (s, info))

        # PixelDrain já não pode cair no Rust: o /file-info dele é do Go, com
        # servidor local (GDL_PIXELDRAIN_API) para não gastar o site real.
        px_file = urllib.parse.quote("https://pixeldrain.com/u/e2e", safe="")
        s, info = jget(front, "/file-info?url=" + px_file)
        check("file-info do PixelDrain (arquivo) vem do Go",
              s == 200 and isinstance(info, dict) and info.get("name") == "pixel.bin" and info.get("size") == 11
              and info.get("isFolder") is False,
              (s, info))
        px_list = urllib.parse.quote("https://pixeldrain.com/l/e2e", safe="")
        s, info = jget(front, "/file-info?url=" + px_list)
        children = info.get("children") if isinstance(info, dict) else None
        check("file-info do PixelDrain (lista) vem do Go com os filhos",
              s == 200 and isinstance(info, dict) and info.get("isFolder") is True and info.get("name") == "Pacote"
              and isinstance(children, list) and len(children) == 2
              and children[0].get("sourceUrl") == "https://pixeldrain.com/u/a1",
              (s, info))
        gf_file = urllib.parse.quote("https://gofile.io/d/e2efile", safe="")
        s, info = jget(front, "/file-info?url=" + gf_file)
        check("file-info do Gofile (arquivo) vem do Go",
              s == 200 and isinstance(info, dict) and info.get("name") == "foto.bin" and info.get("size") == 11
              and info.get("isFolder") is False,
              (s, info))
        gf_dir = urllib.parse.quote("https://gofile.io/d/e2edir", safe="")
        s, info = jget(front, "/file-info?url=" + gf_dir)
        children = info.get("children") if isinstance(info, dict) else None
        check("file-info do Gofile (pasta) vem do Go com os filhos",
              s == 200 and isinstance(info, dict) and info.get("isFolder") is True and info.get("name") == "Album"
              and isinstance(children, list) and len(children) == 2
              and children[0].get("sourceUrl") == "https://gofile.io/d/e2edir?file=a1",
              (s, info))
        mf_dir = urllib.parse.quote("https://www.mediafire.com/folder/e2edir/Album", safe="")
        s, info = jget(front, "/file-info?url=" + mf_dir)
        children = info.get("children") if isinstance(info, dict) else None
        paths = {c.get("path") for c in children} if isinstance(children, list) else set()
        check("file-info do MediaFire (pasta) vem do Go com subpasta",
              s == 200 and isinstance(info, dict) and info.get("isFolder") is True and info.get("name") == "Album"
              and paths == {"a.bin", "extra/b.bin"}
              and any(c.get("sourceUrl") == "https://www.mediafire.com/file/a/a.bin" for c in (children or [])),
              (s, info))
        gd_dir = urllib.parse.quote("https://drive.google.com/drive/folders/e2edir", safe="")
        s, info = jget(front, "/file-info?url=" + gd_dir)
        children = info.get("children") if isinstance(info, dict) else None
        paths = {c.get("path") for c in children} if isinstance(children, list) else set()
        check("file-info do Google Drive (pasta) vem do Go com subpasta",
              s == 200 and isinstance(info, dict) and info.get("isFolder") is True and info.get("name") == "DriveAlbum"
              and paths == {"a.bin", "extra/b.bin"}
              and any(c.get("sourceUrl") == "https://drive.google.com/file/d/a/view" for c in (children or [])),
              (s, info))
        od_dir = urllib.parse.quote("https://tenant.sharepoint.com/:f:/g/personal/e2e/token?e=1", safe="")
        s, info = jget(front, "/file-info?url=" + od_dir)
        children = info.get("children") if isinstance(info, dict) else None
        paths = {c.get("path") for c in children} if isinstance(children, list) else set()
        check("file-info do OneDrive (pasta :f:) vem do Go com subpasta",
              s == 200 and isinstance(info, dict) and info.get("isFolder") is True and info.get("name") == "Album"
              and paths == {"a.bin", "extra/b.bin"},
              (s, info))
        mg_dir = urllib.parse.quote(MEGA["folderUrl"], safe="")
        s, info = jget(front, "/file-info?url=" + mg_dir)
        children = info.get("children") if isinstance(info, dict) else None
        paths = {c.get("path") for c in children} if isinstance(children, list) else set()
        check("file-info do Mega (pasta cifrada) vem do Go com subpastas e os nomes abertos",
              s == 200 and isinstance(info, dict) and info.get("isFolder") is True and info.get("name") == "Pasta Teste"
              and paths == set(MEGA_PLAIN) and info.get("size") == sum(len(v) for v in MEGA_PLAIN.values())
              and all(str(c.get("sourceUrl", "")).startswith("https://mega.nz/file/") for c in (children or [])),
              (s, info))
        mg_file = urllib.parse.quote(MEGA["fileUrls"][0], safe="")
        s, info = jget(front, "/file-info?url=" + mg_file)
        check("file-info do Mega (arquivo) vem do Go",
              s == 200 and isinstance(info, dict) and info.get("name") == "raiz.txt" and info.get("size") == 9
              and info.get("isFolder") is False,
              (s, info))
        tb_dir = urllib.parse.quote(TERABOX_URL, safe="")
        s, info = jget(front, "/file-info?url=" + tb_dir)
        children = info.get("children") if isinstance(info, dict) else None
        paths = {c.get("path") for c in children} if isinstance(children, list) else set()
        check("file-info do TeraBox (pasta) vem do Go, pelo helper, com subpastas e tamanhos",
              s == 200 and isinstance(info, dict) and info.get("isFolder") is True and info.get("name") == "Compartilhado"
              and paths == set(TERABOX_PLAIN) and info.get("size") == sum(len(v) for v in TERABOX_PLAIN.values())
              and all(str(c.get("sourceUrl", "")).startswith("https://www.terabox.com/") for c in (children or [])),
              (s, info))
        yt_link = "https://www.youtube.com/watch?v=abc"
        s, info = jget(front, "/file-info?url=" + urllib.parse.quote(yt_link, safe=""))
        children = info.get("children") if isinstance(info, dict) else None
        check("file-info do YouTube (vídeo) vem do Go, pelo yt-dlp, com a lista de formatos",
              s == 200 and isinstance(info, dict) and info.get("name") == "Video Teste.mp4" and info.get("isFolder") is False
              and info.get("channelName") == "Canal" and len(children or []) >= 3
              and all("#ytdlp_format=" in str(c.get("sourceUrl", "")) for c in (children or [])),
              (s, info))
        s, info = jget(front, "/file-info?url=" + urllib.parse.quote("https://www.youtube.com/playlist?list=PLx", safe=""))
        check("file-info do YouTube (playlist) lista um filho por vídeo",
              s == 200 and isinstance(info, dict) and info.get("isFolder") is True and info.get("name") == "Lista Teste"
              and len(info.get("children") or []) == 2,
              (s, info))
        pc_dir = urllib.parse.quote("https://u.pcloud.link/publink/show?code=e2e", safe="")
        s, info = jget(front, "/file-info?url=" + pc_dir)
        children = info.get("children") if isinstance(info, dict) else None
        paths = {c.get("path") for c in children} if isinstance(children, list) else set()
        check("file-info do pCloud (pasta) vem do Go com subpasta",
              s == 200 and isinstance(info, dict) and info.get("isFolder") is True and info.get("name") == "PCloudAlbum"
              and paths == {"c.bin", "extra/d.bin"}
              and any(c.get("sourceUrl") == "1" for c in (children or [])),
              (s, info))

        if ENGINE:
            print("== download ponta a ponta pela fila, WebSocket aberto")
            ws_log = os.path.join(root, "ws.log")
            global node
            node = subprocess.Popen(["node", "-e", f"""
const ws = new WebSocket('ws://127.0.0.1:{front}/ws'); const fs = require('fs'); const out = [];
ws.onmessage = (m) => {{ out.push(JSON.parse(m.data)); fs.writeFileSync('{ws_log}', JSON.stringify(out)); }};
setTimeout(() => process.exit(0), 25000);
"""], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            time.sleep(1.0)
            s, b, _ = req(front, "POST", "/downloads", {"url": ORIGIN + "/video.bin", "dest_dir": dest, "filename": "video.bin"})
            created = json.loads(b) if s in (200, 201) else {}
            dl_id = created.get("id")
            check("POST /downloads cria o download", s in (200, 201) and bool(dl_id), (s, b[:200]))
            item = wait_status(front, dl_id, ("complete", "error")) if dl_id else None
            status = item.get("status") if item else None
            check("download termina como 'complete'", status == "complete", status)
            got = os.path.join(dest, "video.bin")
            sha = hashes["/video.bin"]
            ok_file = os.path.exists(got) and hashlib.sha256(open(got, "rb").read()).hexdigest() == sha
            check("arquivo baixado tem o mesmo sha256 da origem", ok_file)
            time.sleep(1.0)
            events = json.load(open(ws_log)) if os.path.exists(ws_log) else []
            types = {e.get("type") for e in events if e.get("id") == dl_id}
            check("WebSocket (via Go) entregou eventos do download", bool(types), types)
            check("WebSocket entregou 'complete'", "complete" in types, types)

            print("== motor Go ligado: o download acima foi dele")
            s, items = jget(front, "/downloads")
            mine = [i for i in items if i["id"] == dl_id]
            check("item aparece na lista unificada", len(mine) == 1 and mine[0]["provider"] in ENGINE.split(","), mine)
            s2, rust_items = jget(stack.rust_port, "/downloads")
            check("o Rust, consultado direto, NÃO conhece esse download (foi o motor Go)",
                  s2 == 200 and not any(i["id"] == dl_id for i in rust_items), rust_items)

            if "PixelDrain" in ENGINE.split(","):
                s, b, _ = req(front, "POST", "/downloads", {
                    "url": "https://pixeldrain.com/l/e2e", "dest_dir": dest,
                })
                created = json.loads(b) if s in (200, 201) else {}
                px_id = created.get("id")
                px_item = wait_status(front, px_id, ("complete", "error")) if px_id else None
                px_status = px_item.get("status") if px_item else None
                folder = os.path.join(dest, "Pacote")
                files_ok = os.path.isfile(os.path.join(folder, "a.bin")) and os.path.isfile(os.path.join(folder, "b.bin"))
                check("lista do PixelDrain baixa os dois arquivos na pasta",
                      px_status == "complete" and created.get("provider") == "PixelDrain" and files_ok,
                      (s, px_status, created.get("provider"), files_ok))
            if "Gofile" in ENGINE.split(","):
                s, b, _ = req(front, "POST", "/downloads", {
                    "url": "https://gofile.io/d/e2edir", "dest_dir": dest,
                })
                created = json.loads(b) if s in (200, 201) else {}
                gf_id = created.get("id")
                gf_item = wait_status(front, gf_id, ("complete", "error")) if gf_id else None
                gf_status = gf_item.get("status") if gf_item else None
                folder = os.path.join(dest, "Album")
                files_ok = os.path.isfile(os.path.join(folder, "a.bin")) and os.path.isfile(os.path.join(folder, "b.bin"))
                check("pasta do Gofile baixa os dois arquivos",
                      gf_status == "complete" and created.get("provider") == "Gofile" and files_ok,
                      (s, gf_status, created.get("provider"), files_ok))
            if "MediaFire" in ENGINE.split(","):
                s, b, _ = req(front, "POST", "/downloads", {
                    "url": "https://www.mediafire.com/folder/e2edir/Album", "dest_dir": dest,
                })
                created = json.loads(b) if s in (200, 201) else {}
                mf_id = created.get("id")
                mf_item = wait_status(front, mf_id, ("complete", "error")) if mf_id else None
                mf_status = mf_item.get("status") if mf_item else None
                folder = os.path.join(dest, "Album")
                files_ok = os.path.isfile(os.path.join(folder, "a.bin")) and os.path.isfile(os.path.join(folder, "extra", "b.bin"))
                check("pasta do MediaFire baixa arquivo e subpasta",
                      mf_status == "complete" and created.get("provider") == "MediaFire" and files_ok,
                      (s, mf_status, created.get("provider"), files_ok, b[:240]))
            if "Google Drive" in ENGINE.split(","):
                s, b, _ = req(front, "POST", "/downloads", {
                    "url": "https://drive.google.com/drive/folders/e2edir", "dest_dir": dest,
                })
                created = json.loads(b) if s in (200, 201) else {}
                gd_id = created.get("id")
                gd_item = wait_status(front, gd_id, ("complete", "error")) if gd_id else None
                gd_status = gd_item.get("status") if gd_item else None
                folder = os.path.join(dest, "DriveAlbum")
                files_ok = os.path.isfile(os.path.join(folder, "a.bin")) and os.path.isfile(os.path.join(folder, "extra", "b.bin"))
                check("pasta do Google Drive baixa arquivo e subpasta",
                      gd_status == "complete" and created.get("provider") == "Google Drive" and files_ok,
                      (s, gd_status, created.get("provider"), files_ok, b[:240]))
            if "OneDrive" in ENGINE.split(","):
                s, b, _ = req(front, "POST", "/downloads", {
                    "url": "https://tenant.sharepoint.com/:f:/g/personal/e2e/token?e=1", "dest_dir": dest,
                })
                created = json.loads(b) if s in (200, 201) else {}
                od_id = created.get("id")
                od_item = wait_status(front, od_id, ("complete", "error")) if od_id else None
                od_status = od_item.get("status") if od_item else None
                folder = os.path.join(dest, "Album")
                files_ok = os.path.isfile(os.path.join(folder, "a.bin")) and os.path.isfile(os.path.join(folder, "extra", "b.bin"))
                check("pasta do OneDrive baixa arquivo e subpasta",
                      od_status == "complete" and created.get("provider") == "OneDrive" and files_ok,
                      (s, od_status, created.get("provider"), files_ok, b[:240]))
            if "Mega" in ENGINE.split(","):
                s, b, _ = req(front, "POST", "/downloads", {"url": MEGA["folderUrl"], "dest_dir": dest})
                created = json.loads(b) if s in (200, 201) else {}
                mg_id = created.get("id")
                mg_item = wait_status(front, mg_id, ("complete", "error")) if mg_id else None
                mg_status = mg_item.get("status") if mg_item else None
                folder = os.path.join(dest, "Pasta Teste")
                got = {}
                for rel in MEGA_PLAIN:
                    path = os.path.join(folder, *rel.split("/"))
                    got[rel] = open(path, "rb").read() if os.path.isfile(path) else None
                check("pasta do Mega baixa, decifra e cria as subpastas",
                      mg_status == "complete" and created.get("provider") == "Mega" and got == MEGA_PLAIN,
                      (s, mg_status, created.get("provider"), {k: (v is not None) for k, v in got.items()}, b[:240]))
            if "Terabox" in ENGINE.split(","):
                s, b, _ = req(front, "POST", "/downloads", {"url": TERABOX_URL, "dest_dir": dest})
                created = json.loads(b) if s in (200, 201) else {}
                tb_id = created.get("id")
                tb_item = wait_status(front, tb_id, ("complete", "error")) if tb_id else None
                tb_status = tb_item.get("status") if tb_item else None
                folder = os.path.join(dest, "Compartilhado")
                got = {}
                for rel in TERABOX_PLAIN:
                    path = os.path.join(folder, *rel.split("/"))
                    got[rel] = open(path, "rb").read() if os.path.isfile(path) else None
                check("pasta do TeraBox baixa com a sessão do helper e cria as subpastas",
                      tb_status == "complete" and created.get("provider") == "Terabox" and got == TERABOX_PLAIN,
                      (s, tb_status, created.get("provider"), {k: (v is not None) for k, v in got.items()}, b[:240]))
                wait_until(lambda: TB_STATE["released"] == len(TERABOX_PLAIN), timeout=10)
                check("o TeraBox apaga da conta cada cópia temporária (uma por arquivo)",
                      TB_STATE["prepared"] == len(TERABOX_PLAIN) and TB_STATE["released"] == len(TERABOX_PLAIN),
                      dict(TB_STATE))
            if "YouTube" in ENGINE.split(","):
                chosen = yt_link + "#ytdlp_format=18&ytdlp_merge_format=mp4"
                s, b, _ = req(front, "POST", "/downloads", {"url": yt_link, "dest_dir": dest, "selected_children": [chosen]})
                created = json.loads(b) if s in (200, 201) else {}
                yt_id = created.get("id")
                yt_item = wait_status(front, yt_id, ("complete", "error")) if yt_id else None
                yt_path = os.path.join(dest, "Video Teste.mp4")
                yt_ok = os.path.isfile(yt_path) and open(yt_path, "rb").read(12)[4:8] == b"ftyp"
                check("vídeo do YouTube baixa pelo yt-dlp, vira 'complete' e o arquivo é um MP4",
                      yt_item is not None and yt_item.get("status") == "complete" and created.get("provider") == "YouTube" and yt_ok,
                      (s, yt_item and yt_item.get("status"), yt_item and yt_item.get("error"), yt_ok))
                s, b, _ = req(front, "POST", "/downloads", {"url": "https://www.youtube.com/playlist?list=PLx", "dest_dir": dest})
                created = json.loads(b) if s in (200, 201) else {}
                pl_id = created.get("id")
                pl_item = wait_status(front, pl_id, ("complete", "error")) if pl_id else None
                pl_ok = all(os.path.isfile(os.path.join(dest, "Lista Teste", n)) for n in ("t_v1.mp4", "t_v2.mp4"))
                check("playlist do YouTube baixa um arquivo por vídeo dentro da pasta da playlist",
                      pl_item is not None and pl_item.get("status") == "complete" and pl_ok,
                      (s, pl_item and pl_item.get("status"), pl_item and pl_item.get("error"), pl_ok))
            if "pCloud" in ENGINE.split(","):
                s, b, _ = req(front, "POST", "/downloads", {
                    "url": "https://u.pcloud.link/publink/show?code=e2e", "dest_dir": dest,
                })
                created = json.loads(b) if s in (200, 201) else {}
                pc_id = created.get("id")
                pc_item = wait_status(front, pc_id, ("complete", "error")) if pc_id else None
                pc_status = pc_item.get("status") if pc_item else None
                folder = os.path.join(dest, "PCloudAlbum")
                files_ok = os.path.isfile(os.path.join(folder, "c.bin")) and os.path.isfile(os.path.join(folder, "extra", "d.bin"))
                check("pasta do pCloud baixa arquivo e subpasta",
                      pc_status == "complete" and created.get("provider") == "pCloud" and files_ok,
                      (s, pc_status, created.get("provider"), files_ok, b[:240]))
        else:
            print("== motor desligado: o Rust não reconhece mais Direct HTTP (fica com o motor Go)")
            s, _, _ = req(front, "POST", "/downloads", {"url": ORIGIN + "/video.bin", "dest_dir": dest, "filename": "video.bin"})
            check("POST /downloads de link solto com motor desligado é recusado (400)", s == 400, s)
            print("== Rust cai e volta (porta nova) sem a interface precisar mudar de porta")
            kill_tree(rust)
            rust.wait()
            time.sleep(0.5)
            s, _, _ = req(front, "GET", "/downloads")
            check("com o Rust morto /downloads responde erro (502)", s in (502, 503), s)
            s, _ = jget(front, "/health")
            check("com o Rust morto /health (Go) continua de pé", s == 200, s)
            stack.start_rust(ENGINE)
            s, _, _ = req(front, "POST", "/internal/legacy-port", {"port": stack.rust_port}, {"X-Helper-Token": TOKEN})
            check("Electron avisa a porta nova do Rust (204)", s == 204, s)
            s, items = jget(front, "/downloads")
            check("depois do aviso /downloads volta a funcionar", s == 200 and isinstance(items, list), s)
    finally:
        stack.stop()


def scenario_a9():
    print("== A9: duplicados, known-urls e pause-all enxergam o motor")
    root = new_root("a9")
    for p in ("/small.bin", "/slow.bin"):
        reset_stats(p)
    stack = Stack(root, ENGINE)
    stack.start_go()
    try:
        # Dois downloads com a mesma URL => mesmo identity_key (duplicado).
        r1, _ = download_payload(stack, "/small.bin", "dup1.bin")
        r2, _ = download_payload(stack, "/small.bin", "dup2.bin")
        s, groups = jget(stack.front, "/downloads/duplicates")
        ids = set()
        if isinstance(groups, list):
            for group in groups:
                for item in group.get("items", []):
                    ids.add(item.get("id"))
        check("GET /downloads/duplicates inclui os dois itens do motor",
              s == 200 and r1 in ids and r2 in ids, (s, groups))

        body = {"urls": [ORIGIN + "/small.bin#frag", ORIGIN + "/nao-existe.bin"]}
        s, raw, _ = req(stack.front, "POST", "/downloads/known-urls", body)
        parsed = json.loads(raw) if raw else {}
        entry = (parsed.get("known") or {}).get(ORIGIN + "/small.bin#frag")
        check("POST /downloads/known-urls marca item do motor como queue",
              s == 200 and entry is not None and entry.get("location") == "queue"
              and entry.get("filename") in ("dup1.bin", "dup2.bin") and entry.get("status") == "Complete", (s, parsed))
        check("POST /downloads/known-urls não marca URL desconhecida",
              ORIGIN + "/nao-existe.bin" not in (parsed.get("known") or {}), parsed)

        # pause-all / resume-all: precisa de um item ativo do motor.
        st, raw, _ = req(stack.front, "POST", "/downloads",
                         {"url": ORIGIN + "/slow.bin", "dest_dir": stack.dest, "filename": "pausa.bin"})
        slow_id = json.loads(raw)["id"] if st in (200, 201) else None
        s, raw, _ = req(stack.front, "POST", "/downloads/pause-all")
        paused = json.loads(raw) if raw else {}
        check("pause-all devolve contagem do motor (paused >= 1)",
              slow_id is not None and s == 200 and paused.get("paused", 0) >= 1, (s, raw[:200]))
        item = wait_status(stack.front, slow_id, "paused", timeout=5)
        check("pause-all pausou o item do motor", item is not None, get_item(stack.front, slow_id))
        s, raw, _ = req(stack.front, "POST", "/downloads/resume-all")
        resumed = json.loads(raw) if raw else {}
        check("resume-all devolve contagem do motor (resumed >= 1)",
              s == 200 and resumed.get("resumed", 0) >= 1, (s, raw[:200]))
        item = wait_status(stack.front, slow_id, "complete", timeout=20)
        check("resume-all retoma e o item do motor conclui", item is not None and item.get("status") == "complete",
              item.get("status") if item else None)
    finally:
        stack.stop()


def scenario_parts():
    print("== a) partes paralelas (com Range) e fluxo único (sem Range)")
    root = new_root("parts")
    reset_stats("/slow.bin")
    reset_stats("/norange.bin")
    stack = Stack(root, ENGINE)
    stack.start_go()
    try:
        before = path_stats("/slow.bin")["ranges"]
        body = {"url": ORIGIN + "/slow.bin", "dest_dir": stack.dest, "filename": "partes.bin", "parallel_parts": 4}
        s, raw, _ = req(stack.front, "POST", "/downloads", body)
        item = json.loads(raw) if s in (200, 201) else {}
        dl_id = item.get("id")
        observed = set()

        def poll_parts():
            for name in os.listdir(stack.dest):
                m = re.match(r"partes\.bin\.part(\d+)$", name)
                if m:
                    observed.add(int(m.group(1)))
            return len(observed) >= 1

        wait_until(poll_parts, timeout=5, every=0.01)
        done = wait_status(stack.front, dl_id, ("complete", "error", "corrupted"), timeout=30) if dl_id else None
        check("download em partes conclui", done is not None and done.get("status") == "complete",
              done.get("status") if done else None)
        if done and done.get("status") == "complete":
            path = os.path.join(stack.dest, "partes.bin")
            ok = os.path.exists(path) and hashlib.sha256(open(path, "rb").read()).hexdigest() == hashes["/slow.bin"]
            check("arquivo juntado das partes tem o sha256 da origem", ok)
        check("surgiram arquivos .partN durante o download", bool(observed), sorted(observed))
        check("origem recebeu pedidos Range para as partes", path_stats("/slow.bin")["ranges"] - before >= 2,
              path_stats("/slow.bin")["ranges"] - before)
        leftovers = [n for n in os.listdir(stack.dest) if re.match(r"partes\.bin\.part\d+$", n)]
        check("partes temporárias foram removidas ao concluir", not leftovers, leftovers)

        before_no = path_stats("/norange.bin")["ranges"]
        _, item2 = download_payload(stack, "/norange.bin", "semrange.bin", {"parallel_parts": 4}, timeout=20)
        check("origem sem Range baixa em fluxo único e conclui", item2 is not None and item2.get("status") == "complete",
              item2.get("status") if item2 else None)
        if item2 and item2.get("status") == "complete":
            path = os.path.join(stack.dest, "semrange.bin")
            ok = os.path.exists(path) and hashlib.sha256(open(path, "rb").read()).hexdigest() == hashes["/norange.bin"]
            check("arquivo sem Range tem o sha256 da origem", ok)
        check("origem sem Range não recebeu pedido Range", path_stats("/norange.bin")["ranges"] - before_no == 0)
    finally:
        stack.stop()


def scenario_pause():
    print("== b) pausa e retomada no meio sem baixar tudo de novo")
    root = new_root("pause")
    reset_stats("/slow.bin")
    stack = Stack(root, ENGINE)
    stack.start_go()
    try:
        body = {"url": ORIGIN + "/slow.bin", "dest_dir": stack.dest, "filename": "pausa.bin"}
        s, raw, _ = req(stack.front, "POST", "/downloads", body)
        dl_id = json.loads(raw)["id"]
        ok_start = wait_until(lambda: path_stats("/slow.bin")["bytes"] >= 1024 * 1024, timeout=10, every=0.02)
        s, _, _ = req(stack.front, "POST", f"/downloads/{dl_id}/pause")
        paused_item = wait_status(stack.front, dl_id, "paused", timeout=5)
        check("pause no meio entra em 'paused'", ok_start and s == 204 and paused_item is not None, (s, paused_item))
        at_pause = path_stats("/slow.bin")["bytes"]
        time.sleep(0.4)
        after_wait = path_stats("/slow.bin")["bytes"]
        check("depois de pausar a origem para de servir", after_wait - at_pause < 512 * 1024, after_wait - at_pause)
        s, _, _ = req(stack.front, "POST", f"/downloads/{dl_id}/resume")
        done = wait_status(stack.front, dl_id, ("complete", "error"), timeout=30)
        check("resume conclui o download", s == 204 and done is not None and done.get("status") == "complete",
              done.get("status") if done else None)
        if done and done.get("status") == "complete":
            path = os.path.join(stack.dest, "pausa.bin")
            ok = os.path.exists(path) and hashlib.sha256(open(path, "rb").read()).hexdigest() == hashes["/slow.bin"]
            check("arquivo retomado tem o sha256 da origem", ok)
        total = path_stats("/slow.bin")["bytes"]
        size = len(payloads["/slow.bin"])
        check("origem serviu menos que baixar tudo de novo (< 1,5x)",
              at_pause > 0 and total < int(size * 1.5), (at_pause, total, size))
    finally:
        stack.stop()


def scenario_speed_limit():
    print("== c) limite de velocidade reduz a taxa de verdade")
    root = new_root("speed")
    reset_stats("/sizelimit.bin")
    stack = Stack(root, ENGINE)
    stack.start_go()
    try:
        s, _, _ = req(stack.front, "POST", "/config/downloads",
                      {"max_concurrent_downloads": 3, "speed_limit_kib": 512})
        check("POST /config/downloads com speed_limit_kib aceito", s == 204, s)
        started = time.time()
        body = {"url": ORIGIN + "/sizelimit.bin", "dest_dir": stack.dest, "filename": "limitado.bin"}
        st, raw, _ = req(stack.front, "POST", "/downloads", body)
        dl_id = json.loads(raw)["id"]
        done = wait_status(stack.front, dl_id, ("complete", "error"), timeout=20, check_every=0.05)
        elapsed = time.time() - started
        check("download com limite conclui", st in (200, 201) and done is not None and done.get("status") == "complete",
              done.get("status") if done else None)
        # 1 MiB a 512 KiB/s = ~2 s; sem limite local levaria < 0,3 s.
        check("download a 512 KiB/s de 1 MiB leva >= 1,5 s", elapsed >= 1.5, round(elapsed, 2))
        req(stack.front, "POST", "/config/downloads", {"max_concurrent_downloads": 3, "speed_limit_kib": 0})
    finally:
        stack.stop()


def scenario_rate_limit():
    print("== d) rate limit: origem responde RATE_LIMIT e o motor espera e conclui")
    root = new_root("ratelimit")
    reset_stats("/ratelimit.bin")
    stack = Stack(root, ENGINE)
    stack.start_go()
    try:
        body = {"url": ORIGIN + "/ratelimit.bin", "dest_dir": stack.dest, "filename": "limite.bin"}
        st, raw, _ = req(stack.front, "POST", "/downloads", body)
        dl_id = json.loads(raw)["id"]
        saw = wait_until(lambda: (get_item(stack.front, dl_id) or {}).get("status") == "rate_limited",
                         timeout=5, every=0.03)
        check("download entra em 'rate_limited'", saw, get_item(stack.front, dl_id))
        done = wait_status(stack.front, dl_id, ("complete", "error"), timeout=12)
        check("depois do rate limit o motor espera e conclui",
              done is not None and done.get("status") == "complete", done.get("status") if done else None)
        if done and done.get("status") == "complete":
            path = os.path.join(stack.dest, "limite.bin")
            ok = os.path.exists(path) and hashlib.sha256(open(path, "rb").read()).hexdigest() == hashes["/ratelimit.bin"]
            check("arquivo após rate limit tem o sha256 da origem", ok)
        check("origem recebeu a nova tentativa", path_stats("/ratelimit.bin")["gets"] >= 2,
              path_stats("/ratelimit.bin")["gets"])
    finally:
        stack.stop()


def scenario_bad_hash():
    print("== e) hash esperado errado termina 'corrupted' sem nova tentativa")
    root = new_root("badhash")
    reset_stats("/badhash.bin")
    stack = Stack(root, ENGINE)
    stack.start_go()
    try:
        url = ORIGIN + "/badhash.bin#sha256=" + "0" * 64
        body = {"url": url, "dest_dir": stack.dest, "filename": "ruim.bin"}
        st, raw, _ = req(stack.front, "POST", "/downloads", body)
        dl_id = json.loads(raw)["id"]
        done = wait_status(stack.front, dl_id, ("corrupted", "error", "complete"), timeout=15)
        check("download com hash errado termina 'corrupted'",
              st in (200, 201) and done is not None and done.get("status") == "corrupted",
              done.get("status") if done else None)
        check("erro de integridade marcado como kind integrity",
              done is not None and done.get("error_kind") == "integrity", done.get("error_kind") if done else None)
        time.sleep(1.2)
        gets = path_stats("/badhash.bin")["gets"]
        check("hash errado não gera nova tentativa", gets == 1, gets)
    finally:
        stack.stop()


def scenario_captcha():
    print("== f) token de captcha acorda um download do motor")
    root = new_root("captcha")
    reset_stats("/captcha.bin")
    stack = Stack(root, ENGINE)
    stack.start_go()
    try:
        body = {"url": ORIGIN + "/captcha.bin", "dest_dir": stack.dest, "filename": "captcha.bin"}
        st, raw, _ = req(stack.front, "POST", "/downloads", body)
        dl_id = json.loads(raw)["id"]
        waiting = wait_status(stack.front, dl_id, "waiting_captcha", timeout=8)
        check("download pede captcha (waiting_captcha)", st in (200, 201) and waiting is not None,
              waiting.get("status") if waiting else None)
        s, raw, _ = req(stack.front, "POST", "/captcha/submit", {"id": dl_id, "token": "token-e2e"})
        check("POST /captcha/submit aceito para o id do motor", s == 200 and b"ok" in raw, (s, raw[:120]))
        done = wait_status(stack.front, dl_id, ("complete", "error"), timeout=15)
        check("token acorda e o download conclui",
              done is not None and done.get("status") == "complete", done.get("status") if done else None)
        if done and done.get("status") == "complete":
            path = os.path.join(stack.dest, "captcha.bin")
            ok = os.path.exists(path) and hashlib.sha256(open(path, "rb").read()).hexdigest() == hashes["/captcha.bin"]
            check("arquivo após captcha tem o sha256 da origem", ok)
    finally:
        stack.stop()


def scenario_tor():
    print("== g) rota Tor por SOCKS5 local sem iniciar o Tor")
    root = new_root("tor")
    reset_stats("/tor.bin")
    stack = Stack(root, ENGINE)
    stack.start_go()
    socks = Socks5Server()
    try:
        s, _, _ = req(stack.front, "POST", "/config/tor-runtime", {"socks_port": socks.port})
        check("POST /config/tor-runtime com porta SOCKS aceito", s == 204, s)
        body = {"url": ORIGIN + "/tor.bin", "dest_dir": stack.dest, "filename": "via-tor.bin", "tor_required": True}
        st, raw, _ = req(stack.front, "POST", "/downloads", body)
        dl_id = json.loads(raw)["id"]
        done = wait_status(stack.front, dl_id, ("complete", "error", "pending"), timeout=15)
        check("download com Tor obrigatório conclui pelo SOCKS",
              st in (200, 201) and done is not None and done.get("status") == "complete",
              done.get("status") if done else None)
        used = any(u.startswith("gdl-") for u in socks.users)
        check("o SOCKS local recebeu o usuário isolado do motor", used, socks.users)
        route = (done or {}).get("network_route") or {}
        check("item registra rota Tor isolada", route.get("mode") == "tor" and route.get("isolated") is True, route)
        if done and done.get("status") == "complete":
            path = os.path.join(stack.dest, "via-tor.bin")
            ok = os.path.exists(path) and hashlib.sha256(open(path, "rb").read()).hexdigest() == hashes["/tor.bin"]
            check("arquivo via Tor tem o sha256 da origem", ok)
        req(stack.front, "POST", "/config/tor-runtime", {"socks_port": None})
    finally:
        stack.stop()
        try:
            socks.sock.close()
        except Exception:
            pass


def scenario_restart_go():
    print("== h) reinício do Go no meio: Restore volta a fila e conclui")
    root = new_root("restartgo")
    reset_stats("/slow.bin")
    stack = Stack(root, ENGINE)
    stack.start_go()
    try:
        body = {"url": ORIGIN + "/slow.bin", "dest_dir": stack.dest, "filename": "reinicio.bin"}
        st, raw, _ = req(stack.front, "POST", "/downloads", body)
        dl_id = json.loads(raw)["id"]
        ok_start = wait_until(lambda: path_stats("/slow.bin")["bytes"] >= 2 * 1024 * 1024,
                              timeout=10, every=0.02)
        check("download começou antes do reinício", st in (200, 201) and ok_start)
        stack.stop_go()
        baseline = path_stats("/slow.bin")["bytes"]
        stack.start_go()
        done = wait_status(stack.front, dl_id, ("complete", "error"), timeout=30)
        check("depois de reiniciar o Go a fila do motor volta e conclui",
              done is not None and done.get("status") == "complete", done.get("status") if done else None)
        if done and done.get("status") == "complete":
            path = os.path.join(stack.dest, "reinicio.bin")
            ok = os.path.exists(path) and hashlib.sha256(open(path, "rb").read()).hexdigest() == hashes["/slow.bin"]
            check("arquivo após reinício tem o sha256 da origem", ok)
        served_after = path_stats("/slow.bin")["bytes"] - baseline
        size = len(payloads["/slow.bin"])
        check("reinício não baixou o arquivo inteiro de novo", served_after < int(size * 0.95),
              (served_after, size))
    finally:
        stack.stop()


def seed_partial_direct_http(stack, dl_id, url, dest_path, payload, parts, fraction):
    """Grava o estado que o Rust deixava ao pausar: .partN + direct_http_parts.

    Usado quando o binário do Rust já não tem mais o provider Direct HTTP
    (ele pertence ao motor Go). O formato é o mesmo que o Rust gravava
    (chave "{url}\n{dest_path}", ETag, Last-Modified, 4 partes iguais).
    """
    total = len(payload)
    now = int(time.time())
    con = sqlite3.connect(stack.db, timeout=5)
    try:
        con.execute(
            "INSERT INTO downloads (id,url,provider,identity_key,filename,dest_path,size,"
            "bytes_downloaded,status,parallel_parts,created_at,updated_at) "
            "VALUES (?,?,?,?,?,?,?,?,?,?,?,?)",
            (dl_id, url, "Direct HTTP", "direct_http::" + url + "::file::",
             os.path.basename(dest_path), dest_path, total, 0, "paused", parts, now, now),
        )
        key = url + "\n" + dest_path
        for index in range(parts):
            start = (total * index) // parts
            end = ((total * (index + 1)) // parts) - 1
            part_len = end - start + 1
            take = int(part_len * fraction)
            part_path = f"{dest_path}.part{index}"
            with open(part_path, "wb") as fh:
                fh.write(payload[start:start + take])
            con.execute(
                "INSERT INTO direct_http_parts (download_key,part_index,url,etag,last_modified,"
                "start_byte,end_byte,bytes_downloaded,updated_at) VALUES (?,?,?,?,?,?,?,?,?)",
                (key, index, url, ETAG, LAST_MODIFIED, start, end, take, now),
            )
        con.execute("UPDATE downloads SET bytes_downloaded = ? WHERE id = ?",
                    (int(total * fraction), dl_id))
        con.commit()
    finally:
        con.close()


def scenario_cross_backend():
    print("== i) retomada entre backends: Rust começa, Go termina pelas partes deixadas")
    root = new_root("cross")
    reset_stats("/slow.bin")
    stack = Stack(root, "")
    dl_id = None
    seed_mode = False
    try:
        url = ORIGIN + "/slow.bin"
        s, info = jget(stack.rust_port, "/detect?url=" + urllib.parse.quote(url, safe=""))
        rust_has_direct = s == 200 and isinstance(info, dict) and info.get("name") == "Direct HTTP"
        if rust_has_direct:
            stack.start_go("")
            body = {"url": url, "dest_dir": stack.dest, "filename": "entre.bin", "parallel_parts": 4}
            st, raw, _ = req(stack.front, "POST", "/downloads", body)
            dl_id = json.loads(raw)["id"] if st in (200, 201) else None
            check("Rust aceita e começa o download Direct HTTP", dl_id is not None, (st, raw[:200]))
            ok_parts = wait_until(lambda: any(n.startswith("entre.bin.part") for n in os.listdir(stack.dest)),
                                  timeout=8, every=0.02)
            ok_bytes = wait_until(lambda: path_stats("/slow.bin")["bytes"] >= 2 * 1024 * 1024,
                                  timeout=10, every=0.02)
            s, _, _ = req(stack.front, "POST", f"/downloads/{dl_id}/pause")
            paused = wait_status(stack.front, dl_id, "paused", timeout=6)
            parts_on_disk = sorted(n for n in os.listdir(stack.dest) if n.startswith("entre.bin.part"))
            rows = 0
            try:
                con = sqlite3.connect(stack.db, timeout=3)
                rows = con.execute("SELECT COUNT(*) FROM direct_http_parts").fetchone()[0]
                con.close()
            except Exception:
                rows = 0
            check("Rust pausou no meio deixando .partN no disco", ok_parts and ok_bytes and s == 204
                  and paused is not None and len(parts_on_disk) >= 2, (ok_parts, ok_bytes, s, parts_on_disk))
            check("tabela direct_http_parts tem linhas do Rust", rows >= 2, rows)
            stack.stop()
            stack = Stack(root, "Direct HTTP")
            stack.start_go("Direct HTTP")
        else:
            # O Rust já não tem Direct HTTP: passa a ser do motor Go. Para provar
            # que o Go lê o MESMO formato de retomada que o Rust gravava, criamos
            # as partes e a tabela exatamente como o Rust fazia.
            seed_mode = True
            dl_id = "cross-seed-1"
            seed_partial_direct_http(stack, dl_id, url, os.path.join(stack.dest, "entre.bin"),
                                     payloads["/slow.bin"], 4, 0.25)
            check("Rust não tem mais Direct HTTP (host é do motor Go)", True)
            stack.start_go("Direct HTTP")
            check("estado parcial no formato do Rust (.partN + direct_http_parts) criado", True)

        s, items = jget(stack.front, "/downloads")
        listed = [i for i in items if i.get("id") == dl_id] if isinstance(items, list) else []
        check("motor Go restaurou o item de Direct HTTP ao reiniciar", len(listed) == 1, items)
        baseline = path_stats("/slow.bin")["bytes"]
        s, _, _ = req(stack.front, "POST", f"/downloads/{dl_id}/resume")
        done = wait_status(stack.front, dl_id, ("complete", "error"), timeout=30)
        check("motor Go termina o arquivo a partir das partes deixadas",
              s == 204 and done is not None and done.get("status") == "complete",
              done.get("status") if done else None)
        if done and done.get("status") == "complete":
            path = os.path.join(stack.dest, "entre.bin")
            ok = os.path.exists(path) and hashlib.sha256(open(path, "rb").read()).hexdigest() == hashes["/slow.bin"]
            check("arquivo retomado entre backends tem o sha256 da origem", ok)
        served_after = path_stats("/slow.bin")["bytes"] - baseline
        size = len(payloads["/slow.bin"])
        check("motor Go não baixou o arquivo inteiro do zero", served_after < int(size * 0.95),
              (served_after, size, "seed" if seed_mode else "rust"))
    finally:
        stack.stop()


def scenario_contract():
    print("== contrato: Go responde igual aos golden files gravados do Rust")
    root = new_root("contract")
    stack = Stack(root, ENGINE)
    stack.start_go()
    try:
        result = subprocess.run(
            ["go", "run", "./cmd/contract", "-base", f"http://127.0.0.1:{stack.front}"],
            cwd=os.path.join(REPO, "backend/go"),
            capture_output=True, text=True, timeout=120,
        )
        output = (result.stdout or "") + (result.stderr or "")
        ok = result.returncode == 0 and "16 requisições, 0 divergências" in output
        check("cmd/contract passa 16/16 contra o Go na frente", ok, output[-600:])
    finally:
        stack.stop()


def run_scenario(name, fn):
    try:
        fn()
    except Exception as error:  # noqa: BLE001
        check(f"cenário '{name}' sem exceção", False, repr(error))


def run_all():
    print(f"== subindo Rust interno e Go na frente (lista de providers: '{ENGINE or 'desligada'}')")
    only = os.environ.get("E2E_ONLY", "").strip()
    scenarios = [("principal", scenario_main, False), ("contrato", scenario_contract, False)]
    if ENGINE:
        scenarios += [
            ("A9", scenario_a9, True),
            ("a) partes", scenario_parts, True),
            ("b) pausa", scenario_pause, True),
            ("c) limite", scenario_speed_limit, True),
            ("d) rate limit", scenario_rate_limit, True),
            ("e) hash", scenario_bad_hash, True),
            ("f) captcha", scenario_captcha, True),
            ("g) Tor", scenario_tor, True),
            ("h) reinício Go", scenario_restart_go, True),
            ("i) retomada entre backends", scenario_cross_backend, True),
        ]
    for name, fn, needs_engine in scenarios:
        if only and only not in name:
            continue
        if needs_engine and not ENGINE:
            continue
        run_scenario(name, fn)


def cleanup():
    for proc in PROCS:
        kill_tree(proc)
    if node is not None:
        node.kill()
    try:
        origin.shutdown()
    except Exception:
        pass
    for root in ROOTS:
        shutil.rmtree(root, ignore_errors=True)


try:
    run_all()
finally:
    cleanup()

print(f"\n{sum(RESULTS)}/{len(RESULTS)} verificações passaram")
sys.exit(0 if all(RESULTS) else 1)
