package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gorilla/mux"
)

// Handler devolve as rotas /downloads da fila prontas para uso.
func (s *Service) Handler() http.Handler {
	router := mux.NewRouter()
	Register(router, s)
	return router
}

// Has diz se o download com este id está na fila.
func (s *Service) Has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, found := s.items[id]
	return found
}

// Register liga a fila nas rotas /downloads que a interface já conhece.
// Não chame isto no processo que convive com o scheduler Rust: os dois
// passariam a baixar a mesma fila.
func Register(router *mux.Router, service *Service) {
	registerQueueRoutes(router, service)
	registerReportRoutes(router, service)
	registerActionRoutes(router, service)
	registerNumericOptionRoutes(router, service)
	registerToggleOptionRoutes(router, service)
	router.HandleFunc("/downloads/{id}", func(w http.ResponseWriter, r *http.Request) {
		noContent(w, service.Cancel(mux.Vars(r)["id"]))
	}).Methods(http.MethodDelete)
}

// registerQueueRoutes monta a coleção GET/POST /downloads e os comandos
// globais de limpar encerrados, pausar todos e retomar todos.
func registerQueueRoutes(router *mux.Router, service *Service) {
	router.HandleFunc("/downloads", handleCollection(service)).Methods(http.MethodGet, http.MethodPost)
	router.HandleFunc("/downloads/finished", func(w http.ResponseWriter, r *http.Request) {
		noContent(w, service.ClearFinished())
	}).Methods(http.MethodDelete)
	router.HandleFunc("/downloads/pause-all", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]int{"paused": service.PauseAll()})
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/resume-all", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]int{"resumed": service.ResumeAll()})
	}).Methods(http.MethodPost)
}

// registerActionRoutes registra as ações por id sem corpo JSON: log de eventos,
// pausa, retomada, retry, restart, force, pin e as duas remoções.
func registerActionRoutes(router *mux.Router, service *Service) {
	router.HandleFunc("/downloads/{id}/events", func(w http.ResponseWriter, r *http.Request) {
		rows, err := service.Log(mux.Vars(r)["id"])
		if err != nil {
			writeServiceErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, rows)
	}).Methods(http.MethodGet)
	router.HandleFunc("/downloads/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		noContent(w, service.Pause(mux.Vars(r)["id"]))
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		noContent(w, service.Resume(mux.Vars(r)["id"]))
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/{id}/retry", func(w http.ResponseWriter, r *http.Request) {
		noContent(w, service.Retry(mux.Vars(r)["id"]))
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/{id}/restart", func(w http.ResponseWriter, r *http.Request) {
		noContent(w, service.Restart(mux.Vars(r)["id"]))
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/{id}/force", func(w http.ResponseWriter, r *http.Request) {
		noContent(w, service.Force(mux.Vars(r)["id"]))
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/{id}/pin", func(w http.ResponseWriter, r *http.Request) {
		noContent(w, service.TogglePin(mux.Vars(r)["id"]))
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/{id}/remove-with-files", func(w http.ResponseWriter, r *http.Request) {
		noContent(w, service.RemoveWithFiles(mux.Vars(r)["id"]))
	}).Methods(http.MethodDelete)
	router.HandleFunc("/downloads/{id}/remove", func(w http.ResponseWriter, r *http.Request) {
		noContent(w, service.Remove(mux.Vars(r)["id"]))
	}).Methods(http.MethodDelete)
}

// registerNumericOptionRoutes registra os POSTs que decodificam um valor
// numérico no corpo JSON para alterar prioridade, limite KiB/s ou partes.
func registerNumericOptionRoutes(router *mux.Router, service *Service) {
	router.HandleFunc("/downloads/{id}/priority", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Priority int32 `json:"priority"`
		}
		if !decode(w, r, &body) {
			return
		}
		noContent(w, service.SetPriority(mux.Vars(r)["id"], body.Priority))
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/{id}/speed-limit", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			SpeedLimitKib uint64 `json:"speed_limit_kib"`
		}
		if !decode(w, r, &body) {
			return
		}
		noContent(w, service.SetSpeedLimit(mux.Vars(r)["id"], body.SpeedLimitKib))
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/{id}/parallel-parts", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ParallelParts uint32 `json:"parallel_parts"`
		}
		if !decode(w, r, &body) {
			return
		}
		noContent(w, service.SetParallelParts(mux.Vars(r)["id"], body.ParallelParts))
	}).Methods(http.MethodPost)
}

