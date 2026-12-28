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
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/engine"
	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers/sites"
)

// ============================================================================
// REPASSE AO RUST — acompanha a porta do Rust e encaminha o que o Go ainda não atende
// ============================================================================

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

// ============================================================================
// ROTEAMENTO — /config, /file-info e quem atende o quê
// ============================================================================

// goFileInfoHosts são os sites cujo /file-info o Go responde de verdade
// (pasta, nome e tamanho). Os outros caem num HEAD genérico que devolve
// "arquivo, 0 B" com HTTP 200, e ninguém notaria o erro; por isso eles vão
// ao Rust. Quando um host ganhar suporte completo no Go, entra nesta lista.
var goFileInfoHosts = regexp.MustCompile(
	`(?i)(?:^|//|\.)(youtube\.com|youtu\.be|music\.youtube\.com|gofile\.io|pixeldrain\.com|drive\.google\.com|mediafire\.com|onedrive\.live\.com|1drv\.ms|sharepoint\.com|pcloud\.link|pcloud\.com|mega\.nz|mega\.co\.nz|terabox\.com|terabox\.app|1024tera\.com|archive\.org|drime\.cloud|dri\.me|moondl\.com|brfiles\.com|transfer\.it|rapidgator\.net|1fichier\.com|send\.now|akirabox\.to|katfile\.(?:ws|com|space)|brupload\.net)`,
)

// directHTTPProvider é o nome que a detecção dá a um link http(s) de um site
// que nenhum provider conhece: um arquivo servido direto, como um .mkv ou .zip.
const directHTTPProvider = "Direct HTTP"

// goAnswersFileInfo diz se o /file-info desta URL é do Go. É do Go quando o
// host está na lista de sites completos (goFileInfoHosts) OU quando o link é
// um download direto. O segundo caso é obrigatório: o Rust não sabe mais
// atender link direto (esse código foi apagado dele quando o Direct HTTP
// migrou para o motor Go), então mandar o link ao Rust devolve "URL não
// reconhecida" e o Capturador marca o link como indisponível.
func goAnswersFileInfo(rawURL string) bool {
	return goFileInfoHosts.MatchString(rawURL) || sites.DetectProviderName(rawURL) == directHTTPProvider
}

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

// FileInfo decide quem responde /file-info. Hosts completos no Go e links
// diretos (goAnswersFileInfo) vão ao Go; o resto vai ao Rust. Se o Go não
// conhecer a rota, o Rust tenta.
func (f *Front) FileInfo(goHandler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !goAnswersFileInfo(r.URL.Query().Get("url")) {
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
// trocada pela do Rust: só a rota desconhecida (404). Qualquer erro do Go, como
// site fora do ar ou o YouTube pedindo sessão, volta à interface para o
// usuário ver o problema real.
func shouldFallBackToLegacy(local *recorder) bool {
	return local.statusCode() == http.StatusNotFound
}

// requestWithBody devolve uma cópia da requisição com o corpo já lido,
// para o mesmo corpo poder ser entregue a dois destinos.
func requestWithBody(r *http.Request, body []byte) *http.Request {
	clone := r.Clone(r.Context())
	clone.Body = io.NopCloser(bytes.NewReader(body))
	clone.ContentLength = int64(len(body))
	return clone
}

// ============================================================================
// /downloads POR DONO — motor Go ou Rust, conforme o host do link
// ============================================================================

// Engine é o que a porta de entrada precisa saber do motor de download em Go.
// engine.Service implementa estes métodos. Com o motor desligado (nenhum host
// habilitado) este arquivo nem entra em uso: o /downloads inteiro vai ao Rust.
type Engine interface {
	// OwnsURL diz se um link novo deve ser baixado pelo motor.
	OwnsURL(rawURL string) bool
	// Has diz se o download com este id está na fila do motor.
	Has(id string) bool
	// List devolve a fila do motor.
	List() []engine.Item
	// Handler atende as rotas /downloads do motor.
	Handler() http.Handler
}

// RegisterDownloads liga o roteamento de /downloads por dono. Cada download
// pertence ao motor Go ou ao Rust, e cada requisição vai para quem é o dono:
//
//   - criar (POST): o dono é decidido pelo host do link;
//   - listar (GET): junta a fila dos dois;
//   - agir sobre um id: vai para quem tem aquele id;
//   - pausar tudo, retomar tudo, limpar concluídos: vai para os dois.
func (f *Front) RegisterDownloads(router *mux.Router, motor Engine) {
	router.HandleFunc("/downloads", f.listDownloads(motor)).Methods(http.MethodGet)
	router.HandleFunc("/downloads", f.addDownload(motor)).Methods(http.MethodPost)

	// Duplicados: o handler do Rust consulta o SQLite (load_duplicate_groups), e
	// o motor grava as mesmas colunas; então o resultado já inclui itens do motor.
	router.Handle("/downloads/duplicates", f.legacy).Methods(http.MethodGet)

	// known-urls: o Rust só vê a fila em memória dele; o Go junta com a do motor.
	router.HandleFunc("/downloads/known-urls", f.knownURLs(motor)).Methods(http.MethodPost)

	router.HandleFunc("/downloads/finished", f.toBoth(motor)).Methods(http.MethodDelete)
	router.HandleFunc("/downloads/pause-all", f.toBothCounted(motor, "paused")).Methods(http.MethodPost)
	router.HandleFunc("/downloads/resume-all", f.toBothCounted(motor, "resumed")).Methods(http.MethodPost)

	router.HandleFunc("/downloads/{id}", f.byOwner(motor))
	router.PathPrefix("/downloads/{id}/").HandlerFunc(f.byOwner(motor))
}

// addDownload manda o link novo ao motor se o host dele é do motor, senão ao Rust.
func (f *Front) addDownload(motor Engine) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "corpo ilegível")
			return
		}
		var request struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(body, &request)
		replayed := requestWithBody(r, body)
		if motor != nil && request.URL != "" && motor.OwnsURL(request.URL) {
			motor.Handler().ServeHTTP(w, replayed)
			return
		}
		f.legacy.ServeHTTP(w, replayed)
	}
}

