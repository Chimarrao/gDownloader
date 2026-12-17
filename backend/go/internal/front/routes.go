package front

import (
	"bytes"
	"io"
	"net/http"
	"regexp"
	"strings"

	"gdownloader-go/internal/engine"
)

// goFileInfoHosts são os sites cujo /file-info o Go responde de verdade
// (pasta, nome e tamanho). Os outros caem num HEAD genérico que devolve
// "arquivo, 0 B" com HTTP 200, e ninguém notaria o erro; por isso eles vão
// ao Rust. Quando um host ganhar suporte completo no Go, entra nesta lista.
var goFileInfoHosts = regexp.MustCompile(
	`(?i)(?:^|//|\.)(youtube\.com|youtu\.be|music\.youtube\.com|gofile\.io|pixeldrain\.com|drive\.google\.com|mediafire\.com)`,
)

// sessionErrorMarkers aparecem quando o Go não consegue falar com o YouTube
// por falta de sessão. O Rust tem uma nova tentativa mais robusta com o yt-dlp.
var sessionErrorMarkers = []string{"Sign in", "sessão válida", "session"}

// Front junta o Go local com o repasse ao Rust e decide quem atende o quê.
type Front struct {
	legacy *Legacy
	motor  *engine.Service
}

// New cria a porta de entrada em cima do repasse ao Rust.
func New(legacy *Legacy) *Front {
	return &Front{legacy: legacy}
}

// Legacy devolve o repasse, para as rotas que vão direto ao Rust.
func (f *Front) Legacy() http.Handler { return f.legacy }

// BothBackends serve para as rotas de escrita de /config. O Rust guarda
// parte da configuração em memória (limite de downloads, porta do Tor) e o
// Go guarda outra parte (motor de torrent), então as duas precisam receber.
// O Go roda primeiro; a resposta que volta é a do Rust, que ainda é o dono
// da fila. Sem Rust no ar, vale a resposta do Go.
func (f *Front) BothBackends(goHandler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "corpo ilegível")
			return
		}
		local := newRecorder()
		goHandler(local, requestWithBody(r, body))
		if !f.legacy.Ready() {
			local.replay(w)
			return
		}
		f.legacy.ServeHTTP(w, requestWithBody(r, body))
	}
}

// FileInfo decide quem responde /file-info. Hosts conhecidos vão ao Go; se o
// Go falhar por sessão do YouTube ou não conhecer a rota, o Rust tenta.
func (f *Front) FileInfo(goHandler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !goFileInfoHosts.MatchString(r.URL.Query().Get("url")) {
			f.legacy.ServeHTTP(w, r)
			return
		}
		local := newRecorder()
		goHandler(local, r)
		if f.legacy.Ready() && shouldFallBackToLegacy(local) {
			f.legacy.ServeHTTP(w, r)
			return
		}
		local.replay(w)
	}
}

// shouldFallBackToLegacy diz se a resposta do Go para /file-info deve ser
// trocada pela do Rust: rota desconhecida (404) ou erro de sessão do YouTube
// (corpo com "Sign in"/"session") vão ao Rust, que tenta de novo com yt-dlp.
// Qualquer outro erro do Go, como site fora do ar, volta à interface para o
// usuário ver o problema real.
func shouldFallBackToLegacy(local *recorder) bool {
	status := local.statusCode()
	if status == http.StatusNotFound {
		return true
	}
	if status < http.StatusBadRequest {
		return false
	}
	body := local.body.String()
	for _, marker := range sessionErrorMarkers {
		if strings.Contains(body, marker) {
			return true
		}
	}
	return false
}

// requestWithBody devolve uma cópia da requisição com o corpo já lido,
// para o mesmo corpo poder ser entregue a dois destinos.
func requestWithBody(r *http.Request, body []byte) *http.Request {
	clone := r.Clone(r.Context())
	clone.Body = io.NopCloser(bytes.NewReader(body))
	clone.ContentLength = int64(len(body))
	return clone
}
