package proxyintercept

import (
	"bytes"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"strings"

	"gdownloader-go/internal/models"
)

// ProxyAddr é o endereço fixo do proxy HTTP local de interceptação: escuta só
// em loopback, na porta 9667, que é a mesma configurada no sistema quando o
// modo proxy_only está ativo.
const ProxyAddr = "127.0.0.1:9667"

// proxyHandler devolve o handler HTTP do proxy local. Ele recusa o proxy quando
// o modo não é proxy_only e recusa CONNECT (HTTPS tunnelling), repassa domínios
// na blocklist e, para respostas com Content-Disposition ou MIME permitido e
// tamanho mínimo atingido, grava a captura e mostra uma página de confirmação
// em vez de entregar o arquivo.
func proxyHandler(database *sql.DB, dbPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		settings := loadSettings(database)
		if settings.InterceptMode != "proxy_only" {
			http.Error(w, interceptPage("Interceptação desativada"), http.StatusServiceUnavailable)
			return
		}
		if r.Method == http.MethodConnect {
			http.Error(w, interceptPage("HTTPS CONNECT não é interceptado nesta camada. Instale a CA e use HTTP/HTTPS via proxy local quando suportado pelo app."), http.StatusNotImplemented)
			return
		}
		rawURL := proxyTargetURL(r)
		if rawURL == "" {
			http.Error(w, interceptPage("URL absoluta inválida para proxy local"), http.StatusBadRequest)
			return
		}
		if isBlocked(rawURL, &settings) {
			proxyPass(w, r, rawURL)
			return
		}
		interceptResponse(w, r, rawURL, database, settings)
	}
}

// interceptPage monta a página HTML simples usada nas respostas do proxy; o
// argumento é o conteúdo do parágrafo e pode conter HTML (usado na confirmação
// com o nome do arquivo).
func interceptPage(inner string) string {
	return `<!doctype html><meta charset="utf-8"><title>gDownloader</title><body style="font-family:system-ui;padding:32px"><h1>gDownloader</h1><p>` + inner + `</p></body>`
}

// proxyTargetURL devolve a URL absoluta do pedido: usa r.URL quando o cliente
// falou com o proxy em formato absoluto e, senão, prefixa http://Host em
// r.RequestURI. Devolve vazio quando não há URL nem Host nos cabeçalhos.
func proxyTargetURL(r *http.Request) string {
	if r.URL.IsAbs() {
		return r.URL.String()
	}
	return absoluteURL(r.RequestURI, r.Header)
}

// absoluteURL resolve um caminho relativo de requisição em URL absoluta usando
// o cabeçalho Host; aceita URLs http/https que já cheguem completas e devolve
// vazio quando não consegue montar um destino.
func absoluteURL(uri string, headers http.Header) string {
	if strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://") {
		return uri
	}
	host := headers.Get("Host")
	if host == "" {
		host = headers.Get("host")
	}
	if host != "" {
		return "http://" + host + uri
	}
	return ""
}

// interceptResponse busca a resposta na origem e decide entre interceptar ou
// repassar. Quando intercepta, registra a captura como "queued" e responde a
// página de confirmação; quando não, copia status, cabeçalhos e corpo da
// origem tal como vieram.
func interceptResponse(w http.ResponseWriter, r *http.Request, rawURL string, database *sql.DB, settings models.PublicSettings) {
	reqHeaders := captureHeaders(r.Header)
	bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))
	resp, err := doProxyRequest(r.Method, rawURL, reqHeaders, bodyBytes)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	shouldIntercept, contentLength := shouldInterceptResponse(resp, &settings)
	if shouldIntercept {
		filename := filenameFromContentDisposition(resp.Header.Get("Content-Disposition"))
		if filename == "" {
			filename = filenameFromURL(rawURL)
		}
		recordIntercept(database, rawURL, filename, resp.Header.Get("Content-Type"), contentLength)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, interceptPage("Download enviado para o gDownloader:<br><strong>%s</strong>"), filename)
		return
	}
	copyResponse(w, resp)
}

// shouldInterceptResponse aplica a regra de interceptação sobre a resposta da
// origem: precisa ter Content-Disposition ou MIME na allowlist e tamanho >=
// InterceptMinSizeMb (ContentLength negativo, desconhecido, conta como 0). O
// segundo retorno é o tamanho normalizado a gravar no histórico.
func shouldInterceptResponse(resp *http.Response, settings *models.PublicSettings) (bool, uint64) {
	contentType := resp.Header.Get("Content-Type")
	contentLength := resp.ContentLength
	if contentLength < 0 {
		contentLength = 0
	}
	shouldIntercept := resp.Header.Get("Content-Disposition") != "" || mimeAllowed(contentType, settings)
	largeEnough := uint64(contentLength) >= settings.InterceptMinSizeMb*1048576
	return shouldIntercept && largeEnough, uint64(contentLength)
}

// doProxyRequest cria e envia a requisição à origem com o método recebido, os
// cabeçalhos capturados (sem Host/Connection/Content-Length) e o corpo lido do
// cliente. A mensagem de erro já vem pronta para o 502: "Falha no proxy" para
// requisição inválida e "Falha ao acessar origem" para erro de rede/TLS.
func doProxyRequest(method, rawURL string, headers map[string]string, body []byte) (*http.Response, error) {
	outReq, err := http.NewRequest(method, rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("Falha no proxy: %w", err)
	}
	for k, v := range toReqwestHeaders(headers) {
		for _, vv := range v {
			outReq.Header.Add(k, vv)
		}
	}
	resp, err := (&http.Client{}).Do(outReq)
	if err != nil {
		return nil, fmt.Errorf("Falha ao acessar origem: %w", err)
	}
	return resp, nil
}

// proxyPass repassa a requisição ao destino sem interceptar (domínios na
// blocklist): lê até 8 MiB do corpo, envia à origem e devolve ao cliente o
// status, os cabeçalhos e o corpo da resposta.
func proxyPass(w http.ResponseWriter, r *http.Request, rawURL string) {
	reqHeaders := captureHeaders(r.Header)
	bodyBytes, _ := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))
	resp, err := doProxyRequest(r.Method, rawURL, reqHeaders, bodyBytes)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	copyResponse(w, resp)
}

// copyResponse copia os cabeçalhos da origem, escreve o mesmo status e
// transmite o corpo em streaming (sem bufferizar) para o cliente do proxy.
func copyResponse(w http.ResponseWriter, resp *http.Response) {
	for k, v := range resp.Header {
		for _, vv := range v {
			w.Header().Add(k, vv)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