// AddDownloadPayload envia um corpo JSON de POST /downloads pelo mesmo
// roteamento por dono (motor Go ou Rust) e devolve status e corpo. O
// Click'n'Load usa isto para os links entrarem na fila certa, sem abrir uma
// segunda porta de adição. Com o motor desligado, tudo vai ao Rust.
func (f *Front) AddDownloadPayload(ctx context.Context, payload []byte) (int, []byte) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "/downloads", bytes.NewReader(payload))
	if err != nil {
		return http.StatusInternalServerError, []byte(`{"error":"requisição inválida"}`)
	}
	req.Header.Set("Content-Type", "application/json")
	var motor Engine
	if f.motor != nil {
		motor = f.motor
	}
	rec := newRecorder()
	f.addDownload(motor).ServeHTTP(rec, req)
	return rec.statusCode(), rec.body.Bytes()
}

// listDownloads junta a fila do Rust com a do motor numa lista só, que é o
// que a interface espera. Se o Rust falhar, devolve o erro dele em vez de uma
// lista parcial, porque a interface trocaria a fila inteira pela lista curta.
func (f *Front) listDownloads(motor Engine) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !f.legacy.Ready() {
			writeJSON(w, http.StatusOK, motor.List())
			return
		}
		fromRust := newRecorder()
		f.legacy.ServeHTTP(fromRust, r)
		if fromRust.statusCode() != http.StatusOK {
			fromRust.replay(w)
			return
		}
		var merged []json.RawMessage
		if err := json.Unmarshal(fromRust.body.Bytes(), &merged); err != nil {
			writeJSONError(w, http.StatusBadGateway, "lista do backend interno inválida")
			return
		}
		for _, item := range motor.List() {
			encoded, err := json.Marshal(item)
			if err != nil {
				continue
			}
			merged = append(merged, encoded)
		}
		if merged == nil {
			merged = []json.RawMessage{}
		}
		writeJSON(w, http.StatusOK, merged)
	}
}

// byOwner leva uma ação sobre um download para quem o tem.
func (f *Front) byOwner(motor Engine) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if motor.Has(mux.Vars(r)["id"]) {
			motor.Handler().ServeHTTP(w, r)
			return
		}
		f.legacy.ServeHTTP(w, r)
	}
}

