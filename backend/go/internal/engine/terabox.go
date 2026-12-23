package engine

import (
	"context"
	"fmt"
	"net/http"

	"gdownloader-go/internal/providers/sites"
)

// errTeraboxEmpty é o texto do Rust para seleção que não casa nenhum arquivo do compartilhamento.
var errTeraboxEmpty = fmt.Errorf("Compartilhamento do TeraBox vazio")

// planTerabox lista o link pelo helper do Electron (nome, tamanho e, na pasta, um link por
// arquivo). Nenhum arquivo é salvo na conta aqui: isso só acontece na hora de baixar (acquire),
// para o Add e a tela de captura não deixarem cópias na conta do usuário.
func (s *Service) planTerabox(ctx context.Context, terabox sites.TeraboxProvider, rawURL string) (downloadPlan, error) {
	listing, err := terabox.List(ctx, rawURL)
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{
		provider: "Terabox",
		identity: identityKey("Terabox", rawURL),
		filename: listing.Name,
		size:     listing.Size,
		folder:   listing.Folder,
	}
	if !listing.Folder {
		planned.acquire = teraboxAcquirer(rawURL)
		return planned, nil
	}
	planned.size = 0
	for _, file := range listing.Files {
		planned.files = append(planned.files, plannedFile{
			name: file.Name, relPath: file.Path, size: file.Size, pageURL: file.SourceURL,
			acquire: teraboxAcquirer(file.SourceURL),
		})
		planned.size += file.Size
	}
	return planned, nil
}

// teraboxAcquirer prepara um arquivo do TeraBox: o helper o salva na conta (se preciso) e entrega
// o endereço com a sessão. release apaga a cópia da conta.
func teraboxAcquirer(sourceURL string) fileAcquirer {
	return func(ctx context.Context, _ *http.Client) (acquiredFile, error) {
		prepared, release, err := sites.TeraboxAcquire(ctx, sourceURL)
		if err != nil {
			return acquiredFile{}, err
		}
		return acquiredFile{url: prepared.URL, header: prepared.Header, release: release}, nil
	}
}

// shapeTerabox aplica selected_children (links individuais dos filhos), como no Mega.
func shapeTerabox(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	return shapeByChildLink(planned, req, errTeraboxEmpty)
}
