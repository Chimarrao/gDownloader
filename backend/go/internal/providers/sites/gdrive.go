package sites

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// GDriveProvider implementa as regras do Google Drive para arquivos e pastas públicas; o
// parser de HTML/JS da página de confirmação fica em gdrive_parse.go.

// GDriveProvider é o tipo que agrupa os métodos do Google Drive (vazia: o estado fica em cada chamada).
type GDriveProvider struct{}

// GDriveFolderMime é o MIME que o Google Drive usa para marcar uma pasta (não arquivo) na
// lista de filhos da pasta.
const GDriveFolderMime = "application/vnd.google-apps.folder"

// Matches aceita qualquer URL de drive.google.com; se é arquivo ou pasta quem decide é o
// caminho, lido por ExtractID e ExtractFolderID.
func (p GDriveProvider) Matches(rawURL string) bool {
	return HostMatches(rawURL, []string{"drive.google.com"})
}

// IsFolderURL diz se o link aponta para uma pasta, pelo trecho /drive/folders/ na URL.
func (p GDriveProvider) IsFolderURL(rawURL string) bool {
	return strings.Contains(rawURL, "/drive/folders/")
}

// ExtractFolderID pega o id da pasta no formato /drive/folders/<id>, cortando barra,
// query e fragmento; devolve nil se o trecho ou o id não existirem.
func (p GDriveProvider) ExtractFolderID(rawURL string) *string {
	pos := strings.Index(rawURL, "/drive/folders/")
	if pos < 0 {
		return nil
	}
	after := rawURL[pos+15:]
	parts := strings.Split(after, "/")
	id := strings.Split(parts[0], "?")[0]
	id = strings.Split(id, "#")[0]
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	return &id
}

// ExtractID obtém o id de arquivo pelos dois formatos de link do Drive: /file/d/<id> ou o
// parâmetro id=<id>; devolve nil quando nenhum deles aparece.
func (p GDriveProvider) ExtractID(rawURL string) *string {
	if pos := strings.Index(rawURL, "/file/d/"); pos >= 0 {
		after := rawURL[pos+8:]
		parts := strings.Split(after, "/")
		id := strings.Split(parts[0], "?")[0]
		if id != "" {
			return &id
		}
	}
	if pos := strings.Index(rawURL, "id="); pos >= 0 {
		after := rawURL[pos+3:]
		parts := strings.Split(after, "&")
		id := strings.Split(parts[0], "#")[0]
		if id != "" {
			return &id
		}
	}
	return nil
}

// DownloadURL monta o endereço /uc?export=download&id=<id>, que tenta entregar o arquivo ou
// a página de confirmação/vírus para arquivos grandes.
func (p GDriveProvider) DownloadURL(id string) string {
	return fmt.Sprintf("https://drive.google.com/uc?export=download&id=%s", id)
}