// toBoth manda a mesma ação ao motor e ao Rust. A resposta é a do Rust, que
// ainda tem a maior parte da fila; sem Rust no ar, vale a do motor.
func (f *Front) toBoth(motor Engine) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		local := newRecorder()
		motor.Handler().ServeHTTP(local, r)
		if !f.legacy.Ready() {
			local.replay(w)
			return
		}
		f.legacy.ServeHTTP(w, r)
	}
}

// toBothCounted manda a ação aos dois backends e devolve o formato do Rust
// ({"paused":N} ou {"resumed":N}) com as contagens SOMADAS, para a interface
// ver também os downloads que o motor pausou/retomou.
func (f *Front) toBothCounted(motor Engine, field string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		local := newRecorder()
		motor.Handler().ServeHTTP(local, r)
		localCount := intField(local.body.Bytes(), field)
		if !f.legacy.Ready() {
			writeJSON(w, http.StatusOK, map[string]int{field: localCount})
			return
		}
		rustRec := newRecorder()
		f.legacy.ServeHTTP(rustRec, r)
		if rustRec.statusCode() != http.StatusOK {
			rustRec.replay(w)
			return
		}
		rustCount := intField(rustRec.body.Bytes(), field)
		writeJSON(w, http.StatusOK, map[string]int{field: localCount + rustCount})
	}
}

// intField lê um campo numérico do JSON; devolve 0 se o campo não existe.
func intField(raw []byte, field string) int {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(raw, &values); err != nil {
		return 0
	}
	var count int
	if err := json.Unmarshal(values[field], &count); err != nil {
		return 0
	}
	return count
}

// writeJSON escreve o valor em JSON com o status dado. A interface sempre
// recebe Content-Type application/json, inclusive nas respostas de erro.
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// ============================================================================
// /downloads/known-urls — junta a resposta do Rust com os itens do motor
// ============================================================================

// knownURLs responde POST /downloads/known-urls no mesmo formato do Rust
// ({"known": {url: {location, status, filename}}}), juntando a fila do Rust
// com a do motor. Um item da fila (queue) tem prioridade sobre o histórico.
func (f *Front) knownURLs(motor Engine) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "corpo ilegível")
			return
		}
		var request struct {
			URLs []string `json:"urls"`
		}
		_ = json.Unmarshal(body, &request)

		known, failed := f.knownFromLegacy(r, body)
		if failed != nil {
			failed.replay(w)
			return
		}
		overlayEngineQueue(known, engineQueueByURL(motor), request.URLs)
		writeJSON(w, http.StatusOK, map[string]any{"known": known})
	}
}

// knownFromLegacy pergunta ao Rust quais URLs ele conhece e devolve o mapa
// "url → entrada" dele. Sem Rust no ar devolve um mapa vazio (o motor ainda
// responde). Se o Rust responder erro, devolve a resposta gravada para o
// chamador repassá-la à interface sem misturar os itens do motor.
func (f *Front) knownFromLegacy(r *http.Request, body []byte) (map[string]knownEntry, *recorder) {
	known := map[string]knownEntry{}
	if !f.legacy.Ready() {
		return known, nil
	}
	fromRust := newRecorder()
	f.legacy.ServeHTTP(fromRust, requestWithBody(r, body))
	if fromRust.statusCode() != http.StatusOK {
		return nil, fromRust
	}
	var parsed struct {
		Known map[string]knownEntry `json:"known"`
	}
	if err := json.Unmarshal(fromRust.body.Bytes(), &parsed); err == nil {
		for url, entry := range parsed.Known {
			known[url] = entry
		}
	}
	return known, nil
}

// engineQueueByURL indexa a fila do motor pela URL normalizada (sem espaços
// e sem fragmento '#...'). Se dois downloads do motor têm a mesma URL
// normalizada, vale o primeiro que aparece em List.
func engineQueueByURL(motor Engine) map[string]knownEntry {
	queue := map[string]knownEntry{}
	for _, item := range motor.List() {
		normalized := normalizeCaptureURL(item.URL)
		if normalized == "" {
			continue
		}
		if _, exists := queue[normalized]; exists {
			continue
		}
		queue[normalized] = knownEntry{
			Location: "queue",
			Status:   rustStatusName(item.Status),
			Filename: item.Filename,
		}
	}
	return queue
}

