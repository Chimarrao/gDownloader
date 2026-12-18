// Package clicknload atende as rotas do Click'n'Load do JDownloader na porta
// local 127.0.0.1:9666: /flash/add, /flash/addcrypted, /flash/addcrypted2 e
// /jdcheck.js. Os links recebidos entram na fila pelo MESMO roteamento do
// POST /downloads (o dono do host decide se vai ao motor Go ou ao Rust), e as
// opções padrão (pasta de destino, tentativas, banda e partes) vêm das
// configurações públicas salvas no banco.
package clicknload

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/models"
)

// AddFunc envia um corpo JSON de POST /downloads ao roteador da porta de
// entrada e devolve o status HTTP e o corpo da resposta. O main.go injeta a
// função que usa o mesmo caminho de um link colado na interface, para o
// Click'n'Load não criar uma segunda fila nem errar o dono do host.
type AddFunc func(ctx context.Context, payload []byte) (status int, body []byte)

// handler guarda o banco (para ler as configurações padrão) e a função que
// adiciona cada URL. Não tem estado mutável próprio; pode ser compartilhado.
type handler struct {
	database *sql.DB
	add      AddFunc
}

// NewHandler monta o roteador HTTP do Click'n'Load. database pode ser nil em
// teste (usa as configurações padrão); add nunca pode ser nil.
func NewHandler(database *sql.DB, add AddFunc) http.Handler {
	h := &handler{database: database, add: add}
	mux := http.NewServeMux()
	mux.HandleFunc("/flash/add", h.flashAdd)
	mux.HandleFunc("/flash/addcrypted", h.flashAddcrypted)
	mux.HandleFunc("/flash/addcrypted2", h.flashAddcrypted2)
	mux.HandleFunc("/jdcheck.js", jdCheck)
	return mux
}

// flashAdd atende POST /flash/add (links em texto puro).
func (h *handler) flashAdd(w http.ResponseWriter, r *http.Request) {
	h.handle(w, r, "flash/add")
}

// flashAddcrypted atende POST /flash/addcrypted (links em base64).
func (h *handler) flashAddcrypted(w http.ResponseWriter, r *http.Request) {
	h.handle(w, r, "flash/addcrypted")
}

// flashAddcrypted2 atende POST /flash/addcrypted2 (segundo formato de base64).
func (h *handler) flashAddcrypted2(w http.ResponseWriter, r *http.Request) {
	h.handle(w, r, "flash/addcrypted2")
}

// jdCheck responde GET /jdcheck.js dizendo ao JDownloader que o app está
// rodando. O conteúdo e os cabeçalhos são os mesmos do Rust.
func jdCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_, _ = w.Write([]byte("jdownloader=true;\nvar jdownloader=true;\nvar jd=true;\n"))
}

// clickForm são os campos do formulário que o Click'n'Load envia. Só urls,
// url e crypted trazem links; os outros existem no protocolo e são ignorados.
type clickForm struct {
	URLs    string
	URL     string
	Crypted string
}

// handle faz o trabalho comum das três rotas /flash/add*: lê o formulário,
// extrai as URLs, adiciona cada uma pelo roteador e devolve o resumo em texto
// puro (success com contagem, ou o erro de cada URL que falhou).
func (h *handler) handle(w http.ResponseWriter, r *http.Request, kind string) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	_ = r.ParseForm()
	form := clickForm{
		URLs:    r.FormValue("urls"),
		URL:     r.FormValue("url"),
		Crypted: r.FormValue("crypted"),
	}
	urls := extractURLsFromForm(form)
	if len(urls) == 0 {
		textResponse(w, http.StatusBadRequest, "Nenhuma URL reconhecida no payload Click'n'Load.")
		return
	}

	options := h.defaultOptions()
	added := 0
	var failed []string
	for _, url := range urls {
		payload, err := buildAddPayload(url, options)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s (%v)", url, err))
			continue
		}
		status, body := h.add(r.Context(), payload)
		if status >= 200 && status < 300 {
			added++
			continue
		}
		failed = append(failed, fmt.Sprintf("%s (%s)", url, failureReason(body)))
	}
	writeResult(w, added, failed)
}

// writeResult monta a resposta de texto do Click'n'Load: se ao menos uma URL
// entrou, 200 com "success" e as contagens; se nenhuma entrou, 400 com a lista
// de falhas.
func writeResult(w http.ResponseWriter, added int, failed []string) {
	if added > 0 {
		body := fmt.Sprintf("success\nadded=%d", added)
		if len(failed) > 0 {
			body += fmt.Sprintf("\nfailed=%d", len(failed))
		}
		textResponse(w, http.StatusOK, body)
		return
	}
	textResponse(w, http.StatusBadRequest,
		"Nenhuma URL pôde ser adicionada.\n"+strings.Join(failed, "\n"))
}

// textResponse escreve texto puro com CORS liberado, como o Rust faz para o
// navegador que chama o Click'n'Load.
func textResponse(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// downloadOptions são as opções padrão aplicadas a cada link do Click'n'Load,
// copiadas das configurações públicas como o Rust fazia.
type downloadOptions struct {
	destDir       string
	maxRetries    uint32
	speedLimitKib uint64
	parallelParts uint32
}

// defaultOptions lê as configurações públicas do banco e devolve as opções
// de download; se o banco estiver ausente ou a leitura falhar, usa os padrões
// do Rust, para o Click'n'Load não deixar de adicionar por causa de config.
func (h *handler) defaultOptions() downloadOptions {
	settings := models.DefaultPublicSettings()
	if h.database != nil {
		if loaded, err := db.LoadPublicSettings(h.database); err == nil {
			settings = loaded
		}
	}
	retries := settings.MaxRetriesPerDownload
	if retries > 0 {
		retries--
	}
	parts := settings.ParallelPartsPerDownload
	if parts < 1 {
		parts = 1
	}
	return downloadOptions{
		destDir:       settings.OutputDir,
		maxRetries:    retries,
		speedLimitKib: settings.SpeedLimitKib,
		parallelParts: parts,
	}
}

// addPayload é o JSON aceito por POST /downloads, com os mesmos nomes de
// campo do Rust (snake_case).
type addPayload struct {
	URL           string `json:"url"`
	DestDir       string `json:"dest_dir"`
	MaxRetries    uint32 `json:"max_retries"`
	SpeedLimitKib uint64 `json:"speed_limit_kib"`
	ParallelParts uint32 `json:"parallel_parts"`
}

// buildAddPayload monta o corpo JSON de POST /downloads para uma URL com as
// opções padrão. Erro só acontece se o JSON não puder ser codificado (não
// deve ocorrer com só campos simples).
func buildAddPayload(url string, options downloadOptions) ([]byte, error) {
	return json.Marshal(addPayload{
		URL:           url,
		DestDir:       options.destDir,
		MaxRetries:    options.maxRetries,
		SpeedLimitKib: options.speedLimitKib,
		ParallelParts: options.parallelParts,
	})
}

// failureReason tenta ler {"error":"..."} do corpo devolvido pelo roteador;
// se não for esse JSON, devolve o texto puro (ou "erro desconhecido" quando
// vazio), para a mensagem aparecer no resumo do Click'n'Load.
func failureReason(body []byte) string {
	var parsed struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &parsed); err == nil && parsed.Error != "" {
		return parsed.Error
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return "erro desconhecido"
	}
	return text
}
