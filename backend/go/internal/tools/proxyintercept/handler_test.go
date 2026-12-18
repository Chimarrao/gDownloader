package proxyintercept

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/db/migrations"
	"gdownloader-go/internal/models"
)

// openInterceptDB abre um SQLite temporário já migrado (fechado no cleanup)
// para os testes exercitarem handlers e histórico sem tocar no banco real.
func openInterceptDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "intercept.sqlite")
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := migrations.Run(database); err != nil {
		t.Fatal(err)
	}
	return database, dbPath
}

// saveInterceptSettings grava as configurações públicas usadas pelo pacote.
func saveInterceptSettings(t *testing.T, database *sql.DB, settings models.PublicSettings) {
	t.Helper()
	if err := db.SavePublicSettings(database, settings); err != nil {
		t.Fatal(err)
	}
}

func TestFilenameFromURLEContentDisposition(t *testing.T) {
	urlCases := []struct{ in, want string }{
		{"https://host/pasta/video.mp4?token=1", "video.mp4"},
		{"https://host/pasta/", "pasta"},
		{"https://host/?x=1", "host"},
		{"", "download"},
	}
	for _, tc := range urlCases {
		if got := filenameFromURL(tc.in); got != tc.want {
			t.Errorf("filenameFromURL(%q) = %q, esperava %q", tc.in, got, tc.want)
		}
	}
	cdCases := []struct{ in, want string }{
		{`attachment; filename="foto.jpg"`, "foto.jpg"},
		{`attachment; FILENAME=arquivo.zip`, "arquivo.zip"},
		{`inline`, ""},
		{`attachment; filename=""`, ""},
	}
	for _, tc := range cdCases {
		if got := filenameFromContentDisposition(tc.in); got != tc.want {
			t.Errorf("filenameFromContentDisposition(%q) = %q, esperava %q", tc.in, got, tc.want)
		}
	}
}

func TestFiltrosDeDominioEMime(t *testing.T) {
	settings := &models.PublicSettings{
		InterceptDomainBlocklist: []string{"ads.", " Exemplo.com ", ""},
		InterceptMimeAllowlist:   []string{"video/", "IMAGE/PNG"},
	}
	if !isBlocked("https://ADS.test/a.mp4", settings) {
		t.Fatal("domínio ads. devia estar bloqueado (case-insensitive)")
	}
	if !isBlocked("https://site.exemplo.com/x", settings) {
		t.Fatal("trecho exemplo.com devia bloquear a URL")
	}
	if isBlocked("https://outro.test/x", settings) {
		t.Fatal("URL fora da blocklist não devia estar bloqueada")
	}
	if !mimeAllowed("VIDEO/mp4", settings) || !mimeAllowed("image/png", settings) {
		t.Fatal("prefixos da allowlist deviam aceitar o MIME")
	}
	if mimeAllowed("text/plain", settings) {
		t.Fatal("MIME fora da allowlist não devia ser aceito")
	}
}

func TestCaptureHeadersEDescartaCabecalhosDeTransporte(t *testing.T) {
	headers := http.Header{}
	headers.Add("Host", "origem.test")
	headers.Add("Connection", "keep-alive")
	headers.Add("Content-Length", "10")
	headers.Add("X-Test", "primeiro")
	headers.Add("X-Test", "segundo")

	captured := captureHeaders(headers)
	if len(captured) != 4 || captured["x-test"] != "primeiro" {
		t.Fatalf("captureHeaders veio %#v, esperava 4 chaves minúsculas com o primeiro valor", captured)
	}
	out := toReqwestHeaders(captured)
	if out.Get("X-Test") != "primeiro" {
		t.Fatalf("X-Test veio %q, esperava primeiro", out.Get("X-Test"))
	}
	for _, dropped := range []string{"Host", "Connection", "Content-Length"} {
		if out.Get(dropped) != "" {
			t.Fatalf("cabeçalho %s não devia ser repassado", dropped)
		}
	}
}

func TestEnsureCAFilesCriaEReutilizaParLocal(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "estado.sqlite")
	certPath, err := ensureCAFiles(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	wantCert := filepath.Join(dir, "proxy-ca", "gdownloader-local-ca.pem")
	if certPath != wantCert {
		t.Fatalf("certificado veio em %q, esperava %q", certPath, wantCert)
	}
	certBytes, err := os.ReadFile(certPath)
	if err != nil || !strings.Contains(string(certBytes), "BEGIN CERTIFICATE") {
		t.Fatalf("PEM do certificado inválido: err=%v conteúdo=%q", err, certBytes)
	}
	keyPath := filepath.Join(dir, "proxy-ca", "gdownloader-local-ca-key.pem")
	keyBytes, err := os.ReadFile(keyPath)
	if err != nil || !strings.Contains(string(keyBytes), "BEGIN RSA PRIVATE KEY") {
		t.Fatalf("PEM da chave inválido: err=%v", err)
	}
	again, err := ensureCAFiles(dbPath)
	if err != nil || again != certPath {
		t.Fatalf("segunda chamada veio %q, err=%v", again, err)
	}
	certAfter, _ := os.ReadFile(certPath)
	if string(certAfter) != string(certBytes) {
		t.Fatal("CA não devia ser regerada quando certificado e chave já existem")
	}
}

