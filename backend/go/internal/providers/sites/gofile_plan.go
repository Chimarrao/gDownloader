package sites

import (
	"context"
	"fmt"
	"net/http"
	"sort"

	"gdownloader-go/internal/models"
)

// load busca o conteúdo e separa arquivo único de pasta. Subpastas são
// ignoradas: o Rust também só baixa os filhos diretos cujo type é "file".
func (p GofileProvider) load(ctx context.Context, client *http.Client, rawURL, apiBase string) (gofileLoaded, error) {
	contentID := p.ContentID(rawURL)
	if contentID == "" {
		return gofileLoaded{}, fmt.Errorf("URL do Gofile inválida: %s", rawURL)
	}
	client = gofileClient(client)
	base, custom := gofileAPIBase(apiBase)
	node, token, err := p.gofileRead(ctx, client, base, contentID, custom)
	if err != nil {
		return gofileLoaded{}, err
	}
	files := collectGofileFiles(node)
	if len(files) == 0 {
		return gofileLoaded{}, fmt.Errorf("Gofile: nenhum arquivo encontrado neste link")
	}
	loaded := gofileLoaded{id: contentID, token: token, files: files, folder: len(files) != 1}
	if loaded.folder {
		loaded.folderTitle = gofileFolderTitle(node, contentID)
	}
	return loaded, nil
}

// collectGofileFiles junta os arquivos. children presente (mesmo vazio) manda
// na resposta; sem essa chave, o próprio nó pode ser o arquivo. A ordem é o
// nome, porque a consulta pede sortField=name e o mapa JSON não guarda ordem.
func collectGofileFiles(node gofileNode) []gofileRaw {
	var files []gofileRaw
	if node.Children != nil {
		for _, child := range node.Children {
			if file, ok := gofileRawFrom(child); ok {
				files = append(files, file)
			}
		}
	} else if file, ok := gofileRawFrom(node); ok {
		files = append(files, file)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	return files
}

// gofileRawFrom aceita só type=file com id e link. Sem link não há o que baixar.
// Nome vazio passa: o Rust também aceita, e o disco recebe o fallback "gofile".
func gofileRawFrom(node gofileNode) (gofileRaw, bool) {
	if node.Type != "file" || node.ID == nil || node.Link == nil || node.Name == nil {
		return gofileRaw{}, false
	}
	if *node.ID == "" || *node.Link == "" {
		return gofileRaw{}, false
	}
	return gofileRaw{id: *node.ID, name: *node.Name, link: *node.Link, mime: node.Mime, size: node.Size}, true
}

// gofileFolderTitle usa o nome da pasta quando a API manda a chave, mesmo vazio.
// Chave ausente cai no código do link. O texto final troca os caracteres proibidos.
func gofileFolderTitle(node gofileNode, contentID string) string {
	display := contentID
	if node.Name != nil {
		display = *node.Name
	}
	return SanitizeFilename(display, "gofile")
}

// FileInfo monta o que o Capturador mostra. Um arquivo devolve o nome cru
// (a fila sanitiza na hora de gravar). Pasta devolve o título seguro e um
// filho por arquivo, com sourceUrl estável para o usuário marcar.
func (p GofileProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	loaded, err := p.load(ctx, client, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	if !loaded.folder {
		return gofileSingleInfo(loaded.files[0]), nil
	}
	return p.gofileFolderInfo(loaded), nil
}

// gofileSingleInfo é o file-info de um link com um arquivo. O nome não passa
// por SanitizeFilename: o Rust mostra o texto da API, barra inclusive.
func gofileSingleInfo(file gofileRaw) models.FileInfo {
	info := models.FileInfo{Filename: file.name, Size: file.size, IsFolder: false}
	if file.mime != "" {
		mime := file.mime
		info.MimeType = &mime
	}
	return info
}

// gofileFolderInfo soma os tamanhos e lista os filhos. Children nunca é nil:
// a interface trata null e lista vazia de jeitos diferentes, e aqui há arquivos.
func (p GofileProvider) gofileFolderInfo(loaded gofileLoaded) models.FileInfo {
	children := make([]models.FileChildInfo, 0, len(loaded.files))
	var total uint64
	for _, file := range loaded.files {
		total += file.size
		page := p.ChildSourceURL(loaded.id, file.id)
		child := models.FileChildInfo{Filename: file.name, Size: file.size, IsFolder: false, SourceURL: &page}
		if file.mime != "" {
			mime := file.mime
			child.MimeType = &mime
		}
		children = append(children, child)
	}
	return models.FileInfo{Filename: loaded.folderTitle, Size: total, IsFolder: true, Children: &children}
}

// Resolve prepara o download. O nome de cada arquivo no disco é sanitizado
// para um "a/b.bin" não criar pasta por acidente. A seleção de filhos fica
// com a fila: a mesma resposta serve para baixar tudo ou só o que foi marcado.
func (p GofileProvider) Resolve(ctx context.Context, client *http.Client, rawURL, apiBase string) (GofileResolved, error) {
	loaded, err := p.load(ctx, client, rawURL, apiBase)
	if err != nil {
		return GofileResolved{}, err
	}
	resolved := GofileResolved{Token: loaded.token, Folder: loaded.folder, Title: loaded.folderTitle}
	for _, file := range loaded.files {
		resolved.Files = append(resolved.Files, GofileFile{
			Name:     SanitizeFilename(file.name, "gofile"),
			Size:     file.size,
			Mime:     file.mime,
			PageURL:  p.ChildSourceURL(loaded.id, file.id),
			FetchURL: file.link,
		})
	}
	if !loaded.folder {
		resolved.Title = resolved.Files[0].Name
	}
	return resolved, nil
}
