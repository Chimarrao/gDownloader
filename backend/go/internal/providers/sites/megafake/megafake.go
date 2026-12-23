// Package megafake é um Mega falso, SÓ para testes: sobe um servidor local que fala o mesmo
// protocolo da API do Mega (comandos "g" e "f") e entrega arquivos de verdade cifrados com AES. Os
// testes do provider e do motor apontam para ele, assim a descriptografia é provada sem tocar no
// site real nem gastar a cota de transferência.
package megafake

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// File é um arquivo do Mega falso: caminho relativo ("serie/ep1.mkv" cria a subpasta "serie") e o
// conteúdo em claro.
type File struct {
	Path    string
	Content []byte
}

// Server é o Mega falso. FolderURL é o link da pasta e FileURLs os links individuais, na ordem em
// que os arquivos foram passados a New.
type Server struct {
	*httptest.Server
	FolderURL string
	FileURLs  []string

	mu        sync.Mutex
	nodes     []map[string]any
	handles   []string
	keys      map[string][]byte // handle do arquivo → chave de 32 bytes
	cipher    map[string][]byte // handle do arquivo → conteúdo cifrado
	names     map[string]string
	folderKey []byte
	folderH   string

	// Falhas programáveis para os testes.
	QuotaOnDownload bool // comando g responde -17
	AgainFirst      int  // as primeiras N chamadas respondem -3
	ListError       int  // comando f responde este código (se diferente de 0)
	Calls           map[string]int
}

// New monta a pasta falsa com os arquivos dados e sobe o servidor. As chaves são derivadas de uma
// semente fixa: o teste é repetível.
func New(t testing.TB, files []File) *Server {
	t.Helper()
	s := build(files)
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Server.Close)
	return s
}

// build cria os nós, as chaves e o conteúdo cifrado, sem subir servidor nenhum. Dump usa isto.
func build(files []File) *Server {
	rng := rand.New(rand.NewSource(7))
	s := &Server{
		keys: map[string][]byte{}, cipher: map[string][]byte{}, names: map[string]string{},
		folderKey: randomBytes(rng, 16), folderH: "FOLDER01", Calls: map[string]int{},
	}
	s.addFolderNode("FOLDER01", "", "Pasta Teste", rng)
	dirs := map[string]string{"": "FOLDER01"}
	for index, file := range files {
		parent := s.ensureDirs(file.Path, dirs, rng)
		handle := fmt.Sprintf("FILE%04d", index)
		s.addFile(handle, parent, file, rng)
	}
	s.FolderURL = "https://mega.nz/folder/FOLDER01#" + b64(s.folderKey)
	for _, handle := range s.handles {
		s.FileURLs = append(s.FileURLs, "https://mega.nz/file/"+handle+"#"+b64(s.keys[handle]))
	}
	return s
}

// Fixture é o conteúdo do Mega falso em JSON puro: serve para outro programa (o e2e em Python, que
// não tem AES) responder à API sem recalcular nada.
type Fixture struct {
	FolderURL string                 `json:"folderUrl"`
	FileURLs  []string               `json:"fileUrls"`
	Nodes     []map[string]any       `json:"nodes"`
	Files     map[string]FixtureFile `json:"files"`
}

// FixtureFile descreve um arquivo: nome cifrado do link avulso (at), tamanho e bytes cifrados em base64.
type FixtureFile struct {
	At     string `json:"at"`
	Size   int    `json:"size"`
	Cipher string `json:"cipher"`
}

// Dump devolve o Mega falso como Fixture, sem subir servidor.
func Dump(files []File) Fixture {
	s := build(files)
	out := Fixture{FolderURL: s.FolderURL, FileURLs: s.FileURLs, Nodes: s.nodes, Files: map[string]FixtureFile{}}
	for _, handle := range s.handles {
		key := s.keys[handle]
		aesKey := make([]byte, 16)
		for i := range aesKey {
			aesKey[i] = key[i] ^ key[i+16]
		}
		out.Files[handle] = FixtureFile{
			At: encryptAttr(aesKey, s.names[handle]), Size: len(s.cipher[handle]),
			Cipher: base64Std(s.cipher[handle]),
		}
	}
	return out
}

// ensureDirs cria (uma vez) as subpastas do caminho e devolve o handle da pasta do arquivo.
func (s *Server) ensureDirs(path string, dirs map[string]string, rng *rand.Rand) string {
	parent, prefix := "FOLDER01", ""
	parts := strings.Split(path, "/")
	for _, part := range parts[:len(parts)-1] {
		prefix += part + "/"
		if existing, ok := dirs[prefix]; ok {
			parent = existing
			continue
		}
		handle := fmt.Sprintf("DIR%05d", len(dirs))
		s.addFolderNode(handle, parent, part, rng)
		dirs[prefix] = handle
		parent = handle
	}
	return parent
}

