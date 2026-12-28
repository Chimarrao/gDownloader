package main

import (
	"database/sql"
	"net/http"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/providers"
	"gdownloader-go/internal/tools/proxyintercept"
)

// registerSiteRoutes liga as rotas dos sites: lista, detecção, informações do link (com cache) e o
// proxy de interceptação.
func registerSiteRoutes(r *mux.Router, database *sql.DB, dbPath string) {
	// Sites: lista, detecção e informações do link.
	r.HandleFunc("/providers", func(w http.ResponseWriter, req *http.Request) {
		providers.ListProviders(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/detect", func(w http.ResponseWriter, req *http.Request) {
		providers.DetectProvider(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/file-info", func(w http.ResponseWriter, req *http.Request) {
		providers.FileInfo(w, req, database)
	}).Methods("GET")
	// Cache de file-info: tabela compartilhada no SQLite; o Go atende as três
	// rotas (ler uma entrada, medir e limpar) (ler uma entrada, medir e limpar).
	r.HandleFunc("/file-info/cache", func(w http.ResponseWriter, req *http.Request) {
		providers.CachedFileInfo(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/file-info/cache/stats", func(w http.ResponseWriter, req *http.Request) {
		providers.FileInfoCacheStats(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/file-info/cache", func(w http.ResponseWriter, req *http.Request) {
		providers.ClearFileInfoCache(w, req, database)
	}).Methods("DELETE")

	// Proxy de interceptação de downloads do navegador.
	r.HandleFunc("/intercept", func(w http.ResponseWriter, req *http.Request) {
		proxyintercept.AddInterceptHandler(w, req, database, dbPath)
	}).Methods("POST")
	r.HandleFunc("/intercept/status", func(w http.ResponseWriter, req *http.Request) {
		proxyintercept.StatusHandler(w, req, database, dbPath)
	}).Methods("GET")
	r.HandleFunc("/intercept/history", func(w http.ResponseWriter, req *http.Request) {
		proxyintercept.HistoryHandler(w, req, database)
	}).Methods("GET")

}
