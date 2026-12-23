// Package teraboxfake é o helper do Electron e o servidor de arquivos do TeraBox, FALSOS e só para
// testes. O helper fala o mesmo protocolo que o Go usa de verdade (ações terabox_file_info,
// terabox_prepare_file e terabox_release_file) e o servidor de arquivos exige o cookie da sessão
// e responde com um redirect, como o d.terabox.com. Assim os testes provam a listagem, o download
// com Range e a limpeza das cópias na conta sem tocar no site nem na conta de ninguém.
package teraboxfake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// shares numera os compartilhamentos falsos: o provider guarda a listagem de cada link por alguns
// minutos, então testes diferentes precisam de links diferentes.
var shares atomic.Int64

// Token é o token do helper que o servidor falso exige em toda chamada.
const Token = "token-de-teste"

// Cookie é a sessão que o servidor de arquivos exige no primeiro endereço (o redirect não exige).
const Cookie = "ndus=sessao-falsa"

// File é um arquivo do compartilhamento falso. Path pode ter subpastas ("Medio/a.rar").
type File struct {
	Path    string
	Content []byte
}

// Server junta o helper falso (Server) e o servidor de arquivos (Files). ShareURL é o link
// colado pelo usuário e FileURLs os links individuais, na ordem de New.
type Server struct {
	*httptest.Server
	Files    *httptest.Server
	ShareURL string
	FileURLs []string

	files  []File
	single bool
	surl   string

	// queue faz o helper atender uma ação por vez, como o real (uma janela só): a liberação de um
	// lease pedida durante um preparo espera o preparo terminar.
	queue sync.Mutex

	sync.Mutex                // protege os contadores abaixo
	Prepared   int            // arquivos preparados (salvos na conta, no helper real)
	Released   int            // cópias liberadas (apagadas da conta)
	Listed     int            // vezes que o helper listou o link
	Leases     map[string]int // lease → quantos arquivos foram preparados com ele

	// Falhas programáveis.
	PrepareError string          // terabox_prepare_file responde HTTP 500 com este texto
	Deny         map[string]bool // caminho do arquivo → o servidor de arquivos responde 403
	PrepareDelay time.Duration   // atraso antes de preparar (testes de cancelamento)
}

// New sobe o helper e o servidor de arquivos falsos. Com um só arquivo e single=true o link é de
// arquivo único; senão é uma pasta compartilhada.
func New(t testing.TB, files []File, single bool) *Server {
	t.Helper()
	s := &Server{files: files, single: single, Leases: map[string]int{}, Deny: map[string]bool{}}
	s.Files = httptest.NewServer(http.HandlerFunc(s.serveFiles))
	s.Server = httptest.NewServer(http.HandlerFunc(s.serveHelper))
	t.Cleanup(s.Files.Close)
	t.Cleanup(s.Server.Close)
	s.surl = fmt.Sprintf("FAKE%d", shares.Add(1))
	s.ShareURL = "https://www.terabox.com/portuguese/sharing/link?surl=" + s.surl
	for _, file := range files {
		s.FileURLs = append(s.FileURLs, s.childURL(file))
	}
	return s
}

// Env aponta o Go para este helper (porta e token), como o Electron faz ao subir o backend.
func (s *Server) Env(t testing.TB) {
	t.Helper()
	parsed, _ := url.Parse(s.Server.URL)
	t.Setenv("TERABOX_PROXY_PORT", parsed.Port())
	t.Setenv("GDOWNLOADER_HELPER_TOKEN", Token)
}

// Counts devolve (preparados, liberados) sem corrida com as requisições em andamento.
func (s *Server) Counts() (int, int) {
	s.Lock()
	defer s.Unlock()
	return s.Prepared, s.Released
}

// childURL é o link individual de um arquivo, no mesmo formato que o helper real devolve.
func (s *Server) childURL(file File) string {
	query := url.Values{"surl": {s.surl}}
	if dir := path.Dir(file.Path); dir != "." {
		query.Set("path", "/Compartilhado/"+dir)
	} else {
		query.Set("path", "/Compartilhado")
	}
	query.Set("gdl_file", path.Base(file.Path))
	return "https://www.terabox.com/portuguese/sharing/link?" + query.Encode()
}

