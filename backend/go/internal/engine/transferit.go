package engine

import (
	"context"
	"fmt"
	"net/http"

	"gdownloader-go/internal/providers/sites"
)

// errTransferItEmpty é o texto do Rust para seleção que não casa nenhum arquivo da transferência.
var errTransferItEmpty = fmt.Errorf("Transfer.it sem arquivos selecionados")

// planTransferIt lê a transferência pela API. Um arquivo só vira download único; vários viram pasta
// (seleção pelo link de cada um). O conteúdo é cifrado (AES-CTR, chave do próprio arquivo): o motor
// decifra na gravação, e o endereço temporário de cada arquivo sai na hora de baixar.
func (s *Service) planTransferIt(ctx context.Context, transferit sites.TransferItProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("transfer.it")
	listing, err := transferit.Listing(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{provider: "Transfer.it", identity: identityKey("Transfer.it", rawURL)}
	if len(listing.Files) == 1 {
		file := listing.Files[0]
		link, apiSize, err := transferit.DownloadURL(ctx, nil, listing.Handle, file.Handle, apiBase)
		if err != nil {
			return downloadPlan{}, err
		}
		planned.filename, planned.size, planned.fetchURL = file.Name, file.Size, link
		if file.Size == 0 {
			planned.size = apiSize
		}
		planned.decrypt = sites.MegaDecryptReader(file.Key)
		return planned, nil
	}
	planned.filename, planned.folder = listing.Title, true
	for _, file := range listing.Files {
		handle := file.Handle
		planned.files = append(planned.files, plannedFile{
			name: file.Name, relPath: file.Name, size: file.Size, pageURL: file.SourceURL,
			open: func(ctx context.Context, client *http.Client) (string, error) {
				link, _, err := transferit.DownloadURL(ctx, client, listing.Handle, handle, apiBase)
				return link, err
			},
			decrypt: sites.MegaDecryptReader(file.Key),
		})
		planned.size += file.Size
	}
	return planned, nil
}

// shapeTransferIt aplica selected_children (o link de cada arquivo) à transferência.
func shapeTransferIt(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	return shapeByChildLink(planned, req, errTransferItEmpty)
}
