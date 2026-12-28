package engine

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"gdownloader-go/internal/providers/sites"
)

// errSendNowEmpty é o texto do Rust para seleção que não casa nenhum arquivo da pasta.
var errSendNowEmpty = fmt.Errorf("Send.now: nenhum arquivo selecionado disponível")

// planSendNow lê o link: um arquivo (nome e tamanho do primeiro byte do link temporário) ou a pasta
// (um filho por arquivo). O endereço dos bytes sai na hora de baixar, pelo helper do navegador.
func (s *Service) planSendNow(ctx context.Context, sendnow sites.SendNowProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("send.now")
	info, err := sendnow.FileInfo(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	resolve := func(link string) resolver {
		id := link[strings.LastIndex(link, "/")+1:]
		return func(ctx context.Context, client *http.Client) (sites.Resolved, error) {
			return sendnow.Resolve(ctx, client, id, apiBase)
		}
	}
	if !info.IsFolder {
		id := sendnowFileID(rawURL)
		return resolvedPlan("Send.now", rawURL, info, func(ctx context.Context, client *http.Client) (sites.Resolved, error) {
			return sendnow.Resolve(ctx, client, id, apiBase)
		}), nil
	}
	planned := downloadPlan{provider: "Send.now", identity: identityKey("Send.now", rawURL), filename: info.Filename, folder: true}
	for _, child := range *info.Children {
		planned.files = append(planned.files, plannedFile{
			name: child.Filename, size: child.Size, pageURL: *child.SourceURL, acquire: resolveAcquirer(resolve(*child.SourceURL)),
		})
		planned.size += child.Size
	}
	return planned, nil
}

// sendnowFileID é o código do arquivo no link (/d/<id> ou /<id>).
func sendnowFileID(rawURL string) string {
	trimmed := strings.TrimRight(strings.SplitN(strings.SplitN(rawURL, "#", 2)[0], "?", 2)[0], "/")
	return trimmed[strings.LastIndex(trimmed, "/")+1:]
}

// shapeSendNow aplica os arquivos marcados à pasta do Send.now (cada um é identificado pelo link dele).
func shapeSendNow(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	return shapeByChildLink(planned, req, errSendNowEmpty)
}