func TestStatusHandlerDevolveEstadoECriaCA(t *testing.T) {
	database, dbPath := openInterceptDB(t)
	saveInterceptSettings(t, database, models.PublicSettings{InterceptMode: "proxy_only"})

	rec := httptest.NewRecorder()
	StatusHandler(rec, httptest.NewRequest(http.MethodGet, "/intercept/status", nil), database, dbPath)
	if rec.Code != http.StatusOK {
		t.Fatalf("status veio %d (%s), esperava 200", rec.Code, rec.Body.String())
	}
	var status InterceptStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("corpo inválido (%s): %v", rec.Body.String(), err)
	}
	if !status.Enabled || status.ProxyAddr != ProxyAddr || len(status.History) != 0 {
		t.Fatalf("estado inesperado: %+v", status)
	}
	if _, err := os.Stat(status.CACertPath); err != nil {
		t.Fatalf("CA informada não existe em %q: %v", status.CACertPath, err)
	}
	if strings.Contains(rec.Body.String(), `"history":null`) {
		t.Fatalf("history devia ser [], veio %s", rec.Body.String())
	}
}

func TestAddInterceptHandlerValidaRegistraELista(t *testing.T) {
	database, dbPath := openInterceptDB(t)
	saveInterceptSettings(t, database, models.PublicSettings{
		InterceptMode:            "proxy_only",
		InterceptDomainBlocklist: []string{"bloqueado.test"},
	})

	rec := httptest.NewRecorder()
	AddInterceptHandler(rec, httptest.NewRequest(http.MethodPost, "/intercept", strings.NewReader("{")), database, dbPath)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "JSON inválido") {
		t.Fatalf("JSON inválido veio %d %s", rec.Code, rec.Body.String())
	}

	blocked := `{"url":"https://bloqueado.test/a.mp4"}`
	rec = httptest.NewRecorder()
	AddInterceptHandler(rec, httptest.NewRequest(http.MethodPost, "/intercept", strings.NewReader(blocked)), database, dbPath)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "Domínio bloqueado nas exceções do interceptor") {
		t.Fatalf("domínio bloqueado veio %d %s", rec.Code, rec.Body.String())
	}

	valid := `{"url":"https://site.test/pasta/video.mp4?token=1","contentType":"video/mp4","contentLength":2048}`
	rec = httptest.NewRecorder()
	AddInterceptHandler(rec, httptest.NewRequest(http.MethodPost, "/intercept", strings.NewReader(valid)), database, dbPath)
	if rec.Code != http.StatusOK {
		t.Fatalf("captura válida veio %d %s", rec.Code, rec.Body.String())
	}
	var item map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil {
		t.Fatalf("item inválido (%s): %v", rec.Body.String(), err)
	}
	if item["filename"] != "video.mp4" || item["status"] != "queued" || item["mimeType"] != "video/mp4" {
		t.Fatalf("item inesperado: %#v", item)
	}
	if item["size"] != float64(2048) || item["createdAt"] == float64(0) {
		t.Fatalf("tamanho/data inesperados: %#v", item)
	}

	rec = httptest.NewRecorder()
	HistoryHandler(rec, httptest.NewRequest(http.MethodGet, "/intercept/history", nil), database)
	var history []map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &history); err != nil {
		t.Fatalf("histórico inválido (%s): %v", rec.Body.String(), err)
	}
	if len(history) != 1 || history[0]["id"] != item["id"] || history[0]["filename"] != "video.mp4" {
		t.Fatalf("histórico veio %#v, esperava só a captura criada", history)
	}
}

func TestShouldInterceptResponseUsaMimeDisposicaoTamanho(t *testing.T) {
	settings := &models.PublicSettings{InterceptMimeAllowlist: []string{"video/"}, InterceptMinSizeMb: 1}
	cases := []struct {
		name        string
		contentType string
		disposition string
		length      int64
		want        bool
		wantSize    uint64
	}{
		{name: "mime permitido no limite", contentType: "video/mp4", length: 1048576, want: true, wantSize: 1048576},
		{name: "abaixo do tamanho mínimo", contentType: "video/mp4", length: 100, want: false, wantSize: 100},
		{name: "disposition sobrepõe mime", contentType: "text/plain", disposition: "attachment", length: 1048576, want: true, wantSize: 1048576},
		{name: "tamanho desconhecido vira zero", contentType: "video/mp4", length: -1, want: false, wantSize: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{Header: http.Header{}, ContentLength: tc.length}
			resp.Header.Set("Content-Type", tc.contentType)
			if tc.disposition != "" {
				resp.Header.Set("Content-Disposition", tc.disposition)
			}
			got, size := shouldInterceptResponse(resp, settings)
			if got != tc.want || size != tc.wantSize {
				t.Fatalf("veio (%v,%d), esperava (%v,%d)", got, size, tc.want, tc.wantSize)
			}
		})
	}
	zeroMin := &models.PublicSettings{InterceptMimeAllowlist: []string{"video/"}}
	resp := &http.Response{Header: http.Header{"Content-Type": {"video/mp4"}}, ContentLength: -1}
	if got, size := shouldInterceptResponse(resp, zeroMin); !got || size != 0 {
		t.Fatalf("min=0 com tamanho desconhecido veio (%v,%d), esperava (true,0)", got, size)
	}
}

