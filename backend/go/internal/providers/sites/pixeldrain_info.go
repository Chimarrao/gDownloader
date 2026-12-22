package sites

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"gdownloader-go/internal/models"
)

// FileInfo consulta a API e devolve o que o Capturador mostra. Arquivo traz
// nome, tamanho e MIME. Lista traz o título (com caracteres de arquivo
// trocados) e um filho por item, com sourceUrl https://pixeldrain.com/u/<id>
// para a interface conseguir marcar arquivo por arquivo. URL de host certo
// mas caminho errado devolve o erro do Rust, em vez de um HEAD da página.
func (p PixelDrainProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	target := p.ParseTarget(rawURL)
	if target == nil || target.ID == "" {
		return models.FileInfo{}, fmt.Errorf("URL do PixelDrain inválida: %s", rawURL)
	}
	base := pixelAPIBase(apiBase)
	if target.Type == PixelDrainFile {
		return pixelFileInfo(ctx, client, base, target.ID)
	}
	return pixelListInfo(ctx, client, base, target.ID)
}

// pixelFileInfo lê /api/file/<id>/info. Nome ausente vira arquivo_pixeldrain;
// nome presente, mesmo vazio, é mantido, como o unwrap_or do Rust.
func pixelFileInfo(ctx context.Context, client *http.Client, base, id string) (models.FileInfo, error) {
	var meta pixelBody
	status, err := pixelGET(ctx, client, base+"/api/file/"+url.PathEscape(id)+"/info", &meta)
	if err != nil {
		return models.FileInfo{}, err
	}
	if status >= 400 {
		return models.FileInfo{}, fmt.Errorf("pixeldrain file info %d", status)
	}
	return models.FileInfo{
		Filename: pixelText(meta.Name, "arquivo_pixeldrain"),
		Size:     pixelSize(meta.Size),
		MimeType: meta.MimeType,
		IsFolder: false,
	}, nil
}

// pixelListInfo lê /api/list/<id>. Sem a chave files o Capturador vê uma pasta
// vazia: o Rust usa unwrap_or_default no file-info. O erro "sem arquivos" fica
// no download, que é onde o provider Rust recusa a lista.
func pixelListInfo(ctx context.Context, client *http.Client, base, id string) (models.FileInfo, error) {
	var meta pixelBody
	status, err := pixelGET(ctx, client, base+"/api/list/"+url.PathEscape(id), &meta)
	if err != nil {
		return models.FileInfo{}, err
	}
	if status >= 400 {
		return models.FileInfo{}, fmt.Errorf("pixeldrain list info %d", status)
	}
	// files ausente vira lista vazia no /file-info (o Rust usa unwrap_or_default).
	// O erro "sem arquivos" fica para o download, que é onde o Rust recusa.
	raw := []pixelBody{}
	if meta.Files != nil {
		raw = *meta.Files
	}
	children := pixelChildren(raw)
	title := pixelText(meta.Title, "lista_pixeldrain")
	return models.FileInfo{
		Filename: pixelFilename(title, "lista_pixeldrain"),
		Size:     pixelChildrenSize(children),
		IsFolder: true,
		Children: &children,
	}, nil
}

// pixelChildren monta os filhos do /file-info. O nome é o da API (ou
// arquivo_pixeldrain) e o sourceUrl aponta para a página pública do arquivo,
// nunca para o servidor de teste: é esse texto que a seleção compara.
func pixelChildren(files []pixelBody) []models.FileChildInfo {
	children := make([]models.FileChildInfo, 0, len(files))
	for _, file := range files {
		child := models.FileChildInfo{
			Filename: pixelText(file.Name, "arquivo_pixeldrain"),
			Size:     pixelSize(file.Size),
			MimeType: file.MimeType,
		}
		if file.ID != nil && *file.ID != "" {
			src := "https://pixeldrain.com/u/" + *file.ID
			child.SourceURL = &src
		}
		children = append(children, child)
	}
	return children
}

// pixelChildrenSize soma o tamanho declarado de cada filho da lista.
func pixelChildrenSize(children []models.FileChildInfo) uint64 {
	var total uint64
	for _, child := range children {
		total += child.Size
	}
	return total
}
