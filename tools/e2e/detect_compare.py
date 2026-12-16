"""Compara o /detect do Rust com o do Go em URLs de cada host.

Use depois de portar um host: a detecção do Go tem que concordar com a do Rust
(o Rust valida o FORMATO do link; o Go ainda confere só o host em vários casos).
Uso: python3 tools/e2e/detect_compare.py   (mesmos binários do front_e2e.py)
"""
import json, os, re, signal, subprocess, tempfile, time, urllib.request, urllib.error, urllib.parse
REPO=os.path.abspath(os.path.join(os.path.dirname(__file__),"..",".."))
RUST=os.environ.get("E2E_RUST_BIN",os.path.join(REPO,"backend/rust/target/debug/gdownloader-backend")); GO=os.environ.get("E2E_GO_BIN",os.path.join(REPO,"out/gdownloader-go"))
root=tempfile.mkdtemp(); os.makedirs(root+"/database"); db=root+"/database/g.db"; procs=[]
def start(b,extra):
    p=subprocess.Popen([b,db],env={**os.environ,"GDOWNLOADER_DB_PATH":db,**extra},stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True,preexec_fn=os.setsid); procs.append(p)
    for _ in range(200):
        m=re.search(r'"port":(\d+)',p.stdout.readline() or "")
        if m: return int(m.group(1))
def detect(port,u):
    try:
        with urllib.request.urlopen(f"http://127.0.0.1:{port}/detect?url="+urllib.parse.quote(u,safe=""),timeout=10) as r:
            d=json.load(r); return d.get("name")
    except urllib.error.HTTPError as e: return f"HTTP {e.code}"
urls="""https://mega.nz/file/AbCdEfGh#KeyKeyKeyKeyKeyKeyKeyKeyKeyKeyKeyKey
https://www.mediafire.com/file/abc123/x.zip/file
https://1fichier.com/?abcdefghij1234567890
https://www.terabox.com/s/1AbCdEfGhIjKlMnOpQrStUv
https://transfer.it/t/JsbpUa9X0RIC
https://send.now/abcdefghijkl
https://archive.org/details/some-item-name
https://www.youtube.com/watch?v=dQw4w9WgXcQ
https://1drv.ms/u/s!AbCdEfGh
https://contoso-my.sharepoint.com/:v:/g/personal/x/AbCdEf
https://drive.google.com/file/d/1AbCdEfGhIjKlMnOp/view
https://gofile.io/d/AbCdEf
https://pixeldrain.com/u/AbCdEfGh
https://rapidgator.net/file/0123456789abcdef0123456789abcdef/x.rar.html
https://brupload.net/abcdefghijkl
https://brfiles.com/d/kAZST1Am/
https://moondl.com/d/AbCdEfGh
https://katfile.com/ze10oetzv9ev
https://katfile.ws/q67xbqjuow5x
https://katfile.space/g6k5ygw57j9g
https://katfile.com/login
https://u.pcloud.link/publink/show?code=kZLp1sVZlFLQy9jilHkzkJvU2G4j58M99SPk
https://exemplo.com/arquivo.zip""".split("\n")
try:
    rp=start(RUST,{"GDL_LEGACY_MODE":"1"}); gp=start(GO,{"GDL_LEGACY_PORT":str(rp)})
    diff=0
    for u in urls:
        a,b=detect(rp,u),detect(gp,u)
        flag="  " if a==b else "!!"; diff+= a!=b
        print(f"{flag} rust={a!s:18} go={b!s:18} {u}")
    print(f"\n{diff} diferença(s) em {len(urls)} URLs")
finally:
    for p in procs:
        try: os.killpg(os.getpgid(p.pid),signal.SIGKILL)
        except Exception: pass
