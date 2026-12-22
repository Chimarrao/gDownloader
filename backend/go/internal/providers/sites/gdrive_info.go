package sites

import (
	"context"
	"net/http"

	"gdownloader-go/internal/models"
)

// FileInfo descreve o arquivo ou a pasta pública. A pasta lista só arquivos,
// com a subpasta no path e o sourceUrl que selected_children compara. O href
// dos bytes fica de fora: a confirmação de arquivo grande expira.
func (p GDriveProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	resolved, err := p.Resolve(ctx, client, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	if !resolved.Folder {
		return gdriveSingleInfo(resolved), nil
	}
	return gdriveFolderInfo(resolved), nil
}

// gdriveSingleInfo devolve o nome e o tamanho que o PlanDownload já leu.
// Arquivo único não leva filhos: a interface trata como um download só.
func gdriveSingleInfo(resolved GDriveResolved) models.FileInfo {
	info := models.FileInfo{Filename: resolved.Title, IsFolder: false}
	if len(resolved.Files) == 1 {
		info.Size = resolved.Files[0].Size
	}
	return info
}

// gdriveFolderInfo soma o tamanho dos arquivos e monta os filhos. O path
// relativo guarda a subpasta; o sourceUrl continua o link público do Drive.
func gdriveFolderInfo(resolved GDriveResolved) models.FileInfo {
	children := make([]models.FileChildInfo, 0, len(resolved.Files))
	var total uint64
	for _, file := range resolved.Files {
		children = append(children, gdriveChildInfo(file))
		total += file.Size
	}
	return models.FileInfo{
		Filename: resolved.Title, Size: total, IsFolder: true, Children: &children,
	}
}

// gdriveChildInfo copia o filho para o JSON do file-info. path e mime só
// entram quando existem, para o campo omitempty não mandar string vazia.
func gdriveChildInfo(file GDriveFile) models.FileChildInfo {
	page := file.PageURL
	child := models.FileChildInfo{
		Filename: file.Name, Size: file.Size, IsFolder: false, SourceURL: &page,
	}
	if file.RelPath != "" {
		path := file.RelPath
		child.Path = &path
	}
	if file.Mime != "" {
		mime := file.Mime
		child.MimeType = &mime
	}
	return child
}
