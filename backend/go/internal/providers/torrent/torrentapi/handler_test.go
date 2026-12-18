package torrentapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/providers/torrent/torrentengine"
)

// torrentHandler é a assinatura comum das funções que atendem as rotas de
// torrents, para os testes escolherem o handler numa tabela.
type torrentHandler func(http.ResponseWriter, *http.Request, *torrentengine.Engine)

// callTorrent executa um handler com o id nas variáveis de rota, como o mux
// faz em /torrents/{id}, e devolve o gravador da resposta.
func callTorrent(t *testing.T, handler torrentHandler, engine *torrentengine.Engine, method, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	request := httptest.NewRequest(method, "/torrents/nao-existe", strings.NewReader(body))
	request = mux.SetURLVars(request, map[string]string{"id": "nao-existe"})
	handler(rec, request, engine)
	return rec
}

func TestListSemTorrentsDevolveListaVazia(t *testing.T) {
	engine := &torrentengine.Engine{}
	rec := callTorrent(t, List, engine, http.MethodGet, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status veio %d, esperava 200", rec.Code)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Fatalf("corpo veio %q, esperava []", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type veio %q, esperava application/json", got)
	}
}

func TestAddValidaJSONFonteEPasta(t *testing.T) {
	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantError  string
	}{
		{name: "json inválido", body: "{", wantStatus: http.StatusBadRequest, wantError: "JSON inválido"},
		{name: "fonte vazia", body: `{"source":"  ","destDir":"/tmp/x"}`, wantStatus: http.StatusBadRequest, wantError: "fonte do torrent vazia"},
		{name: "pasta vazia", body: `{"source":"magnet:?xt=urn:btih:abc"}`, wantStatus: http.StatusBadRequest, wantError: "pasta de destino vazia"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			engine := &torrentengine.Engine{}
			rec := callTorrent(t, Add, engine, http.MethodPost, tc.body)
			if rec.Code != tc.wantStatus || !strings.Contains(rec.Body.String(), tc.wantError) {
				t.Fatalf("veio %d %s, esperava %d com %q", rec.Code, rec.Body.String(), tc.wantStatus, tc.wantError)
			}
		})
	}
}

func TestAcoesComIdInexistenteDevolvem404(t *testing.T) {
	cases := []struct {
		name    string
		handler torrentHandler
		body    string
	}{
		{name: "Get", handler: Get},
		{name: "Pause", handler: Pause},
		{name: "Resume", handler: Resume},
		{name: "Recheck", handler: Recheck},
		{name: "Remove", handler: Remove},
		{name: "SelectFiles com corpo válido", handler: SelectFiles, body: `{"indices":[0]}`},
		{name: "Peers", handler: Peers},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			engine := &torrentengine.Engine{}
			rec := callTorrent(t, tc.handler, engine, http.MethodPost, tc.body)
			if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "torrent não encontrado") {
				t.Fatalf("veio %d %s, esperava 404 torrent não encontrado", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestSelectFilesRecusaJSONInvalido(t *testing.T) {
	engine := &torrentengine.Engine{}
	rec := callTorrent(t, SelectFiles, engine, http.MethodPost, "{")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "JSON inválido") {
		t.Fatalf("veio %d %s, esperava 400 JSON inválido", rec.Code, rec.Body.String())
	}
}
