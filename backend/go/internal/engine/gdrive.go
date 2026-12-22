package engine

import (
	"context"
	"net/http"
	"os"
	"strings"

	"gdownloader-go/internal/providers/sites"
)

// planGoogleDrive manda /drive/folders/ para a lista recursiva. O arquivo
// único continua pelo PlanDownload, com a confirmação de arquivo grande.
func (s *Service) planGoogleDrive(ctx context.Context, drive sites.GDriveProvider, rawURL string) (downloadPlan, error) {
	if drive.IsFolderURL(rawURL) {
		return s.planGoogleDriveFolder(ctx, drive, rawURL)
	}
	name, size, fetchURL, err := drive.PlanDownload(
		ctx, nil, rawURL, s.apiBaseFor("drive.google.com"),
	)
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "Google Drive",
		identity: identityKey("Google Drive", rawURL),
		filename: name,
		size:     size,
		fetchURL: fetchURL,
	}, nil
}

// planGoogleDriveFolder guarda a página de cada arquivo, não o href. open
// chama PlanDownload na hora do Fetch. O caminho relativo vira a subpasta.
func (s *Service) planGoogleDriveFolder(ctx context.Context, drive sites.GDriveProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("drive.google.com")
	resolved, err := drive.Resolve(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{
		provider: "Google Drive",
		identity: identityKey("Google Drive", rawURL),
		filename: resolved.Title,
		folder:   true,
	}
	for _, file := range resolved.Files {
		planned.files = append(planned.files, drivePlannedFile(drive, file, apiBase))
		planned.size += file.Size
	}
	return planned, nil
}

// drivePlannedFile copia a página antes do closure. O Rust também pede o
// link de novo na hora de gravar, porque a confirmação expira.
func drivePlannedFile(drive sites.GDriveProvider, file sites.GDriveFile, apiBase string) plannedFile {
	pageURL := file.PageURL
	return plannedFile{
		name: file.Name, relPath: file.RelPath, size: file.Size, mime: file.Mime,
		pageURL: pageURL, resetHTML: true,
		open: func(ctx context.Context, client *http.Client) (string, error) {
			_, _, fetchURL, err := drive.PlanDownload(ctx, client, pageURL, apiBase)
			return fetchURL, err
		},
	}
}

// shapeGoogleDrive aplica o filtro da pasta. A seleção compara o sourceUrl
// https://drive.google.com/file/d/<id>/view. Lista que fica vazia usa o
// texto do download do Rust.
func shapeGoogleDrive(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	files := append([]plannedFile(nil), planned.files...)
	if len(req.SelectedChildren) > 0 {
		files = keepDriveFiles(files, req.SelectedChildren)
		if len(files) == 0 {
			return downloadPlan{}, errDriveSelection
		}
	}
	if len(files) == 0 {
		return downloadPlan{}, errDriveEmpty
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

// keepDriveFiles fica só com os filhos cuja pageURL está na seleção.
func keepDriveFiles(files []plannedFile, selected []string) []plannedFile {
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

// withDriveCheck faz o Fetch recusar a página de cota no lugar do arquivo.
func withDriveCheck(ctx context.Context) context.Context {
	return withDownloadCheck(ctx, func(resp *http.Response) error {
		_, err := sites.GDriveProvider{}.EnsureDownloadResponse(resp)
		return err
	})
}

// removeHTMLPartial apaga um arquivo cujo começo é HTML. O Drive às vezes
// grava a página de cota com o nome do arquivo; retomar por cima disso
// juntaria HTML com os bytes de verdade.
func removeHTMLPartial(path string) {
	if !fileLooksLikeHTML(path) {
		return
	}
	_ = os.Remove(path)
}

// fileLooksLikeHTML olha os primeiros 512 bytes, como o Rust. Arquivo
// binário ou ausente devolve falso e a retomada segue pelo tamanho.
func fileLooksLikeHTML(path string) bool {
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	buf := make([]byte, 512)
	n, _ := file.Read(buf)
	if n == 0 {
		return false
	}
	head := strings.ToLower(string(buf[:n]))
	return strings.Contains(head, "<!doctype html") || strings.Contains(head, "<html")
}
