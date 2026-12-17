// Package packages atende as rotas de pacotes (grupos de downloads): listar,
// criar, apagar, colocar um download no pacote e tirar um download do pacote.
//
// A lógica fica neste handler.go; o SQL está em internal/db/packages.go. As
// respostas seguir o contrato do Rust (JSON com os campos do models.Package,
// 400 para corpo/parâmetro inválido e 204 para as ações sem corpo).
package packages

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/models"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// createPackageRequest é o corpo aceito por POST /packages. Os campos
// opcionais são ponteiros para distinguir "não enviado" (nil) de vazio/zero:
// sem color usa a cor padrão; sem priority usa 0.
type createPackageRequest struct {
	Name            string  `json:"name"`
	Color           *string `json:"color"`
	Comment         *string `json:"comment"`
	DestDirOverride *string `json:"destDirOverride"`
	Priority        *int32  `json:"priority"`
}

// writeJSON escreve a resposta JSON com o status dado e ignora o erro do
// encoder (a conexão provavelmente já caiu se ele falhar). Coloca o
// Content-Type antes do WriteHeader, senão o cabeçalho não vale.
func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError é um atalho para as respostas de erro: JSON {"error": msg} com o
// status HTTP indicado, no mesmo formato que a interface lê do Rust.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// ListPackages atende GET /packages e devolve todos os pacotes em JSON
// (ordenados por prioridade e criação pelo db.ListPackages). Falha do banco
// vira 500 com o texto do erro; a lista nunca é null.
func ListPackages(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	items, err := db.ListPackages(database)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// CreatePackage atende POST /packages. Valida JSON e nome obrigatório (400),
// gera um id UUID novo, define a cor padrão "#7c6fff" quando color não vem
// preenchida, usa prioridade 0 quando ausente e createdAt = agora em segundos.
// Grava no banco e devolve o pacote criado (200) com os mesmos campos gravados.
func CreatePackage(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	var req createPackageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "nome obrigatório")
		return
	}
	id := uuid.New().String()
	now := uint64(time.Now().Unix())
	color := "#7c6fff"
	if req.Color != nil && *req.Color != "" {
		color = *req.Color
	}
	var priority int32
	if req.Priority != nil {
		priority = *req.Priority
	}
	pkg := models.Package{
		ID:              id,
		Name:            req.Name,
		Color:           color,
		Comment:         req.Comment,
		DestDirOverride: req.DestDirOverride,
		Priority:        priority,
		CreatedAt:       now,
	}
	if err := db.InsertPackage(database, pkg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pkg)
}

// DeletePackage atende DELETE /packages/{id}. Lê o id das variáveis do mux
// (gorilla/mux) e, se não houver, da query ?id=; sem id responde 400. O
// db.DeletePackage solta os downloads antes de apagar o pacote (eles continuam
// na fila). Em sucesso responde 204 sem corpo; erro do banco vira 500.
func DeletePackage(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	vars := mux.Vars(r)
	id := vars["id"]
	if id == "" {
		id = r.URL.Query().Get("id")
	}
	if id == "" {
		writeError(w, http.StatusBadRequest, "id obrigatório")
		return
	}
	if err := db.DeletePackage(database, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AssignDownloadToPackage atende POST /packages/{package_id}/assign/{download_id}
// e grava o package_id no download. Exige os dois ids do mux (400 se faltar);
// o db só faz o UPDATE, então ids inexistentes não dão erro, apenas não mudam
// linha nenhuma. Sucesso responde 204; erro do banco, 500.
func AssignDownloadToPackage(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	vars := mux.Vars(r)
	pkgID := vars["package_id"]
	dlID := vars["download_id"]
	if pkgID == "" || dlID == "" {
		writeError(w, http.StatusBadRequest, "parâmetros obrigatórios")
		return
	}
	if err := db.AssignDownloadToPackage(database, pkgID, dlID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UnassignDownloadFromPackage atende DELETE /packages/unassign/{download_id}
// e tira o download do pacote (package_id vira NULL). Sem download_id responde
// 400; sucesso é 204 sem corpo e falha do banco é 500.
func UnassignDownloadFromPackage(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	vars := mux.Vars(r)
	dlID := vars["download_id"]
	if dlID == "" {
		writeError(w, http.StatusBadRequest, "download_id obrigatório")
		return
	}
	if err := db.UnassignDownloadFromPackage(database, dlID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
