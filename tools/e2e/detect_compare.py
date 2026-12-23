"""Confere o /detect do Go contra a base congelada da comparação com o Rust.

Até a Fase 2e este script subia Rust e Go e comparava os dois. A rota /detect do
Rust era uma rota morta (a interface fala só com o Go) e foi apagada; por isso
os valores já provados iguais aos do Rust (0 diferenças em 97 URLs) ficaram
congelados em tools/e2e/detect_golden.json. Agora o script sobe SÓ o Go e exige
que ele continue devolvendo o mesmo provedor para cada URL.

Única exceção histórica: pCloud. O Rust devolvia "Unknown" (faltava descritor) e
o Go devolve "pCloud"; o golden guarda o valor do Go, que é o correto. Direct HTTP
também já é o valor do Go (o Rust recusava link solto com HTTP 400).

Uso: python3 tools/e2e/detect_compare.py   (mesmo binário do front_e2e.py)
"""
import json, os, re, signal, subprocess, sys, tempfile, urllib.request, urllib.error, urllib.parse

REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
GO = os.environ.get("E2E_GO_BIN", os.path.join(REPO, "out/gdownloader-go"))
GOLDEN = os.path.join(REPO, "tools/e2e/detect_golden.json")

urls = """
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
https://gofile.io/
https://gofile.io.evil.com/d/AbCdEf
https://exemplo.com/gofile.io/d/AbCdEf
https://pixeldrain.com/u/AbCdEfGh
https://pixeldrain.com/l/AbCdEfGh
https://pixeldrain.com/u/AbCdEfGh
https://www.pixeldrain.com/u/AbCdEfGh
https://pixeldrain.com/l/B5LnKF1N#item=0
https://pixeldrain.com/
https://pixeldrain.com.evil.com/u/abc
https://www.pixeldrain.com.evil.com/u/abc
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
https://mega.nz/folder/AbCdEfGh#chaveDaPasta
https://mega.nz/#F!AbCdEfGh!chaveDaPasta
https://mega.nz/#!AbCdEfGh!chaveDoArquivo
https://www.mega.co.nz/folder/AbCdEfGh#chave/file/XyZ12345
""".strip().split("\n")


def start_go(db):
    """Sobe o Go com banco temporário e devolve (processo, porta)."""
    p = subprocess.Popen([GO, db], env={**os.environ, "GDOWNLOADER_DB_PATH": db},
                         stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
                         preexec_fn=os.setsid)
    for _ in range(200):
        m = re.search(r'"port":(\d+)', p.stdout.readline() or "")
        if m:
            return p, int(m.group(1))
    raise RuntimeError("Go não ficou pronto")


def detect(port, url):
    """Chama GET /detect e devolve o nome do provider ou 'HTTP <código>'."""
    try:
        with urllib.request.urlopen(
            f"http://127.0.0.1:{port}/detect?url=" + urllib.parse.quote(url, safe=""),
            timeout=10,
        ) as response:
            return json.load(response).get("name")
    except urllib.error.HTTPError as error:
        return f"HTTP {error.code}"


def main():
    golden = json.load(open(GOLDEN, encoding="utf-8"))["results"]
    root = tempfile.mkdtemp()
    os.makedirs(os.path.join(root, "database"))
    proc, port = start_go(os.path.join(root, "database", "g.db"))
    diff = 0
    try:
        for url in urls:
            got = detect(port, url)
            want = golden.get(url, "AUSENTE NO GOLDEN")
            flag = "  " if got == want else "!!"
            if got != want:
                diff += 1
            print(f"{flag} golden={want!s:18} go={got!s:18} {url}")
    finally:
        try:
            os.killpg(os.getpgid(proc.pid), signal.SIGKILL)
        except Exception:
            pass
    print(f"\n{diff} diferença(s) em {len(urls)} URLs")
    sys.exit(0 if diff == 0 else 1)


if __name__ == "__main__":
    main()