// overlayEngineQueue completa o mapa do Rust com a fila do motor para as URLs
// pedidas. Um item do Rust que já está na fila (location "queue") prevalece;
// um item de histórico do Rust é substituído pelo item do motor.
func overlayEngineQueue(known, queue map[string]knownEntry, urls []string) {
	for _, original := range urls {
		normalized := normalizeCaptureURL(original)
		if normalized == "" {
			continue
		}
		if current, found := known[original]; found && current.Location == "queue" {
			continue
		}
		if entry, ok := queue[normalized]; ok {
			known[original] = entry
		}
	}
}

// knownEntry é uma entrada da resposta de /downloads/known-urls.
type knownEntry struct {
	Location string `json:"location"`
	Status   string `json:"status"`
	Filename string `json:"filename"`
}

// normalizeCaptureURL tira os espaços das pontas e o fragmento '#...', como
// normalize_capture_url do Rust. É a chave de comparação de URLs.
func normalizeCaptureURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if cut := strings.Index(trimmed, "#"); cut >= 0 {
		trimmed = trimmed[:cut]
	}
	return strings.TrimSpace(trimmed)
}

// rustStatusName converte o status snake_case do motor no nome PascalCase que
// o Rust usa em known-urls (format!("{:?}", download.status)).
func rustStatusName(status string) string {
	switch status {
	case "pending":
		return "Pending"
	case "downloading":
		return "Downloading"
	case "verifying":
		return "Verifying"
	case "paused":
		return "Paused"
	case "complete":
		return "Complete"
	case "corrupted":
		return "Corrupted"
	case "error":
		return "Error"
	case "cancelled":
		return "Cancelled"
	case "rate_limited":
		return "RateLimited"
	case "waiting_captcha":
		return "WaitingCaptcha"
	case "disk_full":
		return "DiskFull"
	default:
		return status
	}
}

// ============================================================================
// /captcha/submit — leva o token ao backend que é dono do download
// ============================================================================

// SubmitCaptcha entrega o token ao dono do download. Se o id está no motor,
// a fila do Go acorda. Se não está, o corpo segue para o Rust.
func (f *Front) SubmitCaptcha(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "corpo ilegível")
		return
	}
	var payload struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		writeJSONError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if f.motor != nil && f.motor.Has(payload.ID) {
		if err := f.motor.SubmitCaptcha(payload.ID, payload.Token); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
		return
	}
	f.legacy.ServeHTTP(w, requestWithBody(r, body))
}

// ============================================================================
// LIGAR O MOTOR — só se ENGINE_PROVIDERS tiver algum host
// ============================================================================

// EnableEngine liga o motor de download em Go, mas só se a lista de providers
// vier preenchida (ex.: "PixelDrain,Gofile"). Com a lista vazia, que é o
// padrão, nada muda: o motor nem é criado e o Rust baixa tudo.
//
// Um host só deve entrar na lista quando o motor baixar tão bem quanto o Rust.
// Devolve true se o motor foi ligado.
//
// Isto fica aqui, e não no main.go, de propósito: o main.go nunca menciona o
// motor, e um teste do pacote engine garante isso. Assim ninguém sobe uma
// segunda fila por engano e baixa o mesmo arquivo duas vezes.
func (f *Front) EnableEngine(router *mux.Router, database *sql.DB, providerList string) bool {
	names := splitProviders(providerList)
	if len(names) == 0 {
		return false
	}
	motor := engine.New(database, 0)
	motor.SetProviders(names)
	f.motor = motor
	if settings, err := db.LoadPublicSettings(database); err == nil {
		motor.SetGlobalTor(settings.ProxyMode == "tor" && settings.StartTor, settings.ProxyHost, settings.ProxyPort)
	}
	if err := motor.Restore(context.Background()); err != nil {
		log.Printf("motor Go: falha ao restaurar a fila: %v", err)
	}
	f.RegisterDownloads(router, motor)
	log.Printf("motor Go: assumiu os providers %v", names)
	return true
}

// StartTicker liga o relógio de um segundo do motor (estatísticas e kill switch). Sem motor, nada.
func (f *Front) StartTicker(ctx context.Context) {
	if f.motor != nil {
		go f.motor.RunTicker(ctx)
	}
}

