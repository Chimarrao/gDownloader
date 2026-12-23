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
	return downloadPlan{
		provider: "MoonDL",
		identity: identityKey("MoonDL", rawURL),
		filename: info.Filename,
		size:     info.Size,
		acquire: resolveAcquirer(func(ctx context.Context) (sites.Resolved, error) {
			return moondl.Resolve(ctx, rawURL, apiBase)
		}),
	}, nil
}

// resolveAcquirer adapta um "descobrir o endereço final" de um site ao acquire do motor. Não há
// nada para devolver depois (diferente do TeraBox, que apaga a cópia da conta).
func resolveAcquirer(resolve func(ctx context.Context) (sites.Resolved, error)) fileAcquirer {
	return func(ctx context.Context, _ *http.Client) (acquiredFile, error) {
		resolved, err := resolve(ctx)
		if err != nil {
			return acquiredFile{}, err
		}
		return acquiredFile{url: resolved.URL, header: resolved.Header, release: func() {}}, nil
	}
}
