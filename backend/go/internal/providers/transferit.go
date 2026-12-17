package providers

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Portado de backend/src/providers/transferit.rs — Transfer.it (Mega API wrapper with AES-CTR decrypt)
// Note: crypto parts use standard library; helper decrypt is simplified stub for host matching + metadata.

const transferItAPI = "https://bt7.api.mega.co.nz/cs?id=0&v=2"

// TransferItProvider implementa as regras do Transfer.it, que usa a mesma API do Mega
// (bt7.api.mega.co.nz) com handles base64url e texto cifrado.
type TransferItProvider struct{}

// TransferItFile descreve um arquivo da transferência: handle, nome sanitizado, tamanho,
// URL de origem e a chave binária decodificada do campo k.
type TransferItFile struct {
	Handle    string `json:"handle"`
	Name      string `json:"name"`
	Size      uint64 `json:"size"`
	SourceURL string `json:"sourceUrl"`
	KeyBytes  []byte `json:"-"`
}

// TransferItListing é o resultado de Listing: handle da transferência, título e a lista de
// arquivos que ela contém.
type TransferItListing struct {
	Handle string           `json:"handle"`
	Title  string           `json:"title"`
	Files  []TransferItFile `json:"files"`
}

// TransferItDownloadMeta traz o link temporário de download que a API devolve e o tamanho
// informado pelo servidor.
type TransferItDownloadMeta struct {
	URL  string `json:"url"`
	Size uint64 `json:"size"`
}

// Matches aceita só links transfer.it/t/<handle> com handle de 8 ou mais caracteres, o
// mesmo formato que ExtractTransferHandle entende.
func (p TransferItProvider) Matches(rawURL string) bool {
	return p.ExtractTransferHandle(rawURL) != nil
}

// ExtractTransferHandle devolve o segundo segmento de transfer.it/t/<handle> quando ele tem
// pelo menos 8 caracteres; qualquer outro formato ou domínio devolve nil.
func (p TransferItProvider) ExtractTransferHandle(rawURL string) *string {
	if !HostMatches(rawURL, []string{"transfer.it", "www.transfer.it"}) {
		return nil
	}
	segs := PathSegments(rawURL)
	if len(segs) >= 2 && segs[0] == "t" && len(segs[1]) >= 8 {
		v := segs[1]
		return &v
	}
	return nil
}

// transferItDecodeBase64 converte base64url (troca - por + e _ por /, completa o padding)
// e decodifica com StdEncoding; conteúdo inválido devolve slice vazio.
func transferItDecodeBase64(value string) []byte {
	s := strings.ReplaceAll(value, "-", "+")
	s = strings.ReplaceAll(s, "_", "/")
	if m := len(s) % 4; m != 0 {
		s += strings.Repeat("=", 4-m)
	}
	b, _ := base64.StdEncoding.DecodeString(s)
	return b
}

// DecodeTransferText decodifica o texto base64url (título ou nome vindos da API), faz
// TrimSpace e devolve nil quando o resultado é vazio.
func (p TransferItProvider) DecodeTransferText(value string) *string {
	decoded := transferItDecodeBase64(value)
	if decoded == nil {
		return nil
	}
	text := strings.TrimSpace(string(decoded))
	if text == "" {
		return nil
	}
	return &text
}

