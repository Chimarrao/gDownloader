package engine

import (
	"context"
	"fmt"
	"net/http"

	"gdownloader-go/internal/providers/sites"
)

// errBrfilesEmpty é o texto do Rust para pasta sem arquivos ou seleção que não casa nenhum.
var errBrfilesEmpty = fmt.Errorf("Pasta do BRFiles vazia ou sem arquivos acessíveis")

// planBrfiles lê o link: arquivo único (nome e tamanho da página) ou pasta (um filho por arquivo,
// cada um com nome e tamanho da página dele). O endereço dos bytes só sai na hora de baixar
// (acquire): passa pela espera do modo gratuito.
func (s *Service) planBrfiles(ctx context.Context, brfiles sites.BrfilesProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("brfiles")
	acquirer := func(link string) fileAcquirer {
		return resolveAcquirer(func(ctx context.Context, client *http.Client) (sites.Resolved, error) {
			return brfiles.Resolve(ctx, client, link, apiBase)
		})
	}
	if !brfiles.IsFolderURL(rawURL) {
		info, err := brfiles.FileInfo(ctx, nil, rawURL, apiBase)
		if err != nil {
			return downloadPlan{}, err
		}
		return downloadPlan{
			provider: "BRFiles", identity: identityKey("BRFiles", rawURL),
			filename: info.Filename, size: info.Size, acquire: acquirer(rawURL),
		}, nil
	}
	folder, err := brfiles.Folder(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{provider: "BRFiles", identity: identityKey("BRFiles", rawURL), filename: folder.Name, folder: true}
	for _, file := range folder.Files {
		planned.files = append(planned.files, plannedFile{
			name: file.Name, relPath: file.Name, size: file.Size, pageURL: file.SourceURL, acquire: acquirer(file.SourceURL),
		})
		planned.size += file.Size
	}
	return planned, nil
}

// shapeBrfiles aplica os arquivos marcados à pasta do BRFiles (cada um é identificado pelo link da página dele).
func shapeBrfiles(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	return shapeByChildLink(planned, req, errBrfilesEmpty)
}
