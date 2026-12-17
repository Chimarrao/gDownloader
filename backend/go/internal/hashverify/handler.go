package hashverify

import (
	"encoding/json"
	"net/http"

	"gdownloader-go/internal/models"
)

// Handler atende POST /hash/verify com o corpo JSON {"path": "...",
// "expected": {"algorithm": "...", "value": "..."}}. Valida os campos
// obrigatórios (path e expected.value) e confere o arquivo em disco com
// VerifyFile, de forma síncrona (não há streaming de progresso nesta rota).
// JSON inválido ou campo faltando responde 400; erro de leitura/algoritmo
// desconhecido responde 500 com o texto do erro; sucesso devolve
// VerificationResult (actual, expected, matched) em JSON.
func Handler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path     string              `json:"path"`
		Expected models.ExpectedHash `json:"expected"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"JSON inválido"}`, http.StatusBadRequest)
		return
	}
	if req.Path == "" || req.Expected.Value == "" {
		http.Error(w, `{"error":"path e expected são obrigatórios"}`, http.StatusBadRequest)
		return
	}
	result, err := VerifyFile(req.Path, req.Expected, nil)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
