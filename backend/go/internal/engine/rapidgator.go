package engine

import (
	"context"
	"net/http"

	"gdownloader-go/internal/providers/sites"
)

// planRapidgator lê a página do arquivo (nome e tamanho). Arquivo apagado, espera por IP e captcha já
// aparecem aqui como o erro do site; o endereço final sai na hora de baixar.
func (s *Service) planRapidgator(ctx context.Context, rapidgator sites.RapidgatorProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("rapidgator")
	info, err := rapidgator.FileInfo(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	return resolvedPlan("Rapidgator", rawURL, info, func(ctx context.Context, client *http.Client) (sites.Resolved, error) {
		return rapidgator.Resolve(ctx, client, rawURL, apiBase)
	}), nil
}
