package archivepasswords

import (
	"database/sql"
	"encoding/json"
	"net/http"
)

type passwordRequest struct {
	Password string  `json:"password"`
	Source   *string `json:"source"`
}

type importRequest struct {
	Passwords []string `json:"passwords"`
	Source    *string  `json:"source"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func sourceOr(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}
	return *value
}

// List GET /archive-passwords
func ListHandler(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	items, err := List(r.Context(), database, 500)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// Add POST /archive-passwords
func AddHandler(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var body passwordRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if err := Add(r.Context(), database, body.Password, sourceOr(body.Source, "manual")); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Import POST /archive-passwords/import
func ImportHandler(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var body importRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	source := sourceOr(body.Source, "manual")
	for _, password := range body.Passwords {
		if err := Add(r.Context(), database, password, source); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// Success POST /archive-passwords/success
func SuccessHandler(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var body passwordRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if err := RecordSuccess(r.Context(), database, body.Password, sourceOr(body.Source, "auto")); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ForgetHandler POST /archive-passwords/delete
func ForgetHandler(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var body passwordRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if err := Forget(r.Context(), database, body.Password); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