// registerToggleOptionRoutes registra o move (string dest_dir) e os POSTs
// booleanos de rede (auto-tor e tor-required).
func registerToggleOptionRoutes(router *mux.Router, service *Service) {
	router.HandleFunc("/downloads/{id}/move", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			DestDir string `json:"dest_dir"`
		}
		if !decode(w, r, &body) {
			return
		}
		noContent(w, service.Move(mux.Vars(r)["id"], body.DestDir))
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/{id}/auto-tor", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if !decode(w, r, &body) {
			return
		}
		noContent(w, service.SetAutoTor(mux.Vars(r)["id"], body.Enabled))
	}).Methods(http.MethodPost)
	router.HandleFunc("/downloads/{id}/tor-required", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if !decode(w, r, &body) {
			return
		}
		noContent(w, service.SetTorRequired(mux.Vars(r)["id"], body.Enabled))
	}).Methods(http.MethodPost)
}

// handleCollection atende GET /downloads (lista atual) e POST /downloads:
// decodifica AddRequest, devolve 400 com o erro de Add em caso de falha ou 200
// com o item; outros métodos respondem 405 com o mesmo texto do Rust.
func handleCollection(service *Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, service.List())
		case http.MethodPost:
			var req AddRequest
			if !decode(w, r, &req) {
				return
			}
			status, body := addReply(service.Add(r.Context(), req))
			writeJSON(w, status, body)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "método não permitido"})
		}
	}
}

func decode(w http.ResponseWriter, r *http.Request, dest any) bool {
	if err := json.NewDecoder(r.Body).Decode(dest); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
		return false
	}
	return true
}

func noContent(w http.ResponseWriter, err error) {
	if err != nil {
		writeServiceErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeServiceErr converte *httpError no status e na mensagem originais do
// Rust; qualquer outro tipo de erro vira 500 com err.Error() no campo error.
func writeServiceErr(w http.ResponseWriter, err error) {
	var httpErr *httpError
	if errors.As(err, &httpErr) {
		writeJSON(w, httpErr.status, map[string]string{"error": httpErr.msg})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// registerReportRoutes registra as consultas do Capturador: grupos de duplicados e links já
// conhecidos (na fila ou no histórico). Ficam antes das rotas com {id}.
func registerReportRoutes(router *mux.Router, service *Service) {
	router.HandleFunc("/downloads/duplicates", func(w http.ResponseWriter, r *http.Request) {
		groups, err := service.Duplicates()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, groups)
	}).Methods(http.MethodGet)
	router.HandleFunc("/downloads/known-urls", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			URLs []string `json:"urls"`
		}
		if !decode(w, r, &body) {
			return
		}
		known, err := service.KnownURLs(body.URLs)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"known": known})
	}).Methods(http.MethodPost)
}

// addReply traduz o resultado do Add na resposta HTTP: o download (200), o arquivo já baixado
// (409 com o duplicado, para a interface perguntar o que fazer), a falha ao ler o link (400 com o
// prefixo e o texto legível do Rust) ou outro erro (400).
func addReply(item Item, err error) (int, any) {
	if err == nil {
		return http.StatusOK, item
	}
	var duplicate *DuplicateError
	if errors.As(err, &duplicate) {
		return http.StatusConflict, map[string]any{"error": duplicate.Error(), "duplicate": duplicate.Existing}
	}
	message := err.Error()
	var info *InfoError
	if errors.As(err, &info) {
		message = "Falha ao obter informações do arquivo: " + prettifyDownloadError(message)
	}
	return http.StatusBadRequest, map[string]string{"error": message}
}

// AddPayload adiciona um download a partir do corpo JSON de POST /downloads e devolve o status e o
// corpo da resposta. O Click'n'Load usa isto para os links entrarem pela mesma porta do app.
func (s *Service) AddPayload(ctx context.Context, payload []byte) (int, []byte) {
	var req AddRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return http.StatusBadRequest, []byte(`{"error":"JSON inválido"}`)
	}
	status, body := addReply(s.Add(ctx, req))
	encoded, _ := json.Marshal(body)
	return status, encoded
}
