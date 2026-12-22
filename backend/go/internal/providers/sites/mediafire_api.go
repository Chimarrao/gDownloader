package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// mediaFireOrigin é o host da API de pasta. O teste passa o httptest; senão
// vale GDL_MEDIAFIRE_API. Sem os dois, a chamada vai para www.mediafire.com,
// que é o endereço fixo que o Rust usa em get_info e get_content.
func mediaFireOrigin(apiBase string) string {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(os.Getenv("GDL_MEDIAFIRE_API")), "/")
	}
	if base == "" {
		return "https://www.mediafire.com"
	}
	return base
}

// mediaFireClient evita nil no GET de metadado. O cliente do motor, quando
// existe, é o que chega: ele já carrega o proxy e o cancelamento.
func mediaFireClient(client *http.Client) *http.Client {
	if client != nil {
		return client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

// mediaFireGetJSON lê um objeto da API de pasta. Status 4xx/5xx não vira
// JSON vazio: a pasta deixaria de listar arquivo sem avisar o motivo.
func mediaFireGetJSON(ctx context.Context, client *http.Client, rawURL string) (map[string]interface{}, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("pasta do MediaFire respondeu %s", resp.Status)
	}
	var data map[string]interface{}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&data); err != nil {
		return nil, fmt.Errorf("ler resposta da pasta do MediaFire: %w", err)
	}
	return data, nil
}

// mediaFireContentList tira o arranjo response.folder_content.<chave>.
// A API manda files ou folders nesse objeto, e um chunk sem a chave é lista vazia.
func mediaFireContentList(data map[string]interface{}, key string) []map[string]interface{} {
	response, _ := data["response"].(map[string]interface{})
	content, _ := response["folder_content"].(map[string]interface{})
	raw, _ := content[key].([]interface{})
	out := make([]map[string]interface{}, 0, len(raw))
	for _, item := range raw {
		if row, ok := item.(map[string]interface{}); ok {
			out = append(out, row)
		}
	}
	return out
}

// mediaFireMoreChunks é o "yes" que a API põe quando ainda há outra página.
// Qualquer outro texto, ou a chave ausente, encerra a paginação.
func mediaFireMoreChunks(data map[string]interface{}) bool {
	response, _ := data["response"].(map[string]interface{})
	content, _ := response["folder_content"].(map[string]interface{})
	more, _ := content["more_chunks"].(string)
	return more == "yes"
}

func (p MediaFireProvider) fetchFolderInfo(ctx context.Context, client *http.Client, origin, folderKey string) (map[string]interface{}, error) {
	raw := fmt.Sprintf("%s/api/1.4/folder/get_info.php?folder_key=%s&response_format=json", origin, url.QueryEscape(folderKey))
	return mediaFireGetJSON(ctx, client, raw)
}

// fetchFolderChunk junta as páginas de files ou de folders. more_chunks "yes"
// pede o chunk seguinte; a primeira página já vem com chunk=1, como o Rust.
func (p MediaFireProvider) fetchFolderChunk(ctx context.Context, client *http.Client, origin, folderKey, kind string) ([]map[string]interface{}, error) {
	var all []map[string]interface{}
	for chunk := 1; ; chunk++ {
		raw := fmt.Sprintf("%s/api/1.4/folder/get_content.php?folder_key=%s&content_type=%s&response_format=json&chunk=%d",
			origin, url.QueryEscape(folderKey), kind, chunk)
		data, err := mediaFireGetJSON(ctx, client, raw)
		if err != nil {
			return nil, err
		}
		all = append(all, mediaFireContentList(data, kind)...)
		if !mediaFireMoreChunks(data) {
			return all, nil
		}
	}
}

func (p MediaFireProvider) fetchFolderFiles(ctx context.Context, client *http.Client, origin, folderKey string) ([]map[string]interface{}, error) {
	return p.fetchFolderChunk(ctx, client, origin, folderKey, "files")
}

func (p MediaFireProvider) fetchFolderSubfolders(ctx context.Context, client *http.Client, origin, folderKey string) ([]map[string]interface{}, error) {
	return p.fetchFolderChunk(ctx, client, origin, folderKey, "folders")
}

// resolveEffectiveFolderKey devolve a raiz, ou o fragmento se ele for folderkey
// de um filho direto na primeira página. Filho ausente continua na raiz. A
// conferência não pagina: o Rust também olha só a primeira resposta.
func (p MediaFireProvider) resolveEffectiveFolderKey(ctx context.Context, client *http.Client, rawURL, origin string) (string, error) {
	root := p.ExtractFolderKey(rawURL)
	if root == nil {
		return "", fmt.Errorf("URL de pasta do MediaFire inválida: %s", rawURL)
	}
	selected := p.ExtractSelectedSubfolderKey(rawURL)
	if selected == nil {
		return *root, nil
	}
	raw := fmt.Sprintf("%s/api/1.4/folder/get_content.php?folder_key=%s&content_type=folders&response_format=json", origin, url.QueryEscape(*root))
	data, err := mediaFireGetJSON(ctx, client, raw)
	if err != nil {
		return "", err
	}
	for _, folder := range mediaFireContentList(data, "folders") {
		if key, _ := folder["folderkey"].(string); key == *selected {
			return *selected, nil
		}
	}
	return *root, nil
}

// mediafireFileSize lê o campo size como texto. A API manda string; um número
// JSON solto não é o formato dela e conta como zero, igual ao parse do Rust.
func mediafireFileSize(file map[string]interface{}) uint64 {
	raw, _ := file["size"].(string)
	n, _ := strconv.ParseUint(raw, 10, 64)
	return n
}
