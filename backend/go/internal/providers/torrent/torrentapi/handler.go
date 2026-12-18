// Package torrentapi expõe o motor de torrents (internal/providers/torrent/torrentengine) como
// rotas HTTP em /torrents: adicionar, listar, consultar status, pausar,
// retomar, rechecar, remover, escolher arquivos e ver peers. O main.go monta
// as rotas e passa o mesmo Engine; este pacote só traduz JSON e HTTP para as
// chamadas do motor. Quando o motor devolve erro, a mensagem dele vai no
// corpo {"error": "..."} com o status adequado (400 para pedido inválido,
// 404 para id desconhecido).
package torrentapi

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/providers/torrent/torrentengine"
)

// writeJSON responde com o status e o valor serializado em JSON; erros de
// escrita no corpo são ignorados porque a resposta já foi enviada.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError devolve {"error": msg} com o status indicado, formato que a
// interface usa para mostrar o motivo da falha nas rotas de torrents.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// addRequest é o corpo de POST /torrents: source é uma URL magnet: ou o
// caminho de um arquivo .torrent, destDir é a pasta onde salvar os arquivos
// baixados e torRequired exige que o Tor esteja ligado para começar (sem
// porta SOCKS configurada, o motor recusa em vez de vazar o IP).
type addRequest struct {
	Source      string `json:"source"`
	DestDir     string `json:"destDir"`
	TorRequired bool   `json:"torRequired"`
}

// Add atende POST /torrents: lê {source, destDir, torRequired} (400 JSON
// inválido se o corpo não decodificar), adiciona o torrent ao motor e devolve
// 200 com o status inicial. Erros do motor, como fonte vazia, .torrent
// ilegível, pasta inválida ou Tor exigido sem porta, viram 400 com a mensagem
// original.
func Add(w http.ResponseWriter, r *http.Request, e *torrentengine.Engine) {
	var req addRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	status, err := e.Add(req.Source, req.DestDir, req.TorRequired)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// List atende GET /torrents e devolve 200 com o status de todos os torrents
// do motor; sem nenhum torrent, devolve a lista vazia [].
func List(w http.ResponseWriter, r *http.Request, e *torrentengine.Engine) {
	writeJSON(w, http.StatusOK, e.List())
}

// Get atende GET /torrents/{id}: devolve 200 com o status atual do torrent ou
// 404 com {"error":"torrent não encontrado"} se o id não está no motor.
func Get(w http.ResponseWriter, r *http.Request, e *torrentengine.Engine) {
	id := mux.Vars(r)["id"]
	status, err := e.Get(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// Pause atende POST /torrents/{id}/pause: manda o motor parar de baixar o
// torrent sem removê-lo da lista (dá para retomar depois). Responde 204 ou
// 404 quando o id não existe.
func Pause(w http.ResponseWriter, r *http.Request, e *torrentengine.Engine) {
	id := mux.Vars(r)["id"]
	if err := e.Pause(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Resume atende POST /torrents/{id}/resume: libera o download de um torrent
// pausado e responde 204, ou 404 se o id não está no motor.
func Resume(w http.ResponseWriter, r *http.Request, e *torrentengine.Engine) {
	id := mux.Vars(r)["id"]
	if err := e.Resume(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Recheck atende POST /torrents/{id}/recheck: pede ao motor verificar os
// arquivos em disco em segundo plano e responde 204. Id desconhecido ou
// torrent que ainda não tem metadados viram 404 com a mensagem do motor.
func Recheck(w http.ResponseWriter, r *http.Request, e *torrentengine.Engine) {
	id := mux.Vars(r)["id"]
	if err := e.Recheck(id); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Remove atende DELETE /torrents/{id}: tira o torrent do motor e responde
// 204. Com ?deleteFiles=1 (ou true) apaga também a pasta de destino inteira
// do disco; sem o parâmetro os arquivos baixados ficam. Id inexistente vira
// 404.
func Remove(w http.ResponseWriter, r *http.Request, e *torrentengine.Engine) {
	id := mux.Vars(r)["id"]
	deleteFiles := r.URL.Query().Get("deleteFiles") == "1" || r.URL.Query().Get("deleteFiles") == "true"
	if err := e.Remove(id, deleteFiles); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// selectFilesRequest é o corpo de POST /torrents/{id}/select-files: indices
// são as posições dos arquivos do torrent (0, 2, 3...) que devem ser baixados;
// os arquivos não listados são desmarcados.
type selectFilesRequest struct {
	Indices []int `json:"indices"`
}

// SelectFiles atende POST /torrents/{id}/select-files: lê {indices} (400 JSON
// inválido se falhar), grava a escolha de arquivos no motor e responde 204.
// Id inexistente vira 404 com a mensagem do motor.
func SelectFiles(w http.ResponseWriter, r *http.Request, e *torrentengine.Engine) {
	id := mux.Vars(r)["id"]
	var req selectFilesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if err := e.SelectFiles(id, req.Indices); err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Peers atende GET /torrents/{id}/peers: devolve 200 com a lista de conexões
// (endereço, cliente, velocidades e progresso de cada peer). Sem peers ou sem
// metadados ainda, devolve [] em vez de null; id inexistente vira 404.
func Peers(w http.ResponseWriter, r *http.Request, e *torrentengine.Engine) {
	id := mux.Vars(r)["id"]
	peers, err := e.Peers(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if peers == nil {
		peers = []torrentengine.PeerStatus{}
	}
	writeJSON(w, http.StatusOK, peers)
}
