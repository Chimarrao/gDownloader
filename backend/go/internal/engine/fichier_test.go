package engine

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fichierFake imita o 1Fichier: página do arquivo, formulário (POST dl_no_ssl) que devolve a página com
// o botão de download, o arquivo com token e a página de pasta. mode muda a resposta do formulário.
type fichierFake struct {
	*httptest.Server
	mode     string
	contents map[string][]byte
	posts    atomic.Int32
	gets     atomic.Int32
}

func newFichierFake(t *testing.T, mode string) *fichierFake {
	t.Helper()
	fake := &fichierFake{mode: mode, contents: map[string][]byte{"aaa111": teraboxContent(30*1024, 10), "bbb222": teraboxContent(12*1024, 11)}}
	fake.Server = httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(fake.Close)
	return fake
}

func (f *fichierFake) serve(w http.ResponseWriter, r *http.Request) {
	code := r.URL.RawQuery
	switch {
	case r.URL.Path == "/dir/FOLD1":
		fmt.Fprint(w, `<html><div class="bh3 alc">Shared folder <span>Minha Pasta</span></div>
			<table><tr><td class="file-obj"><a href="https://1fichier.com/?aaa111">um.bin</a></td><td>30 KB</td></tr>
			<tr><td class="file-obj"><a href="https://1fichier.com/?bbb222">dois.bin</a></td><td>12 KB</td></tr></table></html>`)
	case strings.HasPrefix(r.URL.Path, "/dl/"):
		if !strings.Contains(r.Header.Get("Referer"), "?") {
			http.Error(w, "sem referer", http.StatusForbidden)
			return
		}
		http.ServeContent(w, r, "x.bin", time.Time{}, bytes.NewReader(f.contents[strings.TrimPrefix(r.URL.Path, "/dl/")]))
	case r.Method == http.MethodPost:
		f.posts.Add(1)
		f.afterForm(w, code)
	case f.contents[code] != nil:
		wait := "var ct = 0;"
		switch f.mode {
		case "espera":
			wait = "var ct = 600;"
		case "restrito":
			fmt.Fprint(w, "<html>professional infrastructure detected</html>")
			return
		case "slot":
			// a primeira leitura (o Add) vê a página normal; as seguintes (o download) veem o aviso
			if f.gets.Add(1) > 1 {
				fmt.Fprint(w, "<html>All free guest slots are currently in use</html>")
				return
			}
		}
		fmt.Fprintf(w, `<html><title>%s.bin - 1fichier.com</title><span style="font-weight:bold">%s.bin</span><span style="font-size:0.9em;font-style:italic">%d KB</span><script>%s</script></html>`, code, code, len(f.contents[code])/1024, wait)
	default:
		http.NotFound(w, r)
	}
}

func (f *fichierFake) afterForm(w http.ResponseWriter, code string) {
	switch f.mode {
	case "semlink":
		fmt.Fprint(w, "<html>aguarde o cooldown</html>")
	case "vencido":
		fmt.Fprintf(w, `<a class="btn-orange" href="%s/pagina-vencida">baixar</a>`, f.URL)
	default:
		fmt.Fprintf(w, `<a class="btn-orange" href="%s/dl/%s">Click here to download</a>`, f.URL, code)
	}
}

func addFichier(t *testing.T, fake *fichierFake, url string, selected []string) (*Service, Item, error) {
	t.Helper()
	service := New(openEngineDB(t), 1)
	service.setAPIBase("1fichier", fake.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: url, DestDir: t.TempDir(), SelectedChildren: selected})
	return service, item, err
}

func TestFichierArquivoBaixaPeloFormulario(t *testing.T) {
	fake := newFichierFake(t, "")
	service, item, err := addFichier(t, fake, "https://1fichier.com/?aaa111", nil)
	if err != nil {
		t.Fatal(err)
	}
	if item.Provider != "1Fichier" || item.Filename != "aaa111.bin" || item.Size != 30*1024 || !strings.HasPrefix(item.IdentityKey, "fichier::") {
		t.Fatalf("item: provider=%s nome=%s tamanho=%d identidade=%s", item.Provider, item.Filename, item.Size, item.IdentityKey)
	}
	waitStatus(t, service, item.ID, "complete")
	if data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath); err != nil || !bytes.Equal(data, fake.contents["aaa111"]) {
		t.Fatalf("arquivo difere (erro %v)", err)
	}
}

