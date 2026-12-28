package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"

	"github.com/gorilla/mux"

	front "gdownloader-go/internal"
	"gdownloader-go/internal/models"
	"gdownloader-go/internal/tools/config"
)

// registerConfigRoutes liga as rotas de configuração: configurações públicas e secretas, limites de
// downloads, teste de proxy e o Tor.
func registerConfigRoutes(r *mux.Router, database *sql.DB, gateway *front.Front) {
	// As configurações ficam no SQLite; as que mudam o comportamento da fila (limites, Tor) também são
	// aplicadas na hora ao motor de downloads.
	r.HandleFunc("/config/public", func(w http.ResponseWriter, req *http.Request) {
		config.LoadPublicSettings(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/config/public", func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, `{"error":"corpo ilegível"}`, http.StatusBadRequest)
			return
		}
		var settings struct {
			MaxConcurrentDownloads int    `json:"maxConcurrentDownloads"`
			SpeedLimitKib          uint64 `json:"speedLimitKib"`
		}
		_ = json.Unmarshal(body, &settings)
		if settings.MaxConcurrentDownloads < 1 {
			settings.MaxConcurrentDownloads = 1
		}
		gateway.ApplyLimits(settings.MaxConcurrentDownloads, settings.SpeedLimitKib*1024)
		var tor models.PublicSettings
		if json.Unmarshal(body, &tor) == nil {
			gateway.ApplyGlobalTor(tor)
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		config.UpdatePublicSettings(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/config/secure", func(w http.ResponseWriter, req *http.Request) {
		config.LoadSecureSettings(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/config/secure", func(w http.ResponseWriter, req *http.Request) {
		config.UpdateSecureSettings(w, req, database)
	}).Methods("POST")
	r.HandleFunc("/config/legacy-migrations", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			config.LoadLegacyMigrations(w, req, database)
		case "POST":
			config.RecordLegacyMigration(w, req, database)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "POST")
	registerRuntimeRoutes(r, database, gateway)
}

// registerRuntimeRoutes liga as rotas que mudam a fila em andamento: limite de downloads e de banda,
// teste de proxy e a porta do Tor.
func registerRuntimeRoutes(r *mux.Router, database *sql.DB, gateway *front.Front) {
	// Limite de downloads simultâneos e de banda: aplicado na hora à fila.
	r.HandleFunc("/config/downloads", func(w http.ResponseWriter, req *http.Request) {
		var body struct {
			MaxConcurrentDownloads *int    `json:"max_concurrent_downloads"`
			SpeedLimitKib          *uint64 `json:"speed_limit_kib"`
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		if body.MaxConcurrentDownloads != nil {
			limit := *body.MaxConcurrentDownloads
			if limit < 1 {
				limit = 1
			}
			gateway.ApplyMaxConcurrent(limit)
		}
		if body.SpeedLimitKib != nil {
			gateway.ApplySpeedLimit(*body.SpeedLimitKib * 1024)
		}
		w.WriteHeader(http.StatusNoContent)
	}).Methods("POST")
	r.HandleFunc("/config/test-proxy", func(w http.ResponseWriter, req *http.Request) {
		config.TestProxy(w, req, database)
	}).Methods("GET")
	r.HandleFunc("/config/tor-runtime", func(w http.ResponseWriter, req *http.Request) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			http.Error(w, `{"error":"corpo ilegível"}`, http.StatusBadRequest)
			return
		}
		var payload struct {
			SocksPort *int `json:"socks_port"`
		}
		_ = json.Unmarshal(body, &payload)
		port := uint16(0)
		if payload.SocksPort != nil && *payload.SocksPort > 0 {
			port = uint16(*payload.SocksPort)
		}
		gateway.SetTorPort(port)
		req.Body = io.NopCloser(bytes.NewReader(body))
		config.UpdateTorRuntime(w, req, database)
	}).Methods("POST")
}
