package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

// slowServer serve um arquivo que nunca termina sozinho: o download fica "baixando" e os testes de
// Add não dependem de velocidade.
func idleServer(t *testing.T) *httptest.Server {
	t.Helper()
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		if r.Method == http.MethodHead {
			return
		}
		_, _ = w.Write([]byte("x"))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(release); server.Close() })
	return server
}

func TestAddRecusaLinkQueNenhumProviderReconhece(t *testing.T) {
	service := New(openEngineDB(t), 1)
	_, err := service.Add(context.Background(), AddRequest{URL: "isto não é um link", DestDir: t.TempDir()})
	if err == nil || !strings.HasPrefix(err.Error(), "URL não reconhecida") {
		t.Fatalf("erro = %v", err)
	}
}

func TestAddCriaAPastaDeDestinoEExpandeOTil(t *testing.T) {
	server := idleServer(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: server.URL + "/a.bin", DestDir: "~/novos/downloads"})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "novos", "downloads", "a.bin"); item.DestPath != want {
		t.Fatalf("caminho %q, esperava %q", item.DestPath, want)
	}
	if info, err := os.Stat(filepath.Dir(item.DestPath)); err != nil || !info.IsDir() {
		t.Fatalf("a pasta de destino não foi criada: %v", err)
	}
}

func TestNomeEscolhidoPelaPessoaMantemAExtensaoOriginal(t *testing.T) {
	cases := []struct{ original, custom, want string }{
		{"filme.mkv", "Meu Filme", "Meu Filme.mkv"},
		{"filme.mkv", "Meu: Filme?.avi", "Meu Filme.avi"},
		{"filme.mkv", "   ", "filme.mkv"},
		{"semextensao", "outro", "outro"},
	}
	for _, tc := range cases {
		if got := applyCustomFilename(tc.original, tc.custom); got != tc.want {
			t.Errorf("(%q, %q) deu %q, esperava %q", tc.original, tc.custom, got, tc.want)
		}
	}
}

