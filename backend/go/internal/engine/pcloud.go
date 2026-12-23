package engine

import (
	"context"
	"fmt"
	"net/http"

	"gdownloader-go/internal/providers/sites"
	"gdownloader-go/internal/providers/sites/engines/pcloudengine"
)

// errPCloudEmpty é o texto do sidecar quando a seleção não casa nenhum
// arquivo. A pasta sem arquivo nenhum sai antes, em Resolve.
var errPCloudEmpty = fmt.Errorf("pasta do pCloud vazia ou sem arquivos selecionados")

// planPCloud lista a pasta pública. O endereço de cada arquivo fica para a
// hora de gravar: getpublinkdownload devolve um token que expira. A fila
// grava com o Fetch normal, então o disco externo continua em fluxo único.
func (s *Service) planPCloud(ctx context.Context, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("u.pcloud.link")
	resolved, err := pcloudengine.Resolve(ctx, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{
		provider: "pCloud",
		identity: identityKey("pCloud", rawURL),
		filename: sites.SanitizeFilename(resolved.Name, "pCloud"),
		folder:   true,
		header:   pcloudengine.RequestHeader(),
	}
	for _, file := range resolved.Files {
		planned.files = append(planned.files, pcloudPlannedFile(file, resolved.Code, apiBase))
		planned.size += file.Size
	}
	return planned, nil
}

// pcloudPlannedFile guarda o fileid, não o link temporário. open pede o
// endereço na hora do Fetch, com o cliente daquela tentativa.
func pcloudPlannedFile(file pcloudengine.ResolvedFile, code, apiBase string) plannedFile {
	fileID := file.FileID
	return plannedFile{
		name: file.Name, relPath: file.Path, size: file.Size,
		pageURL: fileID, header: pcloudengine.RequestHeader(),
		open: func(ctx context.Context, client *http.Client) (string, error) {
			return pcloudengine.DownloadURL(ctx, client, code, fileID, apiBase)
		},
	}
}

// shapePCloud filtra pelo fileid (sourceUrl). Sem marcas, fica a lista
// inteira. Nenhuma marca usa o mesmo erro do sidecar.
func shapePCloud(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	files := append([]plannedFile(nil), planned.files...)
	if len(req.SelectedChildren) > 0 {
		files = keepPCloudFiles(files, req.SelectedChildren)
	}
	if len(files) == 0 {
		return downloadPlan{}, errPCloudEmpty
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

// keepPCloudFiles fica só com os filhos cujo fileid está na seleção.
func keepPCloudFiles(files []plannedFile, selected []string) []plannedFile {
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