// serveHelper recebe as ações do Go (como o servidor local do Electron): confere o token e atende
// uma ação por vez.
func (s *Server) serveHelper(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-GDownloader-Token") != Token {
		http.Error(w, `{"error":"token inválido"}`, http.StatusUnauthorized)
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.queue.Lock()
	defer s.queue.Unlock()
	switch body["action"] {
	case "terabox_file_info":
		s.Lock()
		s.Listed++
		s.Unlock()
		writeJSON(w, s.listing())
	case "terabox_prepare_file":
		s.prepare(w, fmt.Sprint(body["url"]), fmt.Sprint(body["lease"]))
	case "terabox_release_file":
		s.release(w, fmt.Sprint(body["lease"]))
	default:
		http.Error(w, `{"error":"Error: Ação do proxy TeraBox não suportada."}`, http.StatusInternalServerError)
	}
}

// listing é a resposta de terabox_file_info, com os mesmos nomes de campo do helper real.
func (s *Server) listing() map[string]any {
	if s.single {
		return map[string]any{"filename": path.Base(s.files[0].Path), "size": len(s.files[0].Content), "is_folder": false}
	}
	children := make([]map[string]any, 0, len(s.files))
	total := 0
	for index, file := range s.files {
		total += len(file.Content)
		children = append(children, map[string]any{
			"filename": path.Base(file.Path), "size": len(file.Content), "isFolder": false,
			"path": file.Path, "sourceUrl": s.FileURLs[index],
		})
	}
	return map[string]any{"filename": "Compartilhado", "size": total, "is_folder": true, "children": children}
}

// prepare conta o arquivo como salvo na conta e devolve o endereço, os cabeçalhos da sessão, o
// tamanho e o fs_id, ou o erro programado em PrepareError.
func (s *Server) prepare(w http.ResponseWriter, source, lease string) {
	if s.PrepareDelay > 0 {
		time.Sleep(s.PrepareDelay)
	}
	if s.PrepareError != "" {
		writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"error": "Error: " + s.PrepareError})
		return
	}
	index := s.find(source)
	if index < 0 {
		writeJSONStatus(w, http.StatusInternalServerError, map[string]any{"error": "Error: arquivo não está mais no compartilhamento"})
		return
	}
	s.Lock()
	s.Prepared++
	s.Leases[lease]++
	s.Unlock()
	file := s.files[index]
	writeJSON(w, map[string]any{
		"url":      s.Files.URL + "/file/" + strconv.Itoa(index),
		"headers":  map[string]string{"Cookie": Cookie, "User-Agent": "UA-de-teste"},
		"size":     len(file.Content),
		"filename": path.Base(file.Path),
		"fsId":     "fs" + strconv.Itoa(index),
		"owned":    true,
	})
}

// find acha o arquivo pelo link individual; em link de arquivo único vale o único arquivo.
func (s *Server) find(source string) int {
	if s.single {
		return 0
	}
	for index, link := range s.FileURLs {
		if link == source {
			return index
		}
	}
	return -1
}

// release apaga as cópias do lease (idempotente: um lease já liberado devolve 0).
func (s *Server) release(w http.ResponseWriter, lease string) {
	s.Lock()
	released := s.Leases[lease]
	delete(s.Leases, lease)
	s.Released += released
	s.Unlock()
	writeJSON(w, map[string]any{"released": released})
}

// serveFiles imita o d.terabox.com: /file/N pede o cookie da conta e responde 302 para /data/N
// (o d-xx.terabox.com, que não pede cookie); /data/N entrega o conteúdo com suporte a Range.
func (s *Server) serveFiles(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasPrefix(r.URL.Path, "/file/"):
		index, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/file/"))
		if r.Header.Get("Cookie") != Cookie || index >= len(s.files) || s.Deny[s.files[index].Path] {
			http.Error(w, `{"error_code":31045,"error_msg":"permission deny"}`, http.StatusForbidden)
			return
		}
		http.Redirect(w, r, "/data/"+strconv.Itoa(index)+"?sign=abc", http.StatusFound)
	case strings.HasPrefix(r.URL.Path, "/data/"):
		index, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/data/"))
		if index >= len(s.files) {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, path.Base(s.files[index].Path), time.Time{}, strings.NewReader(string(s.files[index].Content)))
	default:
		http.NotFound(w, r)
	}
}

func writeJSON(w http.ResponseWriter, value any) { writeJSONStatus(w, http.StatusOK, value) }

func writeJSONStatus(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
