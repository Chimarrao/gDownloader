// Package transferitfake é um Transfer.it falso, SÓ para testes: fala a API do Mega no formato do
// Transfer.it (comandos xi, f e g com &x=<código>) e entrega arquivos cifrados com AES-CTR de
// verdade. Os testes do provider e do motor apontam para ele, e a decifragem é provada sem rede.
package transferitfake

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"gdownloader-go/internal/providers/sites"
)

// Handle é o código da transferência falsa.
const Handle = "TrAnSf3rXy"

// File é um arquivo da transferência: nome e conteúdo em claro.
type File struct {
	Name    string
	Content []byte
}

// Server é o Transfer.it falso. URL serve a API e os arquivos.
type Server struct {
	*httptest.Server
	Title string
	files []File
	keys  [][]byte
}

// New monta a transferência com os arquivos dados e sobe o servidor. As chaves são derivadas de
// forma fixa (o teste é repetível).
func New(t testing.TB, title string, files []File) *Server {
	t.Helper()
	s := &Server{Title: title, files: files}
	for index := range files {
		key := make([]byte, 32)
		for i := range key {
			key[i] = byte(index*37 + i*11 + 5)
		}
		s.keys = append(s.keys, key)
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// SourceURL é o link individual de um arquivo, como o provider devolve na lista.
func (s *Server) SourceURL(index int) string {
	return fmt.Sprintf("https://transfer.it/t/%s#n=%s", Handle, nodeHandle(index))
}

func nodeHandle(index int) string { return fmt.Sprintf("NODE%04d", index) }

// serve atende o protocolo do Mega (cs): xi (título e tamanho), f (lista de nós), g (endereço de um nó); /dl/<nó> entrega o conteúdo cifrado.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/dl/") {
		s.download(w, r)
		return
	}
	var commands []map[string]any
	if json.NewDecoder(r.Body).Decode(&commands) != nil || len(commands) == 0 {
		http.Error(w, "ruim", http.StatusBadRequest)
		return
	}
	var result any
	switch commands[0]["a"] {
	case "xi":
		result = map[string]any{"t": sites.MegaBase64Encode([]byte(s.Title)), "size": []int{0, len(s.files)}}
	case "f":
		result = map[string]any{"f": s.nodes()}
	case "g":
		result = s.fileReply(fmt.Sprint(commands[0]["n"]))
	default:
		result = -9
	}
	_ = json.NewEncoder(w).Encode([]any{result})
}

// nodes monta a lista de nós da transferência: a pasta raiz e um nó por arquivo, com nome e chave cifrados.
func (s *Server) nodes() []map[string]any {
	nodes := []map[string]any{{"t": 1, "h": "ROOT0001", "a": "x", "k": "x"}} // a pasta raiz: o provider a ignora
	for index, file := range s.files {
		nodes = append(nodes, map[string]any{
			"t": 0, "h": nodeHandle(index), "s": len(file.Content),
			"k": "OWNER:" + sites.MegaBase64Encode(s.keys[index]),
			"a": encryptAttr(s.keys[index], file.Name),
		})
	}
	return nodes
}

// fileReply responde ao pedido "g" de um nó: o endereço de download (/dl/<nó>) e o tamanho, ou -9 se o nó não existe.
func (s *Server) fileReply(handle string) any {
	for index, file := range s.files {
		if nodeHandle(index) == handle {
			return map[string]any{"g": s.URL + "/dl/" + handle, "s": len(file.Content)}
		}
	}
	return -9
}

// download entrega o conteúdo cifrado, com Range (o motor usa para retomar e dividir em partes).
func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	handle := strings.TrimPrefix(r.URL.Path, "/dl/")
	for index, file := range s.files {
		if nodeHandle(index) != handle {
			continue
		}
		http.ServeContent(w, r, handle, time.Time{}, bytes.NewReader(encrypt(s.keys[index], file.Content)))
		return
	}
	http.NotFound(w, r)
}

// xorHalves é a chave AES de um arquivo do Mega: a XOR das duas metades da chave de 32 bytes.
func xorHalves(key []byte) []byte {
	out := make([]byte, 16)
	for i := range out {
		out[i] = key[i] ^ key[i+16]
	}
	return out
}

// encryptAttr cifra o atributo do nó: "MEGA{"n":"nome"}" com zeros até fechar o bloco, AES-CBC com IV zero.
func encryptAttr(key []byte, name string) string {
	plain := []byte(`MEGA{"n":` + strconv.Quote(name) + `}`)
	for len(plain)%16 != 0 {
		plain = append(plain, 0)
	}
	block, _ := aes.NewCipher(xorHalves(key))
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, make([]byte, 16)).CryptBlocks(out, plain)
	return sites.MegaBase64Encode(out)
}

// encrypt cifra o conteúdo em AES-CTR: chave = XOR das metades, contador começa no nonce (bytes 16..24).
func encrypt(key, plain []byte) []byte {
	block, _ := aes.NewCipher(xorHalves(key))
	counter := make([]byte, 16)
	copy(counter[:8], key[16:24])
	binary.BigEndian.PutUint64(counter[8:], 0)
	out := make([]byte, len(plain))
	cipher.NewCTR(block, counter).XORKeyStream(out, plain)
	return out
}
