package engine

import (
	"context"

	"gdownloader-go/internal/providers/sites"
)

// planPixelList monta o plano de uma lista /l/<id>. A identidade ainda é de
// arquivo: prepareFolder troca para ::folder:: depois de saber quais filhos
// o usuário marcou. Sem essa troca, duas seleções da mesma lista pareceriam
// o mesmo download.
func (s *Service) planPixelList(ctx context.Context, pixel sites.PixelDrainProvider, rawURL string) (downloadPlan, error) {
	name, files, err := pixel.PlanList(ctx, nil, rawURL, s.apiBaseFor("pixeldrain.com"))
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{
		provider: "PixelDrain",
		identity: identityKey("PixelDrain", rawURL),
		filename: name,
		folder:   true,
	}
	for _, file := range files {
		planned.files = append(planned.files, plannedFile{
			name: file.Name, size: file.Size, mime: file.Mime,
			pageURL: file.PageURL, fetchURL: file.FetchURL,
		})
		planned.size += file.Size
	}
	return planned, nil
}
