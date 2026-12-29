package engine

import (
	"context"
	"fmt"
	"net/http"

	"gdownloader-go/internal/providers/sites"
)

// errMegaEmpty é o texto do Rust para pasta sem arquivos ou seleção que não casa nenhum.
var errMegaEmpty = fmt.Errorf("Pasta pública do Mega vazia ou sem arquivos acessíveis")

// planMega resolve um link do Mega. Arquivo: pede o endereço temporário agora e guarda a chave
// para decifrar. Pasta: lista tudo e deixa o endereço de cada arquivo para a hora de gravar,
// porque ele expira e uma pasta grande leva horas.
func (s *Service) planMega(ctx context.Context, mega sites.MegaProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("mega.nz")
	target := mega.ParseTarget(rawURL)
	if target != nil && target.Folder {
		return s.planMegaFolder(ctx, mega, *target, rawURL, apiBase)
	}
	plan, err := mega.PlanFile(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "Mega",
		identity: identityKey("Mega", rawURL),
		filename: plan.Name,
		size:     plan.Size,
		fetchURL: plan.FetchURL,
		decrypt:  sites.MegaDecryptReader(plan.Key),
		chunk:    megaChunkBytes,
		failure:  plan.Quota,
	}, nil
}

// planMegaFolder lista a pasta pública e monta um arquivo planejado por item. O caminho relativo
// vira a subpasta no disco; o link individual (SourceURL) é o que a seleção compara.
func (s *Service) planMegaFolder(ctx context.Context, mega sites.MegaProvider, target sites.MegaTarget, rawURL, apiBase string) (downloadPlan, error) {
	folder, err := mega.ListFolder(ctx, nil, target, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{
		provider: "Mega",
		identity: identityKey("Mega", rawURL),
		filename: folder.Name,
		folder:   true,
	}
	for _, file := range folder.Files {
		planned.files = append(planned.files, megaPlannedFile(mega, folder.Handle, file, apiBase))
		planned.size += file.Size
	}
	return planned, nil
}

// megaChunkBytes é o tamanho de cada pedido ao Mega. Pedidos curtos deixam baixar até o fim da cota de
// tráfego do IP, em vez de levar 509 na hora num arquivo maior que a cota restante (ver fetch_chunked.go).
const megaChunkBytes = 8 << 20

// megaPlannedFile guarda o handle e a chave do arquivo, não o endereço: open pede o endereço
// novo na hora do Fetch, e decrypt abre o conteúdo com a chave do arquivo.
func megaPlannedFile(mega sites.MegaProvider, folderHandle string, file sites.MegaFile, apiBase string) plannedFile {
	handle := file.Handle
	return plannedFile{
		name: file.Name, relPath: file.Path, size: file.Size, pageURL: file.SourceURL,
		open: func(ctx context.Context, client *http.Client) (string, error) {
			return mega.ChildDownload(ctx, client, folderHandle, handle, apiBase)
		},
		decrypt: sites.MegaDecryptReader(file.Key),
		chunk:   megaChunkBytes,
	}
}

// shapeMega aplica selected_children (links individuais dos filhos). Sem marcas baixa a pasta
// inteira; marcas que não casam nenhum arquivo, ou pasta vazia, dão o erro do Rust.
func shapeMega(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	return shapeByChildLink(planned, req, errMegaEmpty)
}

// shapeByChildLink mantém na pasta só os arquivos cujo link individual (pageURL) o pedido marcou.
// É a seleção dos providers que listam a pasta inteira e dão a cada arquivo o seu próprio link
// (Mega, TeraBox). Sem marcas fica a pasta inteira; sem arquivo nenhum no fim, devolve empty.
func shapeByChildLink(planned downloadPlan, req AddRequest, empty error) (downloadPlan, error) {
	files := planned.files
	if len(req.SelectedChildren) > 0 {
		want := make(map[string]bool, len(req.SelectedChildren))
		for _, source := range req.SelectedChildren {
			want[source] = true
		}
		kept := make([]plannedFile, 0, len(req.SelectedChildren))
		for _, file := range files {
			if want[file.pageURL] {
				kept = append(kept, file)
			}
		}
		files = kept
	}
	if len(files) == 0 {
		return downloadPlan{}, empty
	}
	planned.files = files
	planned.size = 0
	for _, file := range files {
		planned.size += file.size
	}
	planned.identity = identityWith(planned.provider, req.URL, true, req.SelectedChildren)
	return planned, nil
}
