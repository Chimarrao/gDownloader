package onedriveengine

import (
	"encoding/json"
	"net/http"
	"strings"
)

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// FileInfoHandler atende GET /onedrive/file-info?url=...: exige a URL, chama
// FileInfo (bootstrap + listagem recursiva) e devolve name, size, isFolder true
// e children; erro de rede/parsing vira 502 com a mensagem.
func FileInfoHandler(w http.ResponseWriter, r *http.Request) {
	rawURL := r.URL.Query().Get("url")
	if strings.TrimSpace(rawURL) == "" {
		writeErr(w, http.StatusBadRequest, "url obrigatório")
		return
	}
	name, size, children, err := FileInfo(rawURL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"name":     name,
		"size":     size,
		"isFolder": true,
		"children": children,
	})
}

type startDownloadRequest struct {
	URL              string   `json:"url"`
	DestPath         string   `json:"destPath"`
	SelectedChildren []string `json:"selectedChildren"`
}

// StartDownloadHandler atende POST /onedrive/jobs: decodifica url, destPath e
// selectedChildren, exige url/destPath não vazios e inicia StartDownload,
// devolvendo {"jobId": "..."} para a UI consultar o progresso.
func StartDownloadHandler(w http.ResponseWriter, r *http.Request) {
	var req startDownloadRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if strings.TrimSpace(req.URL) == "" || strings.TrimSpace(req.DestPath) == "" {
		writeErr(w, http.StatusBadRequest, "url e destPath são obrigatórios")
		return
	}
	id := StartDownload(req.URL, req.DestPath, req.SelectedChildren)
	writeJSON(w, http.StatusOK, map[string]string{"jobId": id})
}

// JobStatusHandler atende GET /onedrive/jobs/{id}: tira o snapshot do job e
// responde status, bytes totais/baixados, error e o progresso do arquivo
// atual; id desconhecido responde 404.
func JobStatusHandler(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/onedrive/jobs/")
	job := JobByID(id)
	if job == nil {
		writeErr(w, http.StatusNotFound, "job não encontrado")
		return
	}
	snap := job.snapshot()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":          snap.Status,
		"bytesDownloaded": snap.BytesDownloaded,
		"totalBytes":      snap.TotalBytes,
		"error":           snap.Error,
		"currentPath":     snap.CurrentPath,
		"currentFilename": snap.CurrentFilename,
		"currentBytes":    snap.CurrentBytes,
		"currentTotal":    snap.CurrentTotal,
	})
}

// EnginePort é a porta fixa (loopback 48653) onde main.go sobe o listener
// único compartilhado pelos motores de nuvem (OneDrive, pCloud) para o backend
// Rust chamar via HTTP.
const EnginePort = 48653

// RegisterRoutes registra os endpoints do OneDrive no mux compartilhado:
// /onedrive/file-info, /onedrive/jobs (só POST inicia) e /onedrive/jobs/{id}.
func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/onedrive/file-info", FileInfoHandler)
	mux.HandleFunc("/onedrive/jobs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			StartDownloadHandler(w, r)
			return
		}
		writeErr(w, http.StatusMethodNotAllowed, "método não suportado")
	})
	mux.HandleFunc("/onedrive/jobs/", JobStatusHandler)
}
