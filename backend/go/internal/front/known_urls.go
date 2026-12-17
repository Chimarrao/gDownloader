package front

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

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
