package engine

import (
	"context"
	"fmt"

	"gdownloader-go/internal/providers/sites"
)

// errDrimeEmpty é o texto do Rust para pasta sem arquivos ou seleção que não casa nenhum.
var errDrimeEmpty = fmt.Errorf("Pasta do Drime vazia ou sem arquivos acessíveis")

// planDrime lê o compartilhamento. Arquivo único baixa direto; pasta vira lista (só os arquivos,
// sem subpastas), com a seleção pelo link de cada arquivo em shapeDrime.
func (s *Service) planDrime(ctx context.Context, drime sites.DrimeProvider, rawURL string) (downloadPlan, error) {
	share, err := drime.Share(ctx, nil, rawURL, s.apiBaseFor("drime"))
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{provider: "Drime", identity: identityKey("Drime", rawURL), filename: share.Name, folder: share.Folder}
	if !share.Folder {
		planned.size = share.Files[0].Size
		planned.fetchURL = share.Files[0].FetchURL
		return planned, nil
	}
	for _, file := range share.Files {
		mime := ""
		if file.MimeType != nil {
			mime = *file.MimeType
		}
		planned.files = append(planned.files, plannedFile{
			name: file.Name, size: file.Size, mime: mime, pageURL: file.SourceURL, fetchURL: file.FetchURL,
		})
		planned.size += file.Size
	}
	return planned, nil
}

// shapeDrime aplica os arquivos marcados ao compartilhamento do Drime (cada um é identificado pelo link da API).
func shapeDrime(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	return shapeByChildLink(planned, req, errDrimeEmpty)
}
