package config

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/models"
)

// useProxyTarget troca o endereço consultado pelo TestProxy pela URL dada e
// devolve o valor antigo ao fim do teste.
func useProxyTarget(t *testing.T, target string) {
	t.Helper()
	old := testProxyURL
	testProxyURL = target
	t.Cleanup(func() { testProxyURL = old })
}

// TestTestProxyLeIPEDevolveIsTor usa um servidor local no lugar do
// check.torproject.org e confere a resposta com IP e IsTor verdadeiros.
func TestTestProxyLeIPEDevolveIsTor(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"IP":"1.2.3.4","IsTor":true}`))
	}))
	defer server.Close()
	useProxyTarget(t, server.URL)

	database := openConfigDB(t)
	rec := callHandler(t, TestProxy, database, http.MethodGet, "/config/test-proxy", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status veio %d %s, esperava 200", rec.Code, rec.Body.String())
	}
	var body struct {
		IP    string `json:"ip"`
		IsTor bool   `json:"isTor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("corpo inválido (%s): %v", rec.Body.String(), err)
	}
	if body.IP != "1.2.3.4" || !body.IsTor {
		t.Fatalf("veio %+v, esperava ip 1.2.3.4 e isTor true", body)
	}
}

// TestTestProxyUsaOriginComoFallback e IsTor false confere o fallback do
// campo origin e o padrão de IsTor quando o campo falta.
func TestTestProxyUsaOriginComoFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"origin":"5.6.7.8"}`))
	}))
	defer server.Close()
	useProxyTarget(t, server.URL)

	database := openConfigDB(t)
	rec := callHandler(t, TestProxy, database, http.MethodGet, "/config/test-proxy", "")
	var body struct {
		IP    string `json:"ip"`
		IsTor bool   `json:"isTor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("corpo inválido (%s): %v", rec.Body.String(), err)
	}
	if body.IP != "5.6.7.8" || body.IsTor {
		t.Fatalf("veio %+v, esperava ip 5.6.7.8 e isTor false", body)
	}
}

// TestTestProxyPassaPeloProxyConfigurado pede uma URL inexistente com proxy
// HTTP apontando para um servidor local: se a requisição chegar nele, o
// cliente realmente usou o proxy das configurações.
func TestTestProxyPassaPeloProxyConfigurado(t *testing.T) {
	used := false
	seenHost := ""
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		used = true
		seenHost = r.URL.Host
		_, _ = w.Write([]byte(`{"IP":"9.9.9.9","IsTor":false}`))
	}))
	defer proxy.Close()
	useProxyTarget(t, "http://example.invalid/api/ip")

	database := openConfigDB(t)
	settings := `{"proxyMode":"http","proxyHost":"127.0.0.1","proxyPort":` +
		strings.TrimPrefix(proxy.URL, "http://127.0.0.1:") + `}`
	if err := db.SaveRawSettings(database, "public_settings", []byte(settings)); err != nil {
		t.Fatal(err)
	}
	rec := callHandler(t, TestProxy, database, http.MethodGet, "/config/test-proxy", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ip":"9.9.9.9"`) {
		t.Fatalf("veio %d %s, esperava 200 com ip 9.9.9.9", rec.Code, rec.Body.String())
	}
	if !used {
		t.Fatal("a requisição não passou pelo proxy configurado")
	}
	if seenHost != "example.invalid" {
		t.Fatalf("proxy recebeu host %q, esperava example.invalid", seenHost)
	}
}

// TestTestProxyErros do Rust confere as mensagens quando o servidor devolve
// algo que não é JSON e quando a conexão falha.
func TestTestProxyErrosDoRust(t *testing.T) {
	badJSON := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("não é json"))
	}))
	useProxyTarget(t, badJSON.URL)
	database := openConfigDB(t)
	rec := callHandler(t, TestProxy, database, http.MethodGet, "/config/test-proxy", "")
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "Parse failed:") {
		t.Fatalf("veio %d %s, esperava 500 com Parse failed", rec.Code, rec.Body.String())
	}
	badJSON.Close()

	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := closed.URL
	closed.Close()
	useProxyTarget(t, url)
	rec = callHandler(t, TestProxy, database, http.MethodGet, "/config/test-proxy", "")
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "Request failed:") {
		t.Fatalf("veio %d %s, esperava 500 com Request failed", rec.Code, rec.Body.String())
	}
}

// modelsSettingsForProxy monta um PublicSettings só com os campos de proxy,
// para a tabela de TestProxyURLPorModo.
func modelsSettingsForProxy(mode, host string, port uint16, username, password *string) models.PublicSettings {
	settings := models.DefaultPublicSettings()
	settings.ProxyMode = mode
	settings.ProxyHost = host
	settings.ProxyPort = port
	settings.ProxyUsername = username
	settings.ProxyPassword = password
	return settings
}

// TestProxyURLPorModo confere a tradução das configurações de proxy para a URL
// usada pelo cliente: modo desconhecido fica direto e tor usa 127.0.0.1:9050
// com socks5h quando host e porta estão vazios.
func TestProxyURLPorModo(t *testing.T) {
	user := "ana"
	pass := "segredo"
	cases := []struct {
		name     string
		mode     string
		host     string
		port     uint16
		username *string
		password *string
		want     string
	}{
		{name: "nenhum", mode: "none", want: ""},
		{name: "tor padrão", mode: "tor", want: "socks5h://127.0.0.1:9050"},
		{name: "tor com porta", mode: "tor", host: "10.0.0.5", port: 9150, want: "socks5h://10.0.0.5:9150"},
		{name: "socks5 com senha", mode: "socks5", host: "proxy.local", port: 1080, username: &user, password: &pass, want: "socks5://ana:segredo@proxy.local:1080"},
		{name: "http", mode: "http", host: "proxy.local", port: 8080, want: "http://proxy.local:8080"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := modelsSettingsForProxy(tc.mode, tc.host, tc.port, tc.username, tc.password)
			got, err := proxyURLFromSettings(settings)
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if tc.want == "" {
				if got != nil {
					t.Fatalf("veio %s, esperava sem proxy", got.String())
				}
				return
			}
			if got == nil || got.String() != tc.want {
				t.Fatalf("veio %v, esperava %s", got, tc.want)
			}
		})
	}
}