// ResolveDownloadURL faz o GET inicial e interpreta as duas respostas possíveis: binário
// (arquivo em tamanho normal) devolve o link com nome e tamanho do cabeçalho; HTML (página
// de confirmação) extrai nome, tamanho e a URL final com os campos ocultos do formulário.
func (p GDriveProvider) ResolveDownloadURL(client *http.Client, id string) (string, *string, uint64, error) {
	initialURL := p.DownloadURL(id)
	resp, err := client.Get(initialURL)
	if err != nil {
		return "", nil, 0, err
	}
	defer resp.Body.Close()
	if isBinaryResponse(resp) {
		var filename *string
		if cd := resp.Header.Get("Content-Disposition"); cd != "" {
			if pos := strings.Index(cd, "filename=\""); pos >= 0 {
				start := pos + 10
				end := strings.Index(cd[start:], "\"")
				if end >= 0 {
					f := cd[start : start+end]
					filename = &f
				}
			}
		}
		var size uint64
		if cl := resp.Header.Get("Content-Length"); cl != "" {
			fmt.Sscanf(cl, "%d", &size)
		}
		return initialURL, filename, size, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	html := string(body)
	filename, size := p.ExtractWarningPageMetadata(html, id)
	confirmURL := p.ExtractConfirmDownloadURL(html)
	if confirmURL == nil {
		return "", nil, 0, fmt.Errorf("Google Drive não expôs o link final de confirmação")
	}
	return *confirmURL, &filename, size, nil
}

// EnsureDownloadResponse confere se a resposta é o arquivo; quando vem uma página HTML,
// lê até 2 MiB e monta uma mensagem com o título ou os parágrafos de erro do Drive, usando
// RATE_LIMIT:86400 para cota pública e erro normal para o resto.
func (p GDriveProvider) EnsureDownloadResponse(resp *http.Response) (*http.Response, error) {
	if !isHTMLResponse(resp) {
		return resp, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	html := string(body)
	title := extractTitle(html, "Google Drive retornou uma página HTML")
	re := regexp.MustCompile(`(?is)<p[^>]*class="uc-(?:error|warning)-(?:caption|subcaption)"[^>]*>(.*?)</p>`)
	matches := re.FindAllStringSubmatch(html, -1)
	var messages []string
	for _, m := range matches {
		v := stripHTML(m[1])
		if strings.TrimSpace(v) != "" {
			messages = append(messages, v)
		}
	}
	message := title
	if len(messages) > 0 {
		message = strings.Join(messages, " ")
	}
	lower := strings.ToLower(message)
	if strings.Contains(lower, "too many users") || strings.Contains(lower, "quota exceeded") || strings.Contains(lower, "view or download this file at this time") {
		return nil, fmt.Errorf("RATE_LIMIT:86400:Google Drive atingiu a cota pública deste arquivo. O arquivo existe, mas o Google bloqueou downloads públicos temporariamente; vamos tentar novamente em até 24h.")
	}
	return nil, fmt.Errorf("Google Drive não liberou o arquivo: %s", message)
}

// ParseFolderChildrenFromIVD lê a lista da pasta sem prefixo de subpasta.
func (p GDriveProvider) ParseFolderChildrenFromIVD(ivd string) ([]map[string]interface{}, error) {
	return p.ParseFolderChildrenFromIVDWithPrefix(ivd, "")
}

// ParseFolderChildrenFromIVDWithPrefix interpreta o JSON _DRIVE_ivd de uma pasta.
// O Rust lê o id no índice 0, o nome no 2, o mime no 3 e o tamanho no 13; uma
// linha mais curta entra com tamanho 0. path junta o prefixo da subpasta.
// sourceUrl é o link que selected_children compara. Sem item válido, é erro.
func (p GDriveProvider) ParseFolderChildrenFromIVDWithPrefix(ivd, prefix string) ([]map[string]interface{}, error) {
	var value []interface{}
	if err := json.Unmarshal([]byte(ivd), &value); err != nil {
		return nil, err
	}
	if len(value) == 0 {
		return nil, fmt.Errorf("Google Drive não retornou a lista de arquivos da pasta")
	}
	entries, ok := value[0].([]interface{})
	if !ok {
		return nil, fmt.Errorf("Google Drive não retornou a lista de arquivos da pasta")
	}
	var out []map[string]interface{}
	for _, entry := range entries {
		arr, ok := entry.([]interface{})
		if !ok || len(arr) < 3 {
			continue
		}
		id, filename, mime, size := gdriveIVDFields(arr)
		if id == "" || filename == "" {
			continue
		}
		out = append(out, gdriveChildMap(id, filename, mime, size, prefix))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("Pasta do Google Drive vazia ou sem arquivos acessíveis")
	}
	return out, nil
}

// gdriveIVDFields lê os índices que o Rust usa. Mime e tamanho faltando viram
// vazio e zero; número negativo não é u64 no serde e aqui também zera.
func gdriveIVDFields(arr []interface{}) (id, filename, mime string, size uint64) {
	id, _ = arr[0].(string)
	filename, _ = arr[2].(string)
	if len(arr) > 3 {
		mime, _ = arr[3].(string)
	}
	if len(arr) > 13 {
		if v, ok := arr[13].(float64); ok && v >= 0 {
			size = uint64(v)
		}
	}
	return id, filename, mime, size
}

// gdriveChildMap monta o filho no formato que o parser antigo já devolvia.
// Pasta e arquivo ganham sourceUrl público, sem o host do teste.
func gdriveChildMap(id, filename, mime string, size uint64, prefix string) map[string]interface{} {
	isFolder := mime == GDriveFolderMime
	path := filename
	if prefix != "" {
		path = strings.Trim(prefix, "/") + "/" + filename
	}
	sourceURL := fmt.Sprintf("https://drive.google.com/file/d/%s/view", id)
	if isFolder {
		sourceURL = fmt.Sprintf("https://drive.google.com/drive/folders/%s", id)
	}
	return map[string]interface{}{
		"id": id, "filename": filename, "mimeType": mime, "size": size, "isFolder": isFolder, "path": path, "sourceUrl": sourceURL,
	}
}
