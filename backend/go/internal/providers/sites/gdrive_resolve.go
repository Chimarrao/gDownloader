package sites

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// GDriveFile é um arquivo que a fila grava. Name é o nome no disco (a segunda
// cópia do mesmo caminho vira "nome (2).ext", como unique_child_path). RelPath
// é o caminho relativo com subpastas, o que o Rust junta ao destino; não passe
// por SanitizeFilename, senão a barra vira underscore. PageURL é o link estável
// que selected_children compara. FetchURL só vem preenchido no arquivo único:
// na pasta o Rust pede o link na hora de baixar (PlanDownload com PageURL e o
// mesmo apiBase), porque a confirmação de arquivo grande expira.
type GDriveFile struct {
	Name     string
	RelPath  string
	Size     uint64
	Mime     string
	PageURL  string
	FetchURL string
}

// GDriveResolved é o que a fila precisa sem ler HTML. Folder falso é um
// arquivo só, com FetchURL já resolvido. Folder verdadeiro grava Files dentro
// de uma pasta chamada Title (o <title> sanitizado). Files só traz arquivos:
// subpasta entra no RelPath, não como item.
type GDriveResolved struct {
	Title  string
	Folder bool
	Files  []GDriveFile
}

type gdrivePending struct {
	id, prefix, html string
}

// Resolve prepara o download de um arquivo ou de uma pasta pública.
// apiBase vazio usa drive.google.com; preenchido, o servidor de teste, e
// nenhum GET sai desse host. Arquivo único devolve o mesmo plano de
// PlanDownload, inclusive a confirmação de arquivo grande. Pasta devolve a
// lista recursiva (o Rust desce em subpastas e não reentra numa já vista).
// Erros literais: URL de pasta inválida, metadados ausentes, lista ilegível,
// pasta vazia, subpasta sem URL ou com URL inválida, e os de PlanDownload.
func (p GDriveProvider) Resolve(ctx context.Context, client *http.Client, rawURL, apiBase string) (GDriveResolved, error) {
	if !p.IsFolderURL(rawURL) {
		return p.resolveGDriveFile(ctx, client, rawURL, apiBase)
	}
	id := p.ExtractFolderID(rawURL)
	if id == nil || *id == "" {
		return GDriveResolved{}, fmt.Errorf("URL de pasta do Google Drive inválida: %s", rawURL)
	}
	html, err := p.readDrivePage(ctx, client, p.folderPage(*id, apiBase))
	if err != nil {
		return GDriveResolved{}, err
	}
	files, err := p.collectGDriveFiles(ctx, client, *id, html, apiBase)
	if err != nil {
		return GDriveResolved{}, err
	}
	title := SanitizeFilename(extractTitle(html, "gdrive_"+*id), "gdrive_"+*id)
	return GDriveResolved{Title: title, Folder: true, Files: files}, nil
}

// resolveGDriveFile usa o mesmo plano do arquivo único. A pageURL canônica
// é o link que a seleção compara, mesmo quando o usuário colou /uc?id=.
func (p GDriveProvider) resolveGDriveFile(ctx context.Context, client *http.Client, rawURL, apiBase string) (GDriveResolved, error) {
	name, size, fetchURL, err := p.PlanDownload(ctx, client, rawURL, apiBase)
	if err != nil {
		return GDriveResolved{}, err
	}
	page := rawURL
	if id := p.ExtractID(rawURL); id != nil && *id != "" {
		page = "https://drive.google.com/file/d/" + *id + "/view"
	}
	file := GDriveFile{Name: name, RelPath: name, Size: size, PageURL: page, FetchURL: fetchURL}
	return GDriveResolved{Title: name, Files: []GDriveFile{file}}, nil
}

// FilterSelected aplica selected_children. A comparação é PageURL, o mesmo
// texto do HashSet do Rust (https://drive.google.com/file/d/<id>/view).
// Lista vazia devolve todos os arquivos. Se nenhuma marca bater, o erro é o
// da coleta, não o de pasta vazia.
func (p GDriveProvider) FilterSelected(files []GDriveFile, selected []string) ([]GDriveFile, error) {
	if len(selected) == 0 {
		return files, nil
	}
	want := make(map[string]struct{}, len(selected))
	for _, page := range selected {
		want[page] = struct{}{}
	}
	kept := make([]GDriveFile, 0, len(selected))
	for _, file := range files {
		if _, ok := want[file.PageURL]; ok && file.PageURL != "" {
			kept = append(kept, file)
		}
	}
	if len(kept) == 0 {
		return nil, fmt.Errorf("Itens selecionados não encontrados na pasta do Google Drive")
	}
	return kept, nil
}