// addFolderNode acrescenta um nó de pasta: chave própria de 16 bytes cifrada com a da pasta.
func (s *Server) addFolderNode(handle, parent, name string, rng *rand.Rand) {
	key := randomBytes(rng, 16)
	s.nodes = append(s.nodes, map[string]any{
		"h": handle, "p": parent, "t": 1, "u": "OWNER",
		"k": "OWNER:" + b64(ecb(s.folderKey, key)), "a": encryptAttr(key, name),
	})
}

// addFile acrescenta um arquivo: chave de 32 bytes (AES xor, nonce, mac), nome cifrado em CBC e
// conteúdo cifrado em CTR.
func (s *Server) addFile(handle, parent string, file File, rng *rand.Rand) {
	aesKey, nonce, mac := randomBytes(rng, 16), randomBytes(rng, 8), randomBytes(rng, 8)
	key := make([]byte, 32)
	copy(key[16:24], nonce)
	copy(key[24:], mac)
	for i := 0; i < 8; i++ {
		key[i] = aesKey[i] ^ nonce[i]
		key[8+i] = aesKey[8+i] ^ mac[i]
	}
	name := file.Path[strings.LastIndex(file.Path, "/")+1:]
	s.keys[handle], s.names[handle] = key, name
	s.cipher[handle] = ctr(aesKey, nonce, file.Content)
	s.handles = append(s.handles, handle)
	s.nodes = append(s.nodes, map[string]any{
		"h": handle, "p": parent, "t": 0, "s": len(file.Content), "u": "OWNER",
		"k": "OWNER:" + b64(ecb(s.folderKey, key)), "a": encryptAttr(aesKey, name),
	})
}

// serve atende a API (POST /cs) e o "CDN" que entrega os bytes cifrados (GET /dl/<handle>).
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/cs":
		s.api(w, r)
	case strings.HasPrefix(r.URL.Path, "/dl/"):
		s.download(w, r, strings.TrimPrefix(r.URL.Path, "/dl/"))
	default:
		http.NotFound(w, r)
	}
}

// api responde aos comandos. Respostas de erro seguem o formato real: uma lista com o código.
func (s *Server) api(w http.ResponseWriter, r *http.Request) {
	var commands []map[string]any
	body, _ := io.ReadAll(r.Body)
	if json.Unmarshal(body, &commands) != nil || len(commands) == 0 {
		http.Error(w, "ruim", http.StatusBadRequest)
		return
	}
	command := commands[0]
	action, _ := command["a"].(string)
	s.mu.Lock()
	s.Calls[action]++
	if s.AgainFirst > 0 {
		s.AgainFirst--
		s.mu.Unlock()
		_, _ = w.Write([]byte("[-3]"))
		return
	}
	s.mu.Unlock()
	if action == "f" {
		s.reply(w, s.listing())
		return
	}
	s.reply(w, s.fileReply(command))
}

// listing devolve os nós da pasta, ou o código de erro programado.
func (s *Server) listing() any {
	if s.ListError != 0 {
		return s.ListError
	}
	return map[string]any{"f": s.nodes}
}

// fileReply responde ao comando "g" (arquivo avulso por "p" ou arquivo da pasta por "n").
func (s *Server) fileReply(command map[string]any) any {
	wantsURL := command["g"] != nil
	if s.QuotaOnDownload && wantsURL {
		return -17
	}
	handle, _ := command["p"].(string)
	if handle == "" {
		handle, _ = command["n"].(string)
	}
	content, ok := s.cipher[handle]
	if !ok {
		return -9
	}
	reply := map[string]any{"s": len(content)}
	if wantsURL {
		reply["g"] = s.URL + "/dl/" + handle
	}
	if _, single := command["p"]; single {
		key := s.keys[handle]
		aesKey := make([]byte, 16)
		for i := range aesKey {
			aesKey[i] = key[i] ^ key[i+16]
		}
		reply["at"] = encryptAttr(aesKey, s.names[handle])
	}
	return reply
}

// reply escreve [resultado] em JSON.
func (s *Server) reply(w http.ResponseWriter, result any) {
	_ = json.NewEncoder(w).Encode([]any{result})
}

// download entrega os bytes cifrados, com suporte a Range (o motor usa para retomar e para partes).
func (s *Server) download(w http.ResponseWriter, r *http.Request, handle string) {
	content, ok := s.cipher[handle]
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	s.Calls["download"]++
	s.mu.Unlock()
	w.Header().Set("Accept-Ranges", "bytes")
	if header := r.Header.Get("Range"); strings.HasPrefix(header, "bytes=") {
		start, end := parseRange(strings.TrimPrefix(header, "bytes="), len(content))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(content)))
		w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		if r.Method != http.MethodHead {
			_, _ = w.Write(content[start : end+1])
		}
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	if r.Method != http.MethodHead {
		_, _ = w.Write(content)
	}
}

// parseRange lê "a-b" ou "a-" e limita ao tamanho do conteúdo.
func parseRange(spec string, size int) (int, int) {
	from, to, _ := strings.Cut(spec, "-")
	start, _ := strconv.Atoi(from)
	end := size - 1
	if value, err := strconv.Atoi(to); err == nil && value < size {
		end = value
	}
	return start, end
}
