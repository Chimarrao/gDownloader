package sites

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"strings"
)

// MegaProvider reconhece e resolve links do Mega (mega.nz e mega.co.nz). O Mega cifra tudo no
// cliente: o link carrega a CHAVE depois do "#", o servidor só guarda bytes cifrados, e quem baixa
// precisa decifrar o nome (AES-CBC) e o conteúdo (AES-CTR) sozinho.
//
// Formatos de link aceitos:
//   - arquivo: https://mega.nz/file/<handle>#<chave>  e  https://mega.nz/#!<handle>!<chave>
//   - pasta:   https://mega.nz/folder/<handle>#<chave>  e  https://mega.nz/#F!<handle>!<chave>
//
// Os arquivos do pacote (mega_*.go) dividem o trabalho assim: mega.go tem o link e a criptografia,
// mega_api.go fala com a API, mega_folder.go monta a árvore da pasta e mega_plan.go entrega ao motor.
type MegaProvider struct{}

// MegaTarget é o que se extrai de um link: o handle (id público do nó), a chave de 16 ou 32
// bytes e se ele aponta para uma pasta.
type MegaTarget struct {
	Handle string
	Key    []byte
	Folder bool
}

// Matches diz se a URL é do Mega: só confere o host (como o Rust). O formato do link é validado
// em ParseTarget, para o /detect reconhecer o site mesmo num link torto.
func (p MegaProvider) Matches(rawURL string) bool {
	return megaMatches(rawURL)
}

// ParseTarget lê o handle e a chave do link. Devolve nil quando o link é do Mega mas não traz
// os dois (sem a chave não há como abrir nada). A chave termina no primeiro "&" ou "/": links
// novos de pasta podem vir como #CHAVE/file/<handle> para apontar um arquivo dentro dela.
func (p MegaProvider) ParseTarget(rawURL string) *MegaTarget {
	if !p.Matches(rawURL) {
		return nil
	}
	for _, shape := range megaShapes {
		if handle, key, ok := shape.find(rawURL); ok {
			return &MegaTarget{Handle: handle, Key: key, Folder: shape.folder}
		}
	}
	return nil
}

// megaShape descreve um formato de link: o marcador no texto, o tipo (arquivo/pasta) e se o
// formato é o novo (/file/<h>#<chave>) ou o antigo (#!<h>!<chave>).
type megaShape struct {
	marker string
	folder bool
	legacy bool
}

// megaShapes lista os quatro formatos. A pasta vem primeiro: "/folder/" também contém "#", e um
// link de pasta nunca pode ser tomado por arquivo.
var megaShapes = []megaShape{
	{marker: "/folder/", folder: true},
	{marker: "#F!", folder: true, legacy: true},
	{marker: "/file/"},
	{marker: "#!", legacy: true},
}

// find procura o formato no link e devolve handle e chave (com pelo menos 16 bytes).
func (s megaShape) find(rawURL string) (string, []byte, bool) {
	at := strings.Index(rawURL, s.marker)
	if at < 0 {
		return "", nil, false
	}
	rest := rawURL[at+len(s.marker):]
	var handle, key string
	if s.legacy {
		parts := strings.SplitN(rest, "!", 2)
		if len(parts) != 2 {
			return "", nil, false
		}
		handle, key = parts[0], parts[1]
	} else {
		parts := strings.SplitN(rest, "#", 2)
		if len(parts) != 2 {
			return "", nil, false
		}
		handle = strings.SplitN(strings.SplitN(parts[0], "/", 2)[0], "?", 2)[0]
		key = parts[1]
	}
	key = strings.SplitN(strings.SplitN(key, "&", 2)[0], "/", 2)[0]
	handle, keyBytes := strings.TrimSpace(handle), MegaBase64Decode(key)
	if handle == "" || len(keyBytes) < 16 {
		return "", nil, false
	}
	return handle, keyBytes, true
}

// MegaBase64Decode decodifica o base64 do Mega: troca o alfabeto URL-safe (- e _) pelo normal e
// completa o "=" que o Mega omite. Texto inválido devolve nil.
func MegaBase64Decode(input string) []byte {
	normalized := strings.NewReplacer("-", "+", "_", "/").Replace(strings.TrimSpace(input))
	for len(normalized)%4 != 0 {
		normalized += "="
	}
	decoded, err := base64.StdEncoding.DecodeString(normalized)
	if err != nil {
		return nil
	}
	return decoded
}

