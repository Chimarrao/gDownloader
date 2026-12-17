// Package front é a porta de entrada pública do backend.
//
// Durante a migração de Rust para Go, a interface fala SÓ com este processo.
// O que o Go já sabe fazer ele atende sozinho; o resto ele repassa ao Rust,
// que roda escondido numa porta interna (o "legado"). Assim cada rota pode
// mudar de dono sem a interface notar, e o dia em que o Rust sair basta apagar
// o repasse.
//
// Este arquivo cuida do repasse em si: encaminhar a requisição ao Rust,
// acompanhar a porta dele (que muda se o Rust reiniciar) e limpar os
// cabeçalhos que o Go já coloca por conta própria.
package front

import (
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"sync/atomic"
)

// Legacy encaminha requisições ao processo Rust.
// A porta fica num atomic porque o Electron pode avisar uma porta nova
// (Rust reiniciado) enquanto requisições ainda estão passando.
type Legacy struct {
	port  atomic.Int32
	proxy *httputil.ReverseProxy
}

// NewLegacy cria o repasse apontando para a porta do Rust.
// Porta 0 significa "Rust ainda não subiu": as rotas legadas respondem 503.
func NewLegacy(port int) *Legacy {
	legacy := &Legacy{}
	legacy.port.Store(int32(port))
	legacy.proxy = &httputil.ReverseProxy{
		Rewrite: func(request *httputil.ProxyRequest) {
			request.Out.URL.Scheme = "http"
			request.Out.URL.Host = legacy.address()
			request.Out.Host = request.Out.URL.Host
		},
		// -1 entrega cada pedaço na hora; sem isso respostas longas ficam
		// presas no buffer até terminar.
		FlushInterval:  -1,
		ModifyResponse: dropCORSHeaders,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			writeJSONError(w, http.StatusBadGateway, "backend interno indisponível")
		},
	}
	return legacy
}

// Port devolve a porta atual do Rust (0 se ainda não há).
func (l *Legacy) Port() int { return int(l.port.Load()) }

// SetPort troca a porta do Rust. O Electron chama isto quando reinicia o Rust.
func (l *Legacy) SetPort(port int) { l.port.Store(int32(port)) }

// Ready diz se já existe um Rust para onde repassar.
func (l *Legacy) Ready() bool { return l.Port() > 0 }

// BaseURL é o endereço HTTP do Rust, ou "" se ele ainda não subiu.
func (l *Legacy) BaseURL() string {
	if !l.Ready() {
		return ""
	}
	return "http://" + l.address()
}

// WebSocketURL é o endereço do /ws do Rust, ou "" se ele ainda não subiu.
func (l *Legacy) WebSocketURL() string {
	if !l.Ready() {
		return ""
	}
	return "ws://" + l.address() + "/ws"
}

func (l *Legacy) address() string {
	return "127.0.0.1:" + strconv.Itoa(l.Port())
}

// ServeHTTP repassa a requisição ao Rust e devolve a resposta dele.
func (l *Legacy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !l.Ready() {
		writeJSONError(w, http.StatusServiceUnavailable, "backend interno ainda não está pronto")
		return
	}
	l.proxy.ServeHTTP(w, r)
}

// dropCORSHeaders tira da resposta do Rust os cabeçalhos CORS. O Go já os
// coloca na frente de tudo; com os dois, o navegador recebe
// "Access-Control-Allow-Origin" duplicado e recusa a resposta.
func dropCORSHeaders(response *http.Response) error {
	for name := range response.Header {
		if strings.HasPrefix(http.CanonicalHeaderKey(name), "Access-Control-") {
			response.Header.Del(name)
		}
	}
	return nil
}

// LegacyPortHandler atende POST /internal/legacy-port, por onde o Electron
// avisa a porta nova do Rust depois de um reinício. Só aceita quem apresenta
// o token do processo (o mesmo dos helpers); sem token configurado, recusa
// tudo, porque a rota muda para onde as requisições vão.
func (l *Legacy) LegacyPortHandler(token string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if token == "" || r.Header.Get("X-Helper-Token") != token {
			writeJSONError(w, http.StatusForbidden, "token inválido")
			return
		}
		var body struct {
			Port int `json:"port"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Port < 0 || body.Port > 65535 {
			writeJSONError(w, http.StatusBadRequest, "porta inválida")
			return
		}
		l.SetPort(body.Port)
		w.WriteHeader(http.StatusNoContent)
	}
}

// writeJSONError devolve o formato de erro do Rust ({"error": "..."}) com o
// status HTTP indicado, para a interface mostrar a mensagem certa.
func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