// collectGDriveFiles percorre a pasta em pilha, como o Rust: o último filho
// pasta é o próximo a abrir. visited impede laço quando uma subpasta aponta
// para um id já lido. Subpasta vazia aborta a lista inteira (o parse do Rust
// devolve erro e o ? não continua).
func (p GDriveProvider) collectGDriveFiles(ctx context.Context, client *http.Client, rootID, rootHTML, apiBase string) ([]GDriveFile, error) {
	pending := []gdrivePending{{id: rootID, html: rootHTML}}
	visited := map[string]bool{}
	seen := map[string]int{}
	var files []GDriveFile
	for len(pending) > 0 {
		last := len(pending) - 1
		item := pending[last]
		pending = pending[:last]
		if visited[item.id] {
			continue
		}
		visited[item.id] = true
		html, err := p.gdriveFolderHTML(ctx, client, item, apiBase)
		if err != nil {
			return nil, err
		}
		ivd := p.ExtractDriveIVD(html)
		if ivd == nil {
			return nil, fmt.Errorf("Google Drive não retornou metadados da pasta pública")
		}
		children, err := p.ParseFolderChildrenFromIVDWithPrefix(*ivd, item.prefix)
		if err != nil {
			return nil, err
		}
		pending, files, err = p.appendGDriveChildren(children, pending, files, seen)
		if err != nil {
			return nil, err
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("Pasta do Google Drive vazia ou sem arquivos acessíveis")
	}
	return files, nil
}

// gdriveFolderHTML devolve o HTML que a pilha já trouxe. Subpasta não vem
// com HTML: aí a página é pedida de novo, no mesmo apiBase.
func (p GDriveProvider) gdriveFolderHTML(ctx context.Context, client *http.Client, item gdrivePending, apiBase string) (string, error) {
	if item.html != "" {
		return item.html, nil
	}
	return p.readDrivePage(ctx, client, p.folderPage(item.id, apiBase))
}

// appendGDriveChildren separa arquivo de subpasta. Arquivo entra na lista
// com caminho único. Subpasta vai para o fim da pilha, para ser a próxima.
func (p GDriveProvider) appendGDriveChildren(children []map[string]interface{}, pending []gdrivePending, files []GDriveFile, seen map[string]int) ([]gdrivePending, []GDriveFile, error) {
	for _, child := range children {
		folder, _ := child["isFolder"].(bool)
		if !folder {
			files = append(files, gdriveDiskFile(child, seen))
			continue
		}
		source, _ := child["sourceUrl"].(string)
		if source == "" {
			return nil, nil, fmt.Errorf("Subpasta do Google Drive sem URL")
		}
		id := p.ExtractFolderID(source)
		if id == nil || *id == "" {
			return nil, nil, fmt.Errorf("Subpasta do Google Drive com URL inválida: %s", source)
		}
		prefix, _ := child["path"].(string)
		if prefix == "" {
			prefix, _ = child["filename"].(string)
		}
		pending = append(pending, gdrivePending{id: *id, prefix: prefix})
	}
	return pending, files, nil
}

// gdriveDiskFile monta o arquivo que a fila grava. O caminho repetido ganha
// " (2)" antes da extensão; a barra da subpasta permanece.
func gdriveDiskFile(child map[string]interface{}, seen map[string]int) GDriveFile {
	name, _ := child["filename"].(string)
	rel, _ := child["path"].(string)
	if rel == "" {
		rel = name
	}
	unique := uniqueGDrivePath(rel, seen)
	if unique != rel {
		rel = unique
		name = unique
		if slash := strings.LastIndex(unique, "/"); slash >= 0 {
			name = unique[slash+1:]
		}
	}
	var size uint64
	if v, ok := child["size"].(uint64); ok {
		size = v
	}
	mime, _ := child["mimeType"].(string)
	page, _ := child["sourceUrl"].(string)
	return GDriveFile{Name: name, RelPath: rel, Size: size, Mime: mime, PageURL: page}
}

// uniqueGDrivePath repete a regra do Rust: a primeira ocorrência fica com o
// nome, a segunda vira "nome (2).ext" no mesmo diretório.
func uniqueGDrivePath(path string, seen map[string]int) string {
	seen[path]++
	if seen[path] == 1 {
		return path
	}
	n := seen[path]
	dir, name := "", path
	if slash := strings.LastIndex(path, "/"); slash >= 0 {
		dir, name = path[:slash], path[slash+1:]
	}
	renamed := fmt.Sprintf("%s (%d)", name, n)
	if dot := strings.LastIndex(name, "."); dot > 0 {
		renamed = fmt.Sprintf("%s (%d)%s", name[:dot], n, name[dot:])
	}
	if dir == "" {
		return renamed
	}
	return dir + "/" + renamed
}

// gdriveBase escolhe o host. O teste passa apiBase; o e2e usa GDL_GDRIVE_API.
// Sem os dois, a chamada vai para drive.google.com.
func gdriveBase(apiBase string) string {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(os.Getenv("GDL_GDRIVE_API")), "/")
	}
	if base == "" {
		return "https://drive.google.com"
	}
	return base
}

// gdriveClient limita a leitura de metadados. O cliente da fila, quando vem
// preenchido, segue com o prazo que o motor já escolheu.
func gdriveClient(client *http.Client) *http.Client {
	if client != nil {
		return client
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (p GDriveProvider) folderPage(id, apiBase string) string {
	return gdriveBase(apiBase) + "/drive/folders/" + id
}

// readDrivePage baixa o HTML da pasta e recusa status de erro. O corpo fica
// limitado a 32 MiB para uma página inchada não encher a memória.
func (p GDriveProvider) readDrivePage(ctx context.Context, client *http.Client, page string) (string, error) {
	client = gdriveClient(client)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, page, nil)
	if err != nil {
		return "", fmt.Errorf("montar pasta do Google Drive: %w", err)
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("abrir pasta do Google Drive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("Google Drive respondeu %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return "", fmt.Errorf("ler pasta do Google Drive: %w", err)
	}
	return string(body), nil
}