// Adicionar o mesmo link duas vezes devolve o mesmo download (não cria uma cópia).
func TestAddDoMesmoLinkDevolveODownloadExistente(t *testing.T) {
	server := idleServer(t)
	service := New(openEngineDB(t), 1)
	dir := t.TempDir()
	first, err := service.Add(context.Background(), AddRequest{URL: server.URL + "/a.bin", DestDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Add(context.Background(), AddRequest{URL: server.URL + "/a.bin", DestDir: dir})
	if err != nil || second.ID != first.ID || len(service.List()) != 1 {
		t.Fatalf("segundo Add: id=%s (esperava %s) erro=%v itens=%d", second.ID, first.ID, err, len(service.List()))
	}
}

// Fontes diferentes que resolvem para o mesmo nome não se sobrescrevem: a segunda ganha _2.
func TestFontesDiferentesNoMesmoCaminhoGanhamSufixo(t *testing.T) {
	server := idleServer(t)
	service := New(openEngineDB(t), 2)
	dir := t.TempDir()
	name := "mesmo.bin"
	one, err := service.Add(context.Background(), AddRequest{URL: server.URL + "/um/arquivo.bin", DestDir: dir, Filename: &name})
	if err != nil {
		t.Fatal(err)
	}
	two, err := service.Add(context.Background(), AddRequest{URL: server.URL + "/dois/arquivo.bin", DestDir: dir, Filename: &name})
	if err != nil {
		t.Fatal(err)
	}
	if one.Filename != "mesmo.bin" || two.Filename != "mesmo_2.bin" || one.DestPath == two.DestPath {
		t.Fatalf("nomes: %q e %q", one.Filename, two.Filename)
	}
}

func TestSufixoAntesDaExtensao(t *testing.T) {
	if got := suffixFilename("filme.final.mkv", "_2"); got != "filme.final_2.mkv" {
		t.Fatalf("veio %q", got)
	}
	if got := suffixFilename("pasta", "_3"); got != "pasta_3" {
		t.Fatalf("veio %q", got)
	}
}

// Um download concluído antes: "ask" recusa com 409 e o duplicado; "skip" devolve o existente;
// "rename" salva com sufixo; "always_download" baixa de novo.
func TestArquivoJaBaixadoSegueODuplicateAction(t *testing.T) {
	server := idleServer(t)
	database := openEngineDB(t)
	service := New(database, 1)
	dir := t.TempDir()
	url := server.URL + "/a.bin"
	identity := identityKey("Direct HTTP", url)
	if err := Save(context.Background(), database, Item{
		ID: "velho", URL: url, Provider: "Direct HTTP", IdentityKey: identity, Filename: "a.bin",
		DestPath: filepath.Join(t.TempDir(), "a.bin"), Status: "complete", CompletedAt: ptr(uint64(10)),
	}); err != nil {
		t.Fatal(err)
	}
	_, err := service.Add(context.Background(), AddRequest{URL: url, DestDir: dir})
	var duplicate *DuplicateError
	if !asDuplicate(err, &duplicate) || duplicate.Existing.ID != "velho" {
		t.Fatalf("ask deveria recusar com o duplicado, veio %v", err)
	}
	rename := "rename"
	renamed, err := service.Add(context.Background(), AddRequest{URL: url, DestDir: dir, DuplicateAction: &rename})
	if err != nil || renamed.Filename != "a.bin" {
		t.Fatalf("rename: %+v %v", renamed, err)
	}
	always := "always_download"
	if _, err := service.Add(context.Background(), AddRequest{URL: url, DestDir: t.TempDir(), DuplicateAction: &always}); err != nil {
		t.Fatalf("always_download: %v", err)
	}
}

// Pelo HTTP, o duplicado vira 409 com o corpo que a interface lê (error + duplicate).
func TestAddDuplicadoPeloHTTPDevolve409ComODuplicado(t *testing.T) {
	server := idleServer(t)
	database := openEngineDB(t)
	service := New(database, 1)
	url := server.URL + "/b.bin"
	if err := Save(context.Background(), database, Item{
		ID: "velho", URL: url, Provider: "Direct HTTP", IdentityKey: identityKey("Direct HTTP", url), Filename: "b.bin",
		DestPath: "/tmp/b.bin", Status: "complete", CompletedAt: ptr(uint64(10)),
	}); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Register(router, service)
	body := `{"url":"` + url + `","dest_dir":"` + t.TempDir() + `"}`
	request := httptest.NewRequest(http.MethodPost, "/downloads", strings.NewReader(body))
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status %d: %s", recorder.Code, recorder.Body)
	}
	var reply struct {
		Error     string            `json:"error"`
		Duplicate DuplicateDownload `json:"duplicate"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &reply); err != nil || reply.Error != "Arquivo já baixado anteriormente" || reply.Duplicate.ID != "velho" {
		t.Fatalf("corpo: %s", recorder.Body)
	}
}

// O pedido traz prioridade, limite individual, hash esperado e Tor ao atingir o limite.
func TestAddGuardaOsCamposDoPedido(t *testing.T) {
	server := idleServer(t)
	service := New(openEngineDB(t), 1)
	priority, limit, auto := int32(5), uint64(300), true
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.URL + "/c.bin", DestDir: t.TempDir(), Priority: &priority, SpeedLimitKib: &limit, AutoTorOnLimit: &auto,
		ExpectedHash: &ExpectedHash{Algorithm: "sha256", Value: "abc"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.Priority != 5 || item.SpeedLimitKib != 300 || !item.AutoTorOnLimit || item.ExpectedHash == nil || item.ExpectedHash.Value != "abc" {
		t.Fatalf("item: %+v", item)
	}
}

func ptr[T any](value T) *T { return &value }

func asDuplicate(err error, target **DuplicateError) bool {
	duplicate, ok := err.(*DuplicateError)
	if ok {
		*target = duplicate
	}
	return ok
}
