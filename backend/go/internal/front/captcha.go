package front

import (
	"encoding/json"
	"io"
	"net/http"
)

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
