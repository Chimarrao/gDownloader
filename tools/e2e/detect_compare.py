"""Compara o /detect do Rust com o do Go em URLs de cada host.

Use depois de portar um host: a detecção do Go tem que concordar com a do Rust
(o Rust valida o FORMATO do link; o Go ainda confere só o host em vários casos).
Uso: python3 tools/e2e/detect_compare.py   (mesmos binários do front_e2e.py)

Única exceção permitida: pCloud. O Rust reconhece o link mas devolve "Unknown"
(falta descritor); o Go devolve "pCloud", que é o correto.
"""
import json, os, re, signal, subprocess, tempfile, urllib.request, urllib.error, urllib.parse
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
urls="""
https://mega.nz/file/AbCdEfGh#KeyKeyKeyKeyKeyKeyKeyKeyKeyKeyKeyKey
https://mega.co.nz/file/AbCdEfGh
https://mega.nz/file/AbCdEfGh
https://mega.nz.evil.com/file/AbCdEfGh
https://exemplo.com/mega.nz/file/abc
https://www.mediafire.com/file/abc123/x.zip/file
https://mediafire.com/file/abc123/x.zip/file
https://mediafire.com/file/abc123/x.zip
https://mediafire.com.evil.com/file/abc123
https://exemplo.com/mediafire.com/file/a
https://app.drime.cloud/drive/s/abc123XYZ?foo=bar
https://dri.me/g93uoWoSvnOqtUIkRs9mOfvlxKe6ZJ
https://www.dri.me/g93uoWoSvnOqtUIkRs9mOfvlxKe6ZJ
https://app.drime.cloud/drive/x/abc
https://drime.cloud/drive/s/abc
https://1fichier.com/?abcdefghij1234567890
https://img.1fichier.com/favicon.ico
https://1fichier.com/tarifs.html
https://1fichier.com.evil.com/?abc
https://exemplo.com/1fichier.com
https://www.terabox.com/sharing/link?surl=abcdef
https://www.terabox.app/portuguese/sharing/videoPlay?surl=abc
https://www.1024tera.com/sharing/link?surl=abc
https://www.terabox.com/s/1AbCdEfGhIjKlMnOpQrStUv
https://terabox.com.evil.com/sharing/link
https://transfer.it/t/JsbpUa9X0RIC
https://www.transfer.it/t/JsbpUa9X0RIC
https://transfer.it/t/JsbpUa9X0RIC/extra
https://transfer.it/features
https://transfer.it/t/abc
https://send.now/abcdefghijkl
https://send.now/d/abcdef
https://send.now/s/abc/MinhaPasta
https://send.now/abc
https://send.now.evil.com/abcdefghijkl
https://archive.org/download/some-item-name
https://archive.org/download/some-item-name/arquivo.zip
https://archive.org/details/some-item-name
https://archive.org.evil.com/download/abc
https://www.youtube.com/watch?v=dQw4w9WgXcQ
https://youtu.be/dQw4w9WgXcQ
https://music.youtube.com/watch?v=dQw4w9WgXcQ
https://youtube.com.evil.com/watch?v=abc
https://exemplo.com/youtube.com
https://1drv.ms/u/s!AbCdEfGh
https://contoso-my.sharepoint.com/:v:/g/personal/x/AbCdEf
https://contoso-my.sharepoint.com/:f:/g/personal/x/AbCdEf
https://1drv.ms.evil.com/u/s!AbCdEfGh
https://exemplo.com/sharepoint.com
https://u.pcloud.link/publink/show?code=kZLp1sVZlFLQy9jilHkzkJvU2G4j58M99SPk
https://my.pcloud.com/publink/show?code=abc
https://u.pcloud.link/outra?code=abc
https://u.pcloud.link/publink/show?foo=bar
https://pcloud.link.evil.com/publink/show?code=abc
https://drive.google.com/file/d/1AbCdEfGhIjKlMnOp/view
https://drive.google.com/drive/folders/abc123
https://drive.google.com.evil.com/file/d/abc
https://exemplo.com/drive.google.com
https://gofile.io/d/AbCdEf
https://www.gofile.io/d/AbCdEf
https://gofile.io.evil.com/d/AbCdEf
https://exemplo.com/gofile.io/d/AbCdEf
https://pixeldrain.com/u/AbCdEfGh
https://pixeldrain.com/l/AbCdEfGh
https://pixeldrain.com/u/AbCdEfGh
https://pixeldrain.com.evil.com/u/abc
https://exemplo.com/pixeldrain.com/u/abc
https://rapidgator.net/file/0123456789abcdef0123456789abcdef/x.rar.html
https://www.rapidgator.net/file/abc/x.rar.html
https://rapidgator.net/folder/abc
https://rapidgator.net.evil.com/file/abc
https://www.brupload.net/1ppok7ga1hfm
https://www.brupload.net/d/1ppok7ga1hfm
https://www.brupload.net/users/Victxor/91479
https://www.brupload.net/login.html
https://brupload.net.evil.com/1ppok7ga1hfm
https://brfiles.com/f/MoQFnG5r/x.mkv
https://brfiles.com/d/kAZST1Am/
https://brfiles.com/login
https://brfiles.com.evil.com/f/abc/x
https://moondl.com/AbCdEfGh/arquivo
https://www.moondl.com/AbCdEfGh
https://moondl.com/abc
https://moondl.com.evil.com/AbCdEfGh
https://akirabox.to/qPez4W5ga3OY/file
https://akirabox.to/login
https://akirabox.to.evil.com/abc/file
https://katfile.com/ze10oetzv9ev
https://katfile.ws/q67xbqjuow5x
https://katfile.space/g6k5ygw57j9g
https://katfile.com/login
https://katfile.ws/login.html
https://katfile.com.evil.com/ze10oetzv9ev
https://exemplo.com/arquivo.zip
http://exemplo.com/a.bin
ftp://exemplo.com/a.zip
não é url
""".strip().split("\n")
try:
    rp=start(RUST,{"GDL_LEGACY_MODE":"1"}); gp=start(GO,{"GDL_LEGACY_PORT":str(rp)})
    diff=0
    for u in urls:
        a,b=detect(rp,u),detect(gp,u)
        # Exceções documentadas:
        # - pCloud: Rust reconhece mas devolve "Unknown" (falta descritor); Go devolve "pCloud".
        # - Direct HTTP: desde a Etapa 2.2 esse host é do motor Go e saiu do Rust;
        #   o Rust recusa links soltos http/https com HTTP 400 (esperado).
        if a=="Unknown" and b=="pCloud":
            print(f"~~ rust={a!s:18} go={b!s:18} {u}  (exceção: descritor de pCloud ausente no Rust)")
            continue
        if b=="Direct HTTP" and a=="HTTP 400":
            print(f"~~ rust={a!s:18} go={b!s:18} {u}  (exceção: Direct HTTP é só do motor Go)")
            continue
        flag="  " if a==b else "!!"; diff+= a!=b
        print(f"{flag} rust={a!s:18} go={b!s:18} {u}")
    print(f"\n{diff} diferença(s) em {len(urls)} URLs")
finally:
    for p in procs:
        try: os.killpg(os.getpgid(p.pid),signal.SIGKILL)
        except Exception: pass