// A retomada reaproveita o link já resolvido (24 h) em vez de gastar outro slot gratuito.
func TestFichierRetomadaReusaOLinkGuardado(t *testing.T) {
	fake := newFichierFake(t, "")
	service, item, err := addFichier(t, fake, "https://1fichier.com/?aaa111", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	if got := fake.posts.Load(); got != 1 {
		t.Fatalf("a primeira passada devia usar o formulário uma vez (usou %d)", got)
	}
	if err := service.Restart(item.ID); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	if got := fake.posts.Load(); got != 1 {
		t.Fatalf("o link guardado devia ser reaproveitado, mas o formulário foi enviado %d vezes", got)
	}
}

func TestFichierPastaBaixaESelecao(t *testing.T) {
	fake := newFichierFake(t, "")
	service, item, err := addFichier(t, fake, "https://1fichier.com/dir/FOLD1", []string{"https://1fichier.com/?bbb222"})
	if err != nil {
		t.Fatal(err)
	}
	if !item.IsFolder || item.Filename != "Minha Pasta" || len(item.Children) != 1 {
		t.Fatalf("pasta: %v %s filhos=%d", item.IsFolder, item.Filename, len(item.Children))
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if _, err := os.Stat(filepath.Join(got.DestPath, "um.bin")); !os.IsNotExist(err) {
		t.Fatalf("um.bin não foi marcado: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(got.DestPath, "dois.bin")); err != nil || !bytes.Equal(data, fake.contents["bbb222"]) {
		t.Fatalf("dois.bin: erro %v", err)
	}
}

func TestFichierSelecaoQueNaoCasaFalha(t *testing.T) {
	_, _, err := addFichier(t, newFichierFake(t, ""), "https://1fichier.com/dir/FOLD1", []string{"https://1fichier.com/?zzz"})
	if err == nil || !strings.Contains(err.Error(), "Pasta do 1Fichier vazia ou sem arquivos selecionados") {
		t.Fatalf("erro = %v", err)
	}
}

// Sem slot gratuito o item espera o cooldown (RATE_LIMIT de 300 s).
func TestFichierSemSlotGratuitoReagenda(t *testing.T) {
	service, item, err := addFichier(t, newFichierFake(t, "slot"), "https://1fichier.com/?aaa111", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "rate_limited")
	got := mustItem(t, service, item.ID)
	if got.RetryAt == nil || *got.RetryAt < nowUnix()+250 {
		t.Fatalf("cooldown=%v", got.RetryAt)
	}
}

func TestFichierIPBloqueadoApareceNoAdd(t *testing.T) {
	_, _, err := addFichier(t, newFichierFake(t, "restrito"), "https://1fichier.com/?aaa111", nil)
	if err == nil || !strings.Contains(err.Error(), "bloqueou este IP") {
		t.Fatalf("erro = %v", err)
	}
}

func TestFichierEsperaLongaViraRateLimit(t *testing.T) {
	_, _, err := addFichier(t, newFichierFake(t, "espera"), "https://1fichier.com/?aaa111", nil)
	if err == nil || !strings.HasPrefix(err.Error(), "RATE_LIMIT:600:") {
		t.Fatalf("erro = %v", err)
	}
}

// Sem o botão de link na página do formulário: reagenda pelo cooldown, mantendo o parcial.
func TestFichierSemLinkReagendaPeloCooldown(t *testing.T) {
	service, item, err := addFichier(t, newFichierFake(t, "semlink"), "https://1fichier.com/?aaa111", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "rate_limited")
	if got := mustItem(t, service, item.ID); got.RetryAt == nil || *got.RetryAt < nowUnix()+250 {
		t.Fatalf("o cooldown deveria ser de ~300 s: %v", got.RetryAt)
	}
}