// MegaBase64Encode faz o caminho inverso: alfabeto URL-safe e sem o "=" do fim.
func MegaBase64Encode(data []byte) string {
	encoded := base64.StdEncoding.EncodeToString(data)
	return strings.NewReplacer("+", "-", "/", "_").Replace(strings.TrimRight(encoded, "="))
}

// MegaFileKey separa a chave de um ARQUIVO em chave AES e nonce do contador. A chave de arquivo
// tem 32 bytes: a AES é a XOR das duas metades, e o nonce são os bytes 16 a 24 (os 8 seguintes
// são o MAC, que não usamos). Chave curta vira a própria chave, com nonce zerado.
func MegaFileKey(key []byte) (aesKey, nonce [16]byte) {
	if len(key) < 32 {
		copy(aesKey[:], key)
		return aesKey, nonce
	}
	for i := 0; i < 16; i++ {
		aesKey[i] = key[i] ^ key[i+16]
	}
	copy(nonce[:8], key[16:24])
	return aesKey, nonce
}

// MegaDecryptNodeKey abre a chave de um nó de pasta: ela vem cifrada com a chave da pasta em
// AES-128-ECB (cada bloco de 16 bytes sozinho). Tamanho que não é múltiplo de 16 devolve nil.
func MegaDecryptNodeKey(sharedKey, encrypted []byte) []byte {
	if len(sharedKey) < 16 || len(encrypted) == 0 || len(encrypted)%16 != 0 {
		return nil
	}
	block, err := aes.NewCipher(sharedKey[:16])
	if err != nil {
		return nil
	}
	plain := make([]byte, len(encrypted))
	for offset := 0; offset < len(encrypted); offset += 16 {
		block.Decrypt(plain[offset:offset+16], encrypted[offset:offset+16])
	}
	return plain
}

// megaAttrKey devolve a chave que abre o nome de um nó. Arquivo (chave de 32 bytes) usa a XOR das
// metades; pasta usa os 16 bytes da própria chave. Chave pequena demais devolve nil.
func megaAttrKey(nodeKey []byte, isFile bool) []byte {
	if isFile && len(nodeKey) >= 32 {
		key := make([]byte, 16)
		for i := range key {
			key[i] = nodeKey[i] ^ nodeKey[i+16]
		}
		return key
	}
	if len(nodeKey) >= 16 {
		return nodeKey[:16]
	}
	return nil
}

// MegaDecryptName abre o atributo "at"/"a" de um nó (AES-128-CBC, IV zero, sem padding) e devolve
// o nome. O texto decifrado é "MEGA{"n":"nome"}" com zeros no fim; qualquer falha devolve "".
func MegaDecryptName(attrB64 string, attrKey []byte) string {
	encrypted := MegaBase64Decode(attrB64)
	if len(attrKey) < 16 || len(encrypted) == 0 || len(encrypted)%16 != 0 {
		return ""
	}
	block, err := aes.NewCipher(attrKey[:16])
	if err != nil {
		return ""
	}
	plain := make([]byte, len(encrypted))
	cipher.NewCBCDecrypter(block, make([]byte, 16)).CryptBlocks(plain, encrypted)
	if end := strings.IndexByte(string(plain), 0); end >= 0 {
		plain = plain[:end]
	}
	text := strings.TrimPrefix(string(plain), "MEGA")
	start := strings.IndexByte(text, '{')
	if start < 0 {
		return ""
	}
	var attrs struct {
		Name string `json:"n"`
	}
	if json.Unmarshal([]byte(text[start:]), &attrs) != nil {
		return ""
	}
	return attrs.Name
}

// MegaDecryptReader devolve a função que decifra o corpo de um download do Mega a partir de um
// ponto qualquer do arquivo. O conteúdo é AES-128-CTR com contador de 128 bits (big-endian): o
// byte N usa o bloco N/16, então dá para retomar ou baixar uma parte do meio com Range sem ler
// o começo. offset é a posição do primeiro byte de body dentro do arquivo.
func MegaDecryptReader(fileKey []byte) func(body io.Reader, offset uint64) io.Reader {
	aesKey, nonce := MegaFileKey(fileKey)
	return func(body io.Reader, offset uint64) io.Reader {
		block, err := aes.NewCipher(aesKey[:])
		if err != nil {
			return body
		}
		counter := nonce
		binary.BigEndian.PutUint64(counter[8:], offset/16)
		stream := cipher.NewCTR(block, counter[:])
		if skip := offset % 16; skip > 0 {
			stream.XORKeyStream(make([]byte, skip), make([]byte, skip))
		}
		return cipher.StreamReader{S: stream, R: body}
	}
}
