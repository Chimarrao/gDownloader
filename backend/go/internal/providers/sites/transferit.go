package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"gdownloader-go/internal/models"
)

// TransferItProvider baixa do Transfer.it (transfer.it/t/<código>), um serviço do Mega: a lista e
// o endereço de cada arquivo vêm da mesma API do Mega (num servidor próprio), e o conteúdo é
// cifrado com AES-CTR do mesmo jeito (a chave do arquivo vem na lista). A decifragem usa as
// funções do Mega (mega.go).
type TransferItProvider struct{}

// transferItDefaultAPI é a API do Transfer.it; GDL_TRANSFERIT_API aponta o e2e para um servidor local.
const transferItDefaultAPI = "https://bt7.api.mega.co.nz"

// TransferItFile é um arquivo da transferência. Key é a chave do Mega que decifra o conteúdo.
// SourceURL é o link individual que a interface devolve na seleção.
type TransferItFile struct {
	Handle    string
	Name      string
	Size      uint64
	SourceURL string
	Key       []byte
}

// TransferItListing é o conteúdo de uma transferência.
type TransferItListing struct {
	Handle string
	Title  string
	Files  []TransferItFile
}

// Matches aceita transfer.it/t/<código> com 8 ou mais caracteres.
func (p TransferItProvider) Matches(rawURL string) bool {
	return p.Handle(rawURL) != ""
}

// Handle é o código da transferência no link, ou "" se o link não tem um.
func (p TransferItProvider) Handle(rawURL string) string {
	if !HostMatches(rawURL, []string{"transfer.it", "www.transfer.it"}) {
		return ""
	}
	segments := PathSegments(rawURL)
	if len(segments) >= 2 && segments[0] == "t" && len(segments[1]) >= 8 {
		return segments[1]
	}
	return ""
}

// transferItAPI escolhe o servidor: override do teste, GDL_TRANSFERIT_API ou o real.
func transferItAPI(override string) string {
	return baseURL(override, "GDL_TRANSFERIT_API", transferItDefaultAPI)
}

// transferItCall faz um comando na API. handle vai em &x= (os comandos de lista e de download).
// Código negativo da API vira erro; o resultado é o JSON do comando.
func transferItCall(ctx context.Context, client *http.Client, apiBase, handle string, command map[string]any) (json.RawMessage, error) {
	endpoint := transferItAPI(apiBase) + "/cs?id=0&v=2"
	if handle != "" {
		endpoint += "&x=" + url.QueryEscape(handle)
	}
	result, err := megaPost(ctx, client, endpoint, command)
	if err != nil {
		if apiErr, ok := err.(*MegaAPIError); ok {
			return nil, fmt.Errorf("Transfer.it retornou erro %d", apiErr.Code)
		}
		return nil, err
	}
	return result, nil
}

// transferItTitle lê o título da transferência (comando xi); texto cifrado em base64 do Mega.
func transferItTitle(ctx context.Context, client *http.Client, apiBase, handle string) string {
	result, err := transferItCall(ctx, client, apiBase, "", map[string]any{"a": "xi", "xh": handle})
	if err != nil {
		return "transferit_" + handle
	}
	var reply struct {
		Title string `json:"t"`
	}
	if json.Unmarshal(result, &reply) == nil {
		if text := strings.TrimSpace(string(MegaBase64Decode(reply.Title))); text != "" {
			return text
		}
	}
	return "transferit_" + handle
}

// Listing lê a transferência: o título e os arquivos, com nome decifrado e chave. Nó sem chave ou
// com chave curta demais é ignorado (como no Rust).
func (p TransferItProvider) Listing(ctx context.Context, client *http.Client, rawURL, apiBase string) (TransferItListing, error) {
	handle := p.Handle(rawURL)
	if handle == "" {
		return TransferItListing{}, fmt.Errorf("URL do Transfer.it inválida: %s", rawURL)
	}
	title := transferItTitle(ctx, client, apiBase, handle)
	result, err := transferItCall(ctx, client, apiBase, handle, map[string]any{"a": "f", "c": 1, "r": 1})
	if err != nil {
		return TransferItListing{}, err
	}
	var reply struct {
		Nodes []struct {
			Type   int    `json:"t"`
			Handle string `json:"h"`
			Key    string `json:"k"`
			Attr   string `json:"a"`
			Size   uint64 `json:"s"`
		} `json:"f"`
	}
	if err := json.Unmarshal(result, &reply); err != nil || reply.Nodes == nil {
		return TransferItListing{}, fmt.Errorf("Transfer.it não retornou a lista de arquivos")
	}
	listing := TransferItListing{Handle: handle, Title: safeDiskName(title, "transferit_"+handle)}
	for _, node := range reply.Nodes {
		if node.Type != 0 || node.Handle == "" || node.Key == "" {
			continue
		}
		key := MegaBase64Decode(node.Key[strings.LastIndex(node.Key, ":")+1:])
		attrKey := megaAttrKey(key, true)
		if attrKey == nil {
			continue
		}
		name := MegaDecryptName(node.Attr, attrKey)
		if name == "" {
			name = title
		}
		listing.Files = append(listing.Files, TransferItFile{
			Handle: node.Handle, Name: safeDiskName(name, "transferit_"+node.Handle), Size: node.Size, Key: key,
			SourceURL: fmt.Sprintf("https://transfer.it/t/%s#n=%s", handle, node.Handle),
		})
	}
	if len(listing.Files) == 0 {
		return TransferItListing{}, fmt.Errorf("Transfer.it não retornou arquivos acessíveis")
	}
	return listing, nil
}

// DownloadURL pede o endereço temporário de um arquivo (comando g) e o tamanho que a API informa.
// O endereço expira: o motor pede de novo a cada tentativa.
func (p TransferItProvider) DownloadURL(ctx context.Context, client *http.Client, handle, fileHandle, apiBase string) (string, uint64, error) {
	result, err := transferItCall(ctx, client, apiBase, handle, map[string]any{"a": "g", "n": fileHandle, "pt": 1, "g": 1, "ssl": 1})
	if err != nil {
		return "", 0, err
	}
	var reply struct {
		URL  string `json:"g"`
		Size uint64 `json:"s"`
	}
	if json.Unmarshal(result, &reply) != nil || reply.URL == "" {
		return "", 0, fmt.Errorf("Transfer.it não retornou URL de download")
	}
	return reply.URL, reply.Size, nil
}

// FileInfo descreve o link: um arquivo só, ou a transferência como pasta com um filho por arquivo.
func (p TransferItProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	listing, err := p.Listing(ctx, client, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	if len(listing.Files) == 1 {
		return models.FileInfo{Filename: listing.Files[0].Name, Size: listing.Files[0].Size}, nil
	}
	var total uint64
	children := make([]models.FileChildInfo, 0, len(listing.Files))
	for _, file := range listing.Files {
		source, path := file.SourceURL, file.Name
		children = append(children, models.FileChildInfo{Filename: file.Name, Size: file.Size, Path: &path, SourceURL: &source})
		total += file.Size
	}
	return models.FileInfo{Filename: listing.Title, Size: total, IsFolder: true, Children: &children}, nil
}
