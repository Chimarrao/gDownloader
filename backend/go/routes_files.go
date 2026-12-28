package main

import (
	"database/sql"
	"net/http"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/archive/passwords"
	"gdownloader-go/internal/engine/stats"
	"gdownloader-go/internal/helpers/hashverify"
	"gdownloader-go/internal/helpers/health"
	"gdownloader-go/internal/tools/capturestate"
	"gdownloader-go/internal/tools/integrity"
	"gdownloader-go/internal/tools/links"
	"gdownloader-go/internal/tools/system"
)

// registerFileRoutes liga as rotas de arquivos, disco e utilidades: saúde, estatísticas, discos, hash,
// integridade, importação de contêineres (.dlc/.ccf/.rsdf), senhas de extração e o estado do Capturador.
func registerFileRoutes(r *mux.Router, database *sql.DB) {
	// Saúde do backend.
	r.HandleFunc("/health", health.Handler).Methods("GET")

	// Histórico de velocidade do último minuto.
	r.HandleFunc("/stats/realtime", stats.Handler).Methods("GET")

	// Uso e lista de discos.
	r.HandleFunc("/system/disk", system.DiskUsageHandler).Methods("GET")
	r.HandleFunc("/system/disks", system.ListDisksHandler).Methods("GET")

	// Conferência de hash e de integridade de arquivos.
	r.HandleFunc("/hash/verify", hashverify.Handler).Methods("POST")
	r.HandleFunc("/integrity/check", integrity.Handler).Methods("GET")

	// Importação de contêineres de links (.dlc/.ccf/.rsdf).
	r.HandleFunc("/links/import-container", links.Handler).Methods("POST")
	registerPasswordRoutes(r, database)
}

// registerPasswordRoutes liga as rotas das senhas de extração e do estado do Capturador de Links.
func registerPasswordRoutes(r *mux.Router, database *sql.DB) {
	// Senhas de extração.
	r.HandleFunc("/archive-passwords", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case http.MethodGet:
			passwords.ListHandler(w, req, database)
		case http.MethodPost:
			passwords.AddHandler(w, req, database)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "POST")
	r.HandleFunc("/archive-passwords/import", func(w http.ResponseWriter, req *http.Request) {
		passwords.ImportHandler(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/archive-passwords/success", func(w http.ResponseWriter, req *http.Request) {
		passwords.SuccessHandler(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/archive-passwords/delete", func(w http.ResponseWriter, req *http.Request) {
		passwords.ForgetHandler(w, req, database)
	}).Methods("POST")

	// Capturador de Links — persiste o texto bruto colado no app_kv (SQLite)
	r.HandleFunc("/capture-state", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			capturestate.Get(w, req, database)
		case "PUT":
			capturestate.Save(w, req, database)
		default:
			http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "PUT")
}
