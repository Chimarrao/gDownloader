package main

import (
	"net/http"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/providers/torrent/torrentapi"
	"gdownloader-go/internal/providers/torrent/torrentengine"
)

// registerTorrentRoutes liga as rotas dos torrents (cliente BitTorrent em Go).
func registerTorrentRoutes(r *mux.Router, torrentEngine *torrentengine.Engine) {
	// Torrents: adicionar, listar, pausar, retomar, conferir, escolher arquivos e ver pares.
	r.HandleFunc("/torrents", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			torrentapi.List(w, req, torrentEngine)
		case "POST":
			torrentapi.Add(w, req, torrentEngine)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "POST")
	r.HandleFunc("/torrents/{id}", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case "GET":
			torrentapi.Get(w, req, torrentEngine)
		case "DELETE":
			torrentapi.Remove(w, req, torrentEngine)
		default:
			http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		}
	}).Methods("GET", "DELETE")
	r.HandleFunc("/torrents/{id}/pause", func(w http.ResponseWriter, req *http.Request) {
		torrentapi.Pause(w, req, torrentEngine)
	}).Methods("POST")
	r.HandleFunc("/torrents/{id}/resume", func(w http.ResponseWriter, req *http.Request) {
		torrentapi.Resume(w, req, torrentEngine)
	}).Methods("POST")
	r.HandleFunc("/torrents/{id}/recheck", func(w http.ResponseWriter, req *http.Request) {
		torrentapi.Recheck(w, req, torrentEngine)
	}).Methods("POST")
	r.HandleFunc("/torrents/{id}/select-files", func(w http.ResponseWriter, req *http.Request) {
		torrentapi.SelectFiles(w, req, torrentEngine)
	}).Methods("POST")
	r.HandleFunc("/torrents/{id}/peers", func(w http.ResponseWriter, req *http.Request) {
		torrentapi.Peers(w, req, torrentEngine)
	}).Methods("GET")

}
