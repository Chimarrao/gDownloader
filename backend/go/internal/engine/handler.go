package engine

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
)

// Register liga a fila nas rotas /downloads que a interface já conhece.
// Não chame isto no processo que convive com o scheduler Rust: os dois
// passariam a baixar a mesma fila.
func Register(router *mux.Router, service *Service) {
	router.HandleFunc("/downloads", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, http.StatusOK, service.List())
		case http.MethodPost:
			var req AddRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON inválido"})
				return
			}
			item, err := service.Add(r.Context(), req)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, item)
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "método não permitido"})
		}
	}).Methods(http.MethodGet, http.MethodPost)

	router.HandleFunc("/downloads/{id}/pause", func(w http.ResponseWriter, r *http.Request) {
		if err := service.Pause(mux.Vars(r)["id"]); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}).Methods(http.MethodPost)

	router.HandleFunc("/downloads/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		if err := service.Resume(mux.Vars(r)["id"]); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}).Methods(http.MethodPost)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
