package config

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/models"
)

// testProxyURL é o endereço consultado pelo GET /config/test-proxy. Fica em
// variável de pacote só para os testes apontarem para um servidor local sem
// depender da internet.
var testProxyURL = "https://check.torproject.org/api/ip"

// TestProxy atende GET /config/test-proxy: monta um cliente HTTP com o proxy
// (http, socks5 ou Tor) baixado das configurações públicas, consulta o
// check.torproject.org/api/ip e devolve {"ip":"...","isTor":bool} com o IP de
// saída. Sem proxy configurado, a consulta sai direto pela conexão local. Os
// textos de erro ("Failed to create client", "Request failed", "Parse failed")
// são os mesmos do Rust porque a interface os mostra.
func TestProxy(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	settings := loadProxySettings(database)
	client, err := newProxyClient(settings)
	if err != nil {
		writeConfigError(w, http.StatusInternalServerError, "Failed to create client: "+err.Error())
		return
	}
	resp, err := client.Get(testProxyURL)
	if err != nil {
		writeConfigError(w, http.StatusInternalServerError, "Request failed: "+err.Error())
		return
	}
	defer resp.Body.Close()

	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		writeConfigError(w, http.StatusInternalServerError, "Parse failed: "+err.Error())
		return
	}
	ip := "unknown"
	if value, ok := payload["IP"].(string); ok {
		ip = value
	} else if value, ok := payload["origin"].(string); ok {
		ip = value
	}
	isTor, _ := payload["IsTor"].(bool)
	writeConfigJSON(w, http.StatusOK, map[string]any{"ip": ip, "isTor": isTor})
}

// loadProxySettings lê as configurações públicas do banco e, se o banco não
// existir ou a leitura falhar, devolve os padrões do Rust (proxy desligado).
func loadProxySettings(database *sql.DB) models.PublicSettings {
	if database == nil {
		return models.DefaultPublicSettings()
	}
	settings, err := db.LoadPublicSettings(database)
	if err != nil {
		return models.DefaultPublicSettings()
	}
	return settings
}

// newProxyClient cria o cliente HTTP do teste de proxy com timeout de 15
// segundos (para a rota não ficar presa se o proxy não responder) e o proxy
// escolhido pelas configurações. Sem proxy, usa a conexão direta.
func newProxyClient(settings models.PublicSettings) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	proxyURL, err := ProxyURL(settings)
	if err != nil {
		return nil, err
	}
	if proxyURL != nil {
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	return &http.Client{Transport: transport, Timeout: 15 * time.Second}, nil
}

// ProxyURL traduz proxyMode/host/porta/usuário/senha numa URL de
// proxy do jeito que o Rust faz: "http"/"https" usa proxy HTTP, "socks5" usa
// SOCKS5, "tor" usa socks5h em 127.0.0.1:9050 por padrão (para o DNS também
// passar pelo Tor) e qualquer outro modo fica sem proxy (nil). Exportada para que as consultas de link usem o mesmo
// proxy que os downloads.
func ProxyURL(settings models.PublicSettings) (*url.URL, error) {
	switch settings.ProxyMode {
	case "http", "https":
		return buildProxyURL("http", settings.ProxyHost, settings.ProxyPort,
			settings.ProxyUsername, settings.ProxyPassword)
	case "socks5":
		return buildProxyURL("socks5", settings.ProxyHost, settings.ProxyPort,
			settings.ProxyUsername, settings.ProxyPassword)
	case "tor":
		host := settings.ProxyHost
		if strings.TrimSpace(host) == "" {
			host = "127.0.0.1"
		}
		port := settings.ProxyPort
		if port == 0 {
			port = 9050
		}
		return buildProxyURL("socks5h", host, port,
			settings.ProxyUsername, settings.ProxyPassword)
	default:
		return nil, nil
	}
}

// buildProxyURL monta a URL do proxy com host e porta e, quando usuário e
// senha estão os dois preenchidos, coloca as credenciais no próprio endereço.
func buildProxyURL(scheme, host string, port uint16, username, password *string) (*url.URL, error) {
	if host == "" && port == 0 {
		return nil, fmt.Errorf("proxy sem host e sem porta")
	}
	address := net.JoinHostPort(host, strconv.Itoa(int(port)))
	proxyURL := &url.URL{Scheme: scheme, Host: address}
	if username != nil && password != nil {
		proxyURL.User = url.UserPassword(*username, *password)
	}
	return proxyURL, nil
}

// writeConfigJSON escreve um JSON com o status indicado e Content-Type
// application/json, usado pelo teste de proxy.
func writeConfigJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// writeConfigError devolve {"error":"..."} no formato do ApiError do Rust.
func writeConfigError(w http.ResponseWriter, status int, message string) {
	writeConfigJSON(w, status, map[string]string{"error": message})
}
