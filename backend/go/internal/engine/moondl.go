package engine

import (
	"context"
	"net/http"

	"gdownloader-go/internal/providers/sites"
)

// planMoonDL lê a página do arquivo (nome e tamanho). O endereço dos bytes só sai na hora de
// baixar (acquire): o formulário tem contagem regressiva e captcha, e o endereço final expira.
func (s *Service) planMoonDL(ctx context.Context, moondl sites.MoonDLProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("moondl")
	info, err := moondl.FileInfo(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	return resolvedPlan("MoonDL", rawURL, info, func(ctx context.Context, client *http.Client) (sites.Resolved, error) {
		return moondl.Resolve(ctx, client, rawURL, apiBase)
	}), nil
}
