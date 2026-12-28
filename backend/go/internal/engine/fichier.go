package engine

import (
	"context"
	"fmt"
	"net/http"

	"gdownloader-go/internal/providers/sites"
)

// errFichierEmpty é o texto do Rust para pasta sem arquivos ou seleção que não casa nenhum.
var errFichierEmpty = fmt.Errorf("Pasta do 1Fichier vazia ou sem arquivos selecionados")

// planFichier lê a página: arquivo (nome e tamanho) ou pasta (um filho por arquivo, na ordem da
// página). O link temporário sai na hora de baixar, depois da espera do modo gratuito; links já
// resolvidos ficam guardados 24 h para a retomada não gastar outro slot gratuito.
func (s *Service) planFichier(ctx context.Context, fichier sites.FichierProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("1fichier")
	info, err := fichier.FileInfo(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	acquirer := func(link string) fileAcquirer {
		return resolveAcquirer(func(ctx context.Context, client *http.Client) (sites.Resolved, error) {
			return fichier.Resolve(ctx, client, s.db, link, apiBase)
		})
	}
	if !info.IsFolder {
		return downloadPlan{provider: "1Fichier", identity: identityKey("1Fichier", rawURL), filename: info.Filename, size: info.Size, acquire: acquirer(rawURL)}, nil
	}
	planned := downloadPlan{provider: "1Fichier", identity: identityKey("1Fichier", rawURL), filename: info.Filename, folder: true}
	if info.Children == nil {
		return planned, nil
	}
	for _, child := range *info.Children {
		planned.files = append(planned.files, plannedFile{
			name: child.Filename, relPath: *child.Path, size: child.Size, pageURL: *child.SourceURL, acquire: acquirer(*child.SourceURL),
		})
		planned.size += child.Size
	}
	return planned, nil
}

// shapeFichier aplica os arquivos marcados à pasta do 1Fichier (cada um é identificado pelo link dele).
func shapeFichier(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	return shapeByChildLink(planned, req, errFichierEmpty)
}
