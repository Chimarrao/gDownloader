package engine

import (
	"context"
	"fmt"
	"net/http"

	"gdownloader-go/internal/providers/sites"
	"gdownloader-go/internal/providers/sites/engines/onedriveengine"
)

// errOneDriveEmpty é o texto que o sidecar já devolvia quando a pasta :f:
// não tem arquivo, ou quando a seleção não casa nenhum filho.
var errOneDriveEmpty = fmt.Errorf("pasta do OneDrive vazia ou sem arquivos selecionados")

// planOneDriveFolder lista a pasta :f: e guarda o cookie anônimo em cada
// arquivo. A fila grava com o Fetch normal (disco externo continua em fluxo
// único). O sidecar da porta 48653 não entra nesse caminho.
func (s *Service) planOneDriveFolder(ctx context.Context, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor(onedriveHostKey(rawURL))
	resolved, err := onedriveengine.Resolve(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	if len(resolved.Files) == 0 {
		return downloadPlan{}, errOneDriveEmpty
	}
	header := http.Header{}
	header.Set("Cookie", resolved.Cookie)
	header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	planned := downloadPlan{
		provider: "OneDrive",
		identity: identityKey("OneDrive", rawURL),
		filename: sites.SanitizeFilename(resolved.Name, "OneDrive"),
		folder:   true,
		header:   header,
	}
	for _, file := range resolved.Files {
		planned.files = append(planned.files, plannedFile{
			name: file.Name, relPath: file.Path, size: file.Size,
			pageURL: file.PageURL, fetchURL: file.FetchURL, header: header.Clone(),
		})
		planned.size += file.Size
	}
	return planned, nil
}

// shapeOneDrive filtra a pasta pelo sourceUrl (caminho no servidor). Sem
// marcas, fica a lista inteira. Nenhuma marca usa o mesmo erro da pasta vazia.
func shapeOneDrive(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	files := append([]plannedFile(nil), planned.files...)
	if len(req.SelectedChildren) > 0 {
		files = keepOneDriveFiles(files, req.SelectedChildren)
	}
	if len(files) == 0 {
		return downloadPlan{}, errOneDriveEmpty
	}
	planned.folder = true
	planned.files = files
	planned.fetchURL = ""
	planned.size = 0
	for _, file := range files {
		planned.size += file.size
	}
	planned.identity = identityWith(planned.provider, req.URL, true, req.SelectedChildren)
	return planned, nil
}

// keepOneDriveFiles fica só com os filhos cuja pageURL está na seleção.
func keepOneDriveFiles(files []plannedFile, selected []string) []plannedFile {
	want := make(map[string]bool, len(selected))
	for _, page := range selected {
		want[page] = true
	}
	kept := make([]plannedFile, 0, len(selected))
	for _, file := range files {
		if file.pageURL != "" && want[file.pageURL] {
			kept = append(kept, file)
		}
	}
	return kept
}
