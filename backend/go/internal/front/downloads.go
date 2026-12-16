package front

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/engine"
)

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
		if request.URL != "" && motor.OwnsURL(request.URL) {
			motor.Handler().ServeHTTP(w, replayed)
			return
		}
		f.legacy.ServeHTTP(w, replayed)
	}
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

		known := map[string]knownEntry{}
		if f.legacy.Ready() {
			fromRust := newRecorder()
			f.legacy.ServeHTTP(fromRust, requestWithBody(r, body))
			if fromRust.statusCode() != http.StatusOK {
				fromRust.replay(w)
				return
			}
			var parsed struct {
				Known map[string]knownEntry `json:"known"`
			}
			if err := json.Unmarshal(fromRust.body.Bytes(), &parsed); err == nil {
				for url, entry := range parsed.Known {
					known[url] = entry
				}
			}
		}

		// Pendura a fila do motor: por URL normalizada (sem espaços e sem '#...').
		engineByURL := map[string]knownEntry{}
		for _, item := range motor.List() {
			normalized := normalizeCaptureURL(item.URL)
			if normalized == "" {
				continue
			}
			if _, exists := engineByURL[normalized]; exists {
				continue
			}
			engineByURL[normalized] = knownEntry{
				Location: "queue",
				Status:   rustStatusName(item.Status),
				Filename: item.Filename,
			}
		}
		for _, original := range request.URLs {
			normalized := normalizeCaptureURL(original)
			if normalized == "" {
				continue
			}
			current, found := known[original]
			if found && current.Location == "queue" {
				continue
			}
			if entry, ok := engineByURL[normalized]; ok {
				known[original] = entry
			}
		}
		if known == nil {
			known = map[string]knownEntry{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"known": known})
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

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
