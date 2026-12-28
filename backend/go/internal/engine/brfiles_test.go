package engine

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// brfilesFake imita o BRFiles: página do arquivo com o link "?pt=", uma página de espera, e o arquivo
// (que exige o cookie da sessão). mode "limite" troca a página de espera por um aviso de limite por IP.
type brfilesFake struct {
	*httptest.Server
	mode     string
	contents map[string][]byte
	mu       sync.Mutex
	issued   int
	spent    map[string]bool // "?pt=" já usados: valem uma vez só, como no site
}

func newBrfilesFake(t *testing.T, mode string) *brfilesFake {
	t.Helper()
	fake := &brfilesFake{mode: mode, spent: map[string]bool{}, contents: map[string][]byte{"AbC123": teraboxContent(20*1024, 4), "AbC124": teraboxContent(10*1024, 5)}}
	fake.Server = httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(fake.Close)
	return fake
}

func (f *brfilesFake) serve(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimPrefix(r.URL.Path, "/f/")
	switch {
	case r.URL.Path == "/d/FoLd1234":
		fmt.Fprint(w, `<html><title>Pasta de Arquivos - BRFiles</title><h2>Arquivos contidos na pasta Minha Pasta</h2>
			<a class="responsiveInfoTable" href="https://brfiles.com/f/AbC123">primeiro</a>
			<a class="responsiveInfoTable" href="https://brfiles.com/f/AbC124">segundo</a></html>`)
	case strings.HasPrefix(r.URL.Path, "/f/") && r.URL.Query().Get("pt") == "":
		http.SetCookie(w, &http.Cookie{Name: "brs", Value: "sessao-br", Path: "/"})
		fmt.Fprintf(w, `<html><title>arquivo-%s.bin - BRFiles</title><p class="tamanho-arquivo">%d KB</p>
			<a href="https://brfiles.com/f/%s?pt=tok-%s">baixar</a><script>var seconds = 0;</script></html>`, code, len(f.contents[code])/1024, code, code)
	case strings.HasPrefix(r.URL.Path, "/f/") && r.URL.Query().Get("go") == "":
		if f.mode == "limite" {
			fmt.Fprint(w, `<html><body>Aguarde 2 minutos e 30 segundos para baixar outro arquivo (limite por IP).</body></html>`)
			return
		}
		fmt.Fprintf(w, `<html><a class="btn-free" href="/f/%s?pt=tok-%s&go=%d">continuar</a><script>var seconds = 0;</script></html>`, code, code, f.issue())
	case strings.HasPrefix(r.URL.Path, "/f/"):
		// O "?pt=" gasta-se no primeiro uso e responde com o redirecionamento para o arquivo.
		token := r.URL.Query().Get("go")
		f.mu.Lock()
		used := f.spent[token]
		f.spent[token] = true
		f.mu.Unlock()
		if used || f.contents[code] == nil {
			fmt.Fprint(w, `<html>Erro no download comum</html>`)
			return
		}
		http.Redirect(w, r, "/dl/"+code+"?dl_token=abc", http.StatusFound)
	default:
		// O servidor de arquivos exige o token e, como o real, recusa Range com 405.
		data := f.contents[strings.TrimPrefix(r.URL.Path, "/dl/")]
		if r.URL.Query().Get("dl_token") != "abc" || data == nil {
			http.Error(w, "sem token", http.StatusForbidden)
			return
		}
		if r.Header.Get("Range") != "" {
			http.Error(w, "Error: Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+path.Base(r.URL.Path)+`.bin"`)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(data)
	}
}

// issue gera um "?go=" novo a cada página de espera: cada um vale uma vez só.
func (f *brfilesFake) issue() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.issued++
	return f.issued
}

func addBrfiles(t *testing.T, fake *brfilesFake, url string, selected []string) (*Service, Item, error) {
	t.Helper()
	service := New(openEngineDB(t), 1)
	service.setAPIBase("brfiles", fake.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: url, DestDir: t.TempDir(), SelectedChildren: selected})
	return service, item, err
}

// Arquivo: a página, a espera, o segundo botão ("continuar") e o arquivo com a sessão.
func TestBrfilesArquivoBaixaPassandoPelaEspera(t *testing.T) {
	fake := newBrfilesFake(t, "")
	service, item, err := addBrfiles(t, fake, "https://brfiles.com/f/AbC123", nil)
	if err != nil {
		t.Fatal(err)
	}
	if item.Provider != "BRFiles" || item.Filename != "arquivo-AbC123.bin" || item.Size != 20*1024 {
		t.Fatalf("item: provider=%s nome=%s tamanho=%d", item.Provider, item.Filename, item.Size)
	}
	waitStatus(t, service, item.ID, "complete")
	if data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath); err != nil || !bytes.Equal(data, fake.contents["AbC123"]) {
		t.Fatalf("arquivo difere (erro %v)", err)
	}
}

func TestBrfilesPastaBaixaOsArquivosEAceitaSelecao(t *testing.T) {
	fake := newBrfilesFake(t, "")
	service, item, err := addBrfiles(t, fake, "https://brfiles.com/d/FoLd1234", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !item.IsFolder || item.Filename != "Minha Pasta" || len(item.Children) != 2 || item.Size != 30*1024 {
		t.Fatalf("pasta: %v %s filhos=%d tamanho=%d", item.IsFolder, item.Filename, len(item.Children), item.Size)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	for code, name := range map[string]string{"AbC123": "arquivo-AbC123.bin", "AbC124": "arquivo-AbC124.bin"} {
		if data, err := os.ReadFile(filepath.Join(got.DestPath, name)); err != nil || !bytes.Equal(data, fake.contents[code]) {
			t.Errorf("%s: erro %v", name, err)
		}
	}
	// seleção: só o segundo
	service2, item2, err := addBrfiles(t, fake, "https://brfiles.com/d/FoLd1234", []string{"https://brfiles.com/f/AbC124"})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service2, item2.ID, "complete")
	if _, err := os.Stat(filepath.Join(mustItem(t, service2, item2.ID).DestPath, "arquivo-AbC123.bin")); !os.IsNotExist(err) {
		t.Fatalf("o primeiro não foi marcado: %v", err)
	}
}

func TestBrfilesSelecaoQueNaoCasaFalha(t *testing.T) {
	_, _, err := addBrfiles(t, newBrfilesFake(t, ""), "https://brfiles.com/d/FoLd1234", []string{"https://brfiles.com/f/zzz"})
	if err == nil || !strings.Contains(err.Error(), "Pasta do BRFiles vazia ou sem arquivos acessíveis") {
		t.Fatalf("erro = %v", err)
	}
}

// Espera por IP: o aviso do site ("2 minutos e 30 segundos") vira RATE_LIMIT de 150 s e o item
// fica aguardando, sem gastar tentativas.
func TestBrfilesLimiteDoSiteReagendaComOTempoCerto(t *testing.T) {
	service, item, err := addBrfiles(t, newBrfilesFake(t, "limite"), "https://brfiles.com/f/AbC123", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "rate_limited")
	got := mustItem(t, service, item.ID)
	if got.RetryAt == nil || *got.RetryAt < nowUnix()+120 || *got.RetryAt > nowUnix()+160 {
		t.Fatalf("o horário da nova tentativa deveria ser ~150 s: %v", got.RetryAt)
	}
}
