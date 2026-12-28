package main

import (
	"database/sql"
	"net/http"

	"github.com/gorilla/mux"

	front "gdownloader-go/internal"
	"gdownloader-go/internal/captcha"
	"gdownloader-go/internal/db/history"
	"gdownloader-go/internal/engine/packages"
	"gdownloader-go/internal/tools/ws"
)

// registerQueueRoutes liga as rotas dos pacotes (grupos de downloads), do captcha, do WebSocket e do histórico.
func registerQueueRoutes(r *mux.Router, database *sql.DB, gateway *front.Front) {
	// Pacotes (grupos de downloads).
	r.HandleFunc("/packages", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			packages.ListPackages(w, req, database)
		case "POST":
			packages.CreatePackage(w, req, database)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "POST")
	r.HandleFunc("/packages/{id}", func(w http.ResponseWriter, req *http.Request) {
		// As rotas de pacote gravam no banco; o motor guarda uma cópia na memória, então ele é avisado
		// também (senão a lista só mostra o grupo certo depois de reiniciar o app).
		gateway.ReleasePackage(mux.Vars(req)["id"])
		packages.DeletePackage(w, req, database)
	}).Methods("DELETE")
	r.HandleFunc("/packages/{package_id}/assign/{download_id}", func(w http.ResponseWriter, req *http.Request) {
		vars := mux.Vars(req)
		gateway.SyncPackage(vars["download_id"], vars["package_id"])
		packages.AssignDownloadToPackage(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/packages/unassign/{download_id}", func(w http.ResponseWriter, req *http.Request) {
		gateway.SyncPackage(mux.Vars(req)["download_id"], "")
		packages.UnassignDownloadFromPackage(w, req, database)
	}).Methods("DELETE")

	// WebSocket: progresso e eventos da fila.
	r.HandleFunc("/ws", ws.Handler).Methods("GET")

	// Captcha: a página que o navegador do app abre e a entrega do token resolvido.
	r.HandleFunc("/captcha", func(w http.ResponseWriter, req *http.Request) {
		captcha.CaptchaPage(w, req)
	}).Methods("GET")
	// O token devolve o download que esperava o captcha para a fila.
	r.HandleFunc("/captcha/submit", gateway.SubmitCaptcha).Methods("POST")
	registerHistoryRoutes(r, database)
}

// registerHistoryRoutes liga as rotas do histórico de downloads concluídos.
func registerHistoryRoutes(r *mux.Router, database *sql.DB) {
	// Histórico de downloads concluídos.
	r.HandleFunc("/history", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			history.ListHistory(w, req, database)
		case "POST":
			history.SaveHistory(w, req, database)
		case "DELETE":
			history.ClearHistory(w, req, database)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "POST", "DELETE")
	r.HandleFunc("/history/hosts", func(w http.ResponseWriter, req *http.Request) {
		history.ListHistoryHosts(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/history/item", func(w http.ResponseWriter, req *http.Request) {
		history.UpsertHistoryItem(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/history/{id}", func(w http.ResponseWriter, req *http.Request) {
		history.DeleteHistoryItem(w, req, database)
	}).Methods("DELETE")
}
