package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"gdownloader-go/internal/models"
)

// AkiraboxProvider baixa do AkiraBox (akirabox.to/<código>/file). O site fica atrás do Cloudflare:
// o helper de navegador do Electron lê nome e tamanho, resolve o desafio e baixa o arquivo (ver
// helperjob.go); o motor Go conduz esse job.
type AkiraboxProvider struct{}

// Matches aceita só akirabox.to/<código>/file; /login e domínios parecidos ficam de fora.
func (p AkiraboxProvider) Matches(rawURL string) bool {
	if !HostMatches(rawURL, []string{"akirabox.to", "www.akirabox.to"}) {
		return false
	}
	segments := PathSegments(rawURL)
	return len(segments) >= 2 && segments[1] == "file"
}

// akiraboxInfoCache guarda o nome e o tamanho por alguns minutos: ler isso abre a página no
// navegador do app (e pode cair no desafio do Cloudflare), e o motor lê o link a cada tentativa.
var (
	akiraboxInfoMu    sync.Mutex
	akiraboxInfoCache = map[string]akiraboxCachedInfo{}
)

type akiraboxCachedInfo struct {
	info models.FileInfo
	at   time.Time
}

const akiraboxInfoTTL = 10 * time.Minute

// FileInfo pede nome e tamanho ao helper (ação akirabox_file_info).
func (p AkiraboxProvider) FileInfo(ctx context.Context, rawURL string) (models.FileInfo, error) {
	akiraboxInfoMu.Lock()
	cached, found := akiraboxInfoCache[rawURL]
	akiraboxInfoMu.Unlock()
	if found && time.Since(cached.at) < akiraboxInfoTTL {
		return cached.info, nil
	}
	reply, err := helperAction(ctx, "AkiraBox", "AKIRABOX_PROXY_PORT", map[string]any{"action": "akirabox_file_info", "url": rawURL}, helperJobTimeout)
	if err != nil {
		return models.FileInfo{}, err
	}
	var parsed struct {
		Filename string `json:"filename"`
		Size     uint64 `json:"size"`
	}
	if err := json.Unmarshal(reply, &parsed); err != nil {
		return models.FileInfo{}, fmt.Errorf("Resposta inválida do helper local do AkiraBox: %v", err)
	}
	info := models.FileInfo{Filename: safeDiskName(parsed.Filename, "arquivo_akirabox"), Size: parsed.Size}
	akiraboxInfoMu.Lock()
	akiraboxInfoCache[rawURL] = akiraboxCachedInfo{info: info, at: time.Now()}
	akiraboxInfoMu.Unlock()
	return info, nil
}
