package engine

import (
	"context"
	"fmt"

	"gdownloader-go/internal/providers/sites"
)

// errArchiveEmpty é o texto do Rust para seleção que não casa nenhum arquivo do item.
var errArchiveEmpty = fmt.Errorf("Nenhum arquivo selecionado disponível no Internet Archive")

// planArchive lê o item pela API de metadados. Link de arquivo vira download único; link de item
// vira pasta (um arquivo por original), e a seleção por source_url entra em shapeArchive.
func (s *Service) planArchive(ctx context.Context, archive sites.ArchiveProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("archive.org")
	info, err := archive.FileInfo(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{
		provider: "Internet Archive",
		identity: identityKey("Internet Archive", rawURL),
		filename: info.Filename,
		size:     info.Size,
		folder:   info.IsFolder,
	}
	if !info.IsFolder {
		planned.fetchURL = archive.SingleFileURL(rawURL, apiBase)
		return planned, nil
	}
	for _, child := range *info.Children {
		mime := ""
		if child.MimeType != nil {
			mime = *child.MimeType
		}
		planned.files = append(planned.files, plannedFile{
			name: child.Filename, size: child.Size, mime: mime, pageURL: *child.SourceURL, fetchURL: *child.SourceURL,
		})
	}
	return planned, nil
}

// shapeArchive aplica selected_children (os links individuais do item) à pasta.
func shapeArchive(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	return shapeByChildLink(planned, req, errArchiveEmpty)
}