// newInterceptOrigin sobe uma origem local com um MP4 (interceptável) e um
// texto simples (não interceptável) para o proxy buscar via HTTP de verdade.
func newInterceptOrigin(t *testing.T) *httptest.Server {
	t.Helper()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/video.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Disposition", `attachment; filename="filme.mp4"`)
			_, _ = w.Write([]byte("video"))
		case "/texto.txt":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("texto"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(origin.Close)
	return origin
}

func TestProxyHandlerRecusaModoDesligadoConnectEURLRelativa(t *testing.T) {
	database, dbPath := openInterceptDB(t)
	origin := newInterceptOrigin(t)
	handler := Handler(database, dbPath)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, origin.URL+"/video.mp4", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "Interceptação desativada") {
		t.Fatalf("modo desligado veio %d %s", rec.Code, rec.Body.String())
	}

	saveInterceptSettings(t, database, models.PublicSettings{InterceptMode: "proxy_only"})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodConnect, origin.URL, nil))
	if rec.Code != http.StatusNotImplemented || !strings.Contains(rec.Body.String(), "HTTPS CONNECT não é interceptado") {
		t.Fatalf("CONNECT veio %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/relativo", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "URL absoluta inválida para proxy local") {
		t.Fatalf("URL relativa veio %d %s", rec.Code, rec.Body.String())
	}
}

func TestProxyHandlerInterceptaRegistraERepassa(t *testing.T) {
	origin := newInterceptOrigin(t)
	u, err := url.Parse(origin.URL)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("intercepta MIME permitido", func(t *testing.T) {
		database, dbPath := openInterceptDB(t)
		saveInterceptSettings(t, database, models.PublicSettings{
			InterceptMode:          "proxy_only",
			InterceptMimeAllowlist: []string{"video/"},
		})
		rec := httptest.NewRecorder()
		Handler(database, dbPath).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, origin.URL+"/video.mp4?token=1", nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
			t.Fatalf("interceptação veio %d %q", rec.Code, rec.Header().Get("Content-Type"))
		}
		if !strings.Contains(rec.Body.String(), "Download enviado para o gDownloader") || !strings.Contains(rec.Body.String(), "filme.mp4") {
			t.Fatalf("página de confirmação inesperada: %s", rec.Body.String())
		}
		history := loadHistory(database)
		if len(history) != 1 || history[0]["status"] != "queued" || history[0]["filename"] != "filme.mp4" {
			t.Fatalf("histórico veio %#v", history)
		}
	})

	t.Run("repassa MIME fora da allowlist", func(t *testing.T) {
		database, dbPath := openInterceptDB(t)
		saveInterceptSettings(t, database, models.PublicSettings{
			InterceptMode:          "proxy_only",
			InterceptMimeAllowlist: []string{"video/"},
		})
		rec := httptest.NewRecorder()
		Handler(database, dbPath).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, origin.URL+"/texto.txt", nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/plain" || rec.Body.String() != "texto" {
			t.Fatalf("repasse veio %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
		if history := loadHistory(database); len(history) != 0 {
			t.Fatalf("texto não devia entrar no histórico: %#v", history)
		}
	})

	t.Run("domínio bloqueado repassa mesmo com MIME permitido", func(t *testing.T) {
		database, dbPath := openInterceptDB(t)
		saveInterceptSettings(t, database, models.PublicSettings{
			InterceptMode:            "proxy_only",
			InterceptMimeAllowlist:   []string{"video/"},
			InterceptDomainBlocklist: []string{u.Host},
		})
		rec := httptest.NewRecorder()
		Handler(database, dbPath).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, origin.URL+"/video.mp4", nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "video/mp4" || rec.Body.String() != "video" {
			t.Fatalf("bloqueado devia repassar, veio %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
		if history := loadHistory(database); len(history) != 0 {
			t.Fatalf("domínio bloqueado não devia entrar no histórico: %#v", history)
		}
	})

	t.Run("respeita tamanho mínimo", func(t *testing.T) {
		database, dbPath := openInterceptDB(t)
		saveInterceptSettings(t, database, models.PublicSettings{
			InterceptMode:          "proxy_only",
			InterceptMimeAllowlist: []string{"video/"},
			InterceptMinSizeMb:     1,
		})
		rec := httptest.NewRecorder()
		Handler(database, dbPath).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, origin.URL+"/video.mp4", nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "video/mp4" || rec.Body.String() != "video" {
			t.Fatalf("abaixo do mínimo devia repassar, veio %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
		if history := loadHistory(database); len(history) != 0 {
			t.Fatalf("abaixo do mínimo não devia entrar no histórico: %#v", history)
		}
	})
}