// SyncPackage avisa o motor de que um download entrou (ou saiu, com packageID vazio) de um pacote.
// As rotas /packages só gravam no banco; sem este aviso a lista do motor ficava desatualizada
// até reiniciar. Sem motor, não faz nada (o Rust lê o pacote do banco).
func (f *Front) SyncPackage(downloadID, packageID string) {
	if f.motor != nil {
		f.motor.SyncPackage(downloadID, packageID)
	}
}

// ReleasePackage avisa o motor de que um pacote foi apagado: os itens dele ficam sem grupo.
func (f *Front) ReleasePackage(packageID string) {
	if f.motor != nil {
		f.motor.ReleasePackage(packageID)
	}
}

// ApplyLimits repassa o teto de downloads e a banda total ao motor, quando
// ele está ligado. Sem motor, não faz nada: o Rust continua dono da fila.
// globalBytesPerSec 0 não limita a banda.
func (f *Front) ApplyLimits(maxConcurrent int, globalBytesPerSec uint64) {
	if f.motor == nil {
		return
	}
	f.motor.SetLimits(maxConcurrent, globalBytesPerSec)
}

// ApplyGlobalTor repassa ao motor o botão Tor do app (proxyMode "tor" com startTor ligado), lido das
// configurações públicas que acabaram de ser gravadas. Não inicia o Tor.
func (f *Front) ApplyGlobalTor(settings models.PublicSettings) {
	if f.motor == nil {
		return
	}
	f.motor.SetGlobalTor(settings.ProxyMode == "tor" && settings.StartTor, settings.ProxyHost, settings.ProxyPort)
}

// SetTorPort repassa a porta SOCKS que o usuário já abriu. Não inicia o Tor.
func (f *Front) SetTorPort(port uint16) {
	if f.motor == nil {
		return
	}
	f.motor.SetTorPort(port)
}

// ApplyMaxConcurrent muda só o máximo de downloads. Não zera a banda.
func (f *Front) ApplyMaxConcurrent(maxConcurrent int) {
	if f.motor == nil {
		return
	}
	f.motor.SetMaxConcurrent(maxConcurrent)
}

// ApplySpeedLimit muda só o teto total de banda (bytes/s; 0 = livre).
func (f *Front) ApplySpeedLimit(bytesPerSec uint64) {
	if f.motor == nil {
		return
	}
	f.motor.SetGlobalSpeedLimit(bytesPerSec)
}

// splitProviders separa a lista de hosts de ENGINE_PROVIDERS ("PixelDrain,
// Gofile") em nomes aparados, ignorando espaços e itens vazios. Lista vazia
// devolve nil, e é isso que mantém o motor Go desligado.
func splitProviders(raw string) []string {
	var names []string
	for _, name := range strings.Split(raw, ",") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// ============================================================================
// GRAVADOR DE RESPOSTA — guarda a resposta de um handler para decidir depois
// ============================================================================

// recorder guarda a resposta de um handler para decidir depois o que fazer
// com ela (devolver, descartar ou trocar pela do Rust). É um substituto
// pequeno do httptest.ResponseRecorder, que não deve ir no binário.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newRecorder() *recorder {
	return &recorder{header: http.Header{}}
}

// Header devolve o mapa de cabeçalhos que o handler está montando. O recorder
// só o guarda; o cliente de verdade recebe tudo junto no replay.
func (r *recorder) Header() http.Header { return r.header }

// WriteHeader guarda o primeiro status informado, como o net/http faz:
// chamadas seguintes são ignoradas, e sem chamada o status vale 200.
func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

// Write anexa os bytes ao corpo guardado e, se nenhum status foi declarado,
// marca 200 — mesmo comportamento de http.ResponseWriter.
func (r *recorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.body.Write(data)
}

// statusCode devolve o status gravado; handler que não escreveu nada vale 200.
func (r *recorder) statusCode() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}

// replay devolve a resposta guardada ao cliente de verdade.
func (r *recorder) replay(w http.ResponseWriter) {
	for name, values := range r.header {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(r.statusCode())
	_, _ = w.Write(r.body.Bytes())
}
