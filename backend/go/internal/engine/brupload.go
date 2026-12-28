package engine

import (
	"context"
	"fmt"
	"net/http"

	"gdownloader-go/internal/providers/sites"
)

// errBruploadEmpty é o texto do Rust para pasta sem arquivos ou seleção que não casa nenhum.
var errBruploadEmpty = fmt.Errorf("Pasta do BRUpload vazia ou sem arquivos acessíveis")

// planBrupload lê o link: arquivo único (nome e tamanho da página) ou pasta (um filho por arquivo,
// cada um com nome e tamanho da página dele). O endereço dos bytes só sai na hora de baixar
// (acquire): passa pela contagem regressiva e, às vezes, pelo captcha do modo gratuito.
func (s *Service) planBrupload(ctx context.Context, brupload sites.BruploadProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("brupload")
	acquirer := func(link string) fileAcquirer {
		return resolveAcquirer(func(ctx context.Context, client *http.Client) (sites.Resolved, error) {
			return brupload.Resolve(ctx, client, link, apiBase)
		})
	}
	if !brupload.IsFolderURL(rawURL) {
		info, err := brupload.FileInfo(ctx, nil, rawURL, apiBase)
		if err != nil {
			return downloadPlan{}, err
		}
		return downloadPlan{
			provider: "BRUpload", identity: identityKey("BRUpload", rawURL),
			filename: info.Filename, size: info.Size, acquire: acquirer(rawURL),
		}, nil
	}
	folder, err := brupload.Folder(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{provider: "BRUpload", identity: identityKey("BRUpload", rawURL), filename: folder.Name, folder: true}
	for _, file := range folder.Files {
		planned.files = append(planned.files, plannedFile{
			name: file.Name, relPath: file.Name, size: file.Size, pageURL: file.SourceURL, acquire: acquirer(file.SourceURL),
		})
		planned.size += file.Size
	}
	return planned, nil
}

// shapeBrupload deixa na pasta do BRUpload só os arquivos marcados, que o Capturador identifica pelo link.
func shapeBrupload(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	return shapeByChildLink(planned, req, errBruploadEmpty)
}