// APIRequest envia um comando JSON como item de lista para a API do Mega/Transfer.it e
// devolve o objeto da resposta; erro numérico no primeiro elemento do array vira mensagem
// com o código.
func (p TransferItProvider) APIRequest(client *http.Client, query *string, payload interface{}) (map[string]interface{}, error) {
	urlStr := transferItAPI
	if query != nil && *query != "" {
		urlStr = fmt.Sprintf("%s&%s", transferItAPI, *query)
	}
	body, _ := json.Marshal([]interface{}{payload})
	req, _ := http.NewRequest("POST", urlStr, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Falha ao consultar a API pública do Transfer.it: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var result []interface{}
	if err := json.Unmarshal(b, &result); err != nil {
		return nil, fmt.Errorf("Falha ao parsear resposta pública do Transfer.it: %w", err)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("Transfer.it resposta vazia")
	}
	if code, ok := result[0].(float64); ok {
		return nil, fmt.Errorf("Transfer.it retornou erro %v", code)
	}
	if m, ok := result[0].(map[string]interface{}); ok {
		return m, nil
	}
	return nil, fmt.Errorf("Transfer.it resposta inesperada")
}

// TransferInfo consulta a transferência (ação xi) e devolve o título decodificado, o
// tamanho total e a quantidade de arquivos informados pela API.
func (p TransferItProvider) TransferInfo(client *http.Client, handle string) (string, uint64, uint64, error) {
	result, err := p.APIRequest(client, nil, map[string]interface{}{"a": "xi", "xh": handle})
	if err != nil {
		return "", 0, 0, err
	}
	title := fmt.Sprintf("transferit_%s", handle)
	if t, ok := result["t"].(string); ok {
		if decoded := p.DecodeTransferText(t); decoded != nil {
			title = *decoded
		}
	}
	var size uint64
	var fileCount uint64
	if arr, ok := result["size"].([]interface{}); ok {
		if len(arr) > 0 {
			if v, ok := arr[0].(float64); ok {
				size = uint64(v)
			}
		}
		if len(arr) > 1 {
			if v, ok := arr[1].(float64); ok {
				fileCount = uint64(v)
			}
		}
	}
	return title, size, fileCount, nil
}

// Listing consulta o título da transferência e depois a lista de nós (ação f), devolvendo o
// TransferItListing com os arquivos encontrados; sem nós ou sem arquivos válidos vira erro.
func (p TransferItProvider) Listing(client *http.Client, handle string) (*TransferItListing, error) {
	title, _, _, err := p.TransferInfo(client, handle)
	if err != nil {
		return nil, err
	}
	query := fmt.Sprintf("x=%s", handle)
	result, err := p.APIRequest(client, &query, map[string]interface{}{"a": "f", "c": 1, "r": 1})
	if err != nil {
		return nil, err
	}
	nodes, ok := result["f"].([]interface{})
	if !ok {
		return nil, fmt.Errorf("Transfer.it não retornou a lista de arquivos")
	}
	files := transferFilesFromNodes(nodes, handle, title)
	if len(files) == 0 {
		return nil, fmt.Errorf("Transfer.it não retornou arquivos acessíveis")
	}
	return &TransferItListing{
		Handle: handle,
		Title:  SanitizeFilename(title, fmt.Sprintf("transferit_%s", handle)),
		Files:  files,
	}, nil
}

// transferFilesFromNodes converte os nós da resposta "f", mantendo só arquivos (t=0) com
// handle e chave; o nome ainda não é decifrado pelo AES-CTR, então usa o handle quando há
// atributo de nome e o título da transferência caso contrário.
func transferFilesFromNodes(nodes []interface{}, handle, title string) []TransferItFile {
	var files []TransferItFile
	for _, nodeRaw := range nodes {
		node, ok := nodeRaw.(map[string]interface{})
		if !ok {
			continue
		}
		if t, ok := node["t"].(float64); !ok || t != 0 {
			continue
		}
		handleStr, _ := node["h"].(string)
		keyField, _ := node["k"].(string)
		if handleStr == "" || keyField == "" {
			continue
		}
		parts := strings.Split(keyField, ":")
		keyBytes := transferItDecodeBase64(parts[len(parts)-1])
		name := title
		if attr, ok := node["a"].(string); ok && attr != "" {
			name = handleStr
		}
		safeName := SanitizeFilename(name, fmt.Sprintf("transferit_%s", handleStr))
		sourceURL := fmt.Sprintf("https://transfer.it/t/%s#n=%s", handle, handleStr)
		var size uint64
		if s, ok := node["s"].(float64); ok {
			size = uint64(s)
		}
		files = append(files, TransferItFile{
			Handle:    handleStr,
			Name:      safeName,
			Size:      size,
			SourceURL: sourceURL,
			KeyBytes:  keyBytes,
		})
	}
	return files
}

// DownloadMeta pede à API o link temporário (ação g) do arquivo fileHandle dentro da
// transferência, junto com o tamanho informado; sem URL devolve erro.
func (p TransferItProvider) DownloadMeta(client *http.Client, transferHandle, fileHandle string) (*TransferItDownloadMeta, error) {
	query := fmt.Sprintf("x=%s", transferHandle)
	result, err := p.APIRequest(client, &query, map[string]interface{}{"a": "g", "n": fileHandle, "pt": 1, "g": 1, "ssl": 1})
	if err != nil {
		return nil, err
	}
	urlStr, _ := result["g"].(string)
	if urlStr == "" {
		return nil, fmt.Errorf("Transfer.it não retornou URL de download")
	}
	var size uint64
	if s, ok := result["s"].(float64); ok {
		size = uint64(s)
	}
	return &TransferItDownloadMeta{URL: urlStr, Size: size}, nil
}

// FetchFileInfo valida a URL pelo handle e delega a Listing para obter título e arquivos;
// URL fora do formato transfer.it/t/<handle> vira erro.
func (p TransferItProvider) FetchFileInfo(client *http.Client, rawURL string) (*TransferItListing, error) {
	handle := p.ExtractTransferHandle(rawURL)
	if handle == nil {
		return nil, fmt.Errorf("URL do Transfer.it inválida: %s", rawURL)
	}
	return p.Listing(client, *handle)
}
