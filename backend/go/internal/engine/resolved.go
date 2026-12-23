package engine

import (
	"context"
	"net/http"

	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers/sites"
)

// resolvedPlan é o plano dos sites de "página + espera + captcha" (MoonDL, Rapidgator, 1Fichier...):
// o Add só lê nome e tamanho da página; o endereço dos bytes só sai na hora de baixar (acquire),
// porque passa por contagem regressiva, captcha ou sessão, e expira.
func resolvedPlan(provider, rawURL string, info models.FileInfo, resolve resolver) downloadPlan {
	return downloadPlan{
		provider: provider,
		identity: identityKey(provider, rawURL),
		filename: info.Filename,
		size:     info.Size,
		acquire:  resolveAcquirer(resolve),
	}
}

// resolver descobre o endereço final de um arquivo usando a conexão do motor (a do Tor ou do proxy,
// quando o usuário escolheu um).
type resolver func(ctx context.Context, client *http.Client) (sites.Resolved, error)

// resolveAcquirer adapta um "descobrir o endereço final" de um site ao acquire do motor. Não há
// nada para devolver depois (diferente do TeraBox, que apaga a cópia da conta).
func resolveAcquirer(resolve resolver) fileAcquirer {
	return func(ctx context.Context, client *http.Client) (acquiredFile, error) {
		resolved, err := resolve(ctx, client)
		if err != nil {
			return acquiredFile{}, err
		}
		return acquiredFile{url: resolved.URL, header: resolved.Header, release: func() {}}, nil
	}
}
