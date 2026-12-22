package engine

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"gdownloader-go/internal/providers/sites"
)

// downloadPlan é o que a fila precisa antes de gravar o item.
// fetchURL é o endereço dos bytes. A URL guardada no item continua
// sendo a página que o usuário colou.
type downloadPlan struct {
	provider string
	identity string
	filename string
	size     uint64
	fetchURL string
	header   http.Header
	// folder marca uma lista: vários arquivos, cada um em files, gravados
	// dentro de uma pasta. O arquivo único deixa files vazio.
	folder bool
	files  []plannedFile
}

// plannedFile é um arquivo dentro de uma pasta. pageURL é o link que a
// interface manda em selected_children; fetchURL é de onde os bytes saem.
// header viaja com o arquivo: o Gofile precisa do cookie em cada filho, e o
// PixelDrain deixa o mapa vazio. relPath, quando preenchido, é o caminho
// relativo dentro da pasta (a subpasta do MediaFire). open, quando preenchido,
// descobre a URL dos bytes na hora do Fetch: o href do MediaFire expira.
type plannedFile struct {
	name     string
	relPath  string
	size     uint64
	mime     string
	pageURL  string
	fetchURL string
	header   http.Header
	open     func(context.Context, *http.Client) (string, error)
}

// plan escolhe o primeiro provider cujo Matches aceita a URL e delega a
// resolução; links sem provider conhecido viram Direct HTTP usando a própria
// URL como fetchURL e identidade "direct_http".
func (s *Service) plan(ctx context.Context, rawURL string) (downloadPlan, error) {
	pixel := sites.PixelDrainProvider{}
	if pixel.Matches(rawURL) {
		return s.planPixelDrain(ctx, pixel, rawURL)
	}
	mediafire := sites.MediaFireProvider{}
	if mediafire.Matches(rawURL) {
		return s.planMediaFire(ctx, mediafire, rawURL)
	}
	drive := sites.GDriveProvider{}
	if drive.Matches(rawURL) {
		return s.planGoogleDrive(ctx, drive, rawURL)
	}
	onedrive := sites.SharePointProvider{}
	if onedrive.Matches(rawURL) {
		return s.planOneDrive(ctx, onedrive, rawURL)
	}
	gofile := sites.GofileProvider{}
	if gofile.Matches(rawURL) {
		return s.planGofile(ctx, gofile, rawURL)
	}
	return downloadPlan{
		provider: "Direct HTTP",
		identity: identityKey("Direct HTTP", rawURL),
		fetchURL: rawURL,
	}, nil
}

// planPixelDrain resolve um link do PixelDrain. /l/<id> vira pasta (a lista
// baixa arquivo por arquivo). /u/<id> continua um arquivo só, pela API.
func (s *Service) planPixelDrain(ctx context.Context, pixel sites.PixelDrainProvider, rawURL string) (downloadPlan, error) {
	if target := pixel.ParseTarget(rawURL); target != nil && target.Type == sites.PixelDrainList {
		return s.planPixelList(ctx, pixel, rawURL)
	}
	name, size, fetchURL, err := pixel.PlanDownload(
		ctx, nil, rawURL, s.apiBaseFor("pixeldrain.com"),
	)
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "PixelDrain",
		identity: identityKey("PixelDrain", rawURL),
		filename: name,
		size:     size,
		fetchURL: fetchURL,
	}, nil
}

// planMediaFire manda /folder/ para a lista recursiva. /file/ continua um
// arquivo só, com o href do botão resolvido neste plano.
func (s *Service) planMediaFire(ctx context.Context, mediafire sites.MediaFireProvider, rawURL string) (downloadPlan, error) {
	if mediafire.IsFolderURL(rawURL) {
		return s.planMediaFireFolder(ctx, mediafire, rawURL)
	}
	name, size, fetchURL, err := mediafire.PlanDownload(
		ctx, nil, rawURL, s.apiBaseFor("mediafire.com"),
	)
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "MediaFire",
		identity: identityKey("MediaFire", rawURL),
		filename: name,
		size:     size,
		fetchURL: fetchURL,
	}, nil
}

// planMediaFireFolder guarda a página de cada arquivo, não o href. open lê
// o botão na hora do Fetch. O caminho relativo vira a subpasta no disco.
func (s *Service) planMediaFireFolder(ctx context.Context, mediafire sites.MediaFireProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("mediafire.com")
	folder, err := mediafire.ListFolder(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{
		provider: "MediaFire",
		identity: identityKey("MediaFire", rawURL),
		filename: folder.Title,
		folder:   true,
	}
	for _, file := range folder.Files {
		pageURL := file.PageURL
		planned.files = append(planned.files, plannedFile{
			name: file.Name, relPath: file.Path, size: file.Size, mime: file.Mime, pageURL: pageURL,
			open: func(ctx context.Context, client *http.Client) (string, error) {
				return mediafire.OpenDownload(ctx, client, pageURL, apiBase)
			},
		})
		planned.size += file.Size
	}
	return planned, nil
}

// planGoogleDrive resolve um link do Google Drive pela API, incluindo a
// confirmação de arquivo grande quando o provider fizer, e devolve o plano.
func (s *Service) planGoogleDrive(ctx context.Context, drive sites.GDriveProvider, rawURL string) (downloadPlan, error) {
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

// planOneDrive resolve links do OneDrive/SharePoint escolhendo o host de API
// conforme o domínio (SharePoint mantém o subdomínio; 1drv.ms e OneDrive
// pessoal usam os hosts padrão) e devolve o plano do arquivo.
func (s *Service) planOneDrive(ctx context.Context, onedrive sites.SharePointProvider, rawURL string) (downloadPlan, error) {
	name, size, fetchURL, err := onedrive.PlanDownload(
		ctx, nil, rawURL, s.apiBaseFor(onedriveHostKey(rawURL)),
	)
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "OneDrive",
		identity: identityKey("OneDrive", rawURL),
		filename: name,
		size:     size,
		fetchURL: fetchURL,
	}, nil
}

// planGofile consulta a API e monta o plano. Um arquivo só já sai com
// fetchURL e o cookie; a pasta deixa fetchURL vazio e a lista em files.
// Os files do arquivo único continuam preenchidos para a seleção poder
// transformá-lo em pasta. shapeGofile faz esse corte antes de gravar.
func (s *Service) planGofile(ctx context.Context, gofile sites.GofileProvider, rawURL string) (downloadPlan, error) {
	resolved, err := gofile.Resolve(ctx, nil, rawURL, s.apiBaseFor("gofile.io"))
	if err != nil {
		return downloadPlan{}, err
	}
	header := http.Header{}
	header.Set("Cookie", "accountToken="+resolved.Token)
	planned := downloadPlan{
		provider: "Gofile",
		identity: identityKey("Gofile", rawURL),
		filename: resolved.Title,
		folder:   resolved.Folder,
		header:   header,
	}
	for _, file := range resolved.Files {
		planned.files = append(planned.files, plannedFile{
			name: file.Name, size: file.Size, mime: file.Mime,
			pageURL: file.PageURL, fetchURL: file.FetchURL, header: header.Clone(),
		})
		planned.size += file.Size
	}
	if !resolved.Folder && len(resolved.Files) == 1 {
		planned.fetchURL = resolved.Files[0].FetchURL
	}
	return planned, nil
}

// setAPIBase aponta o host de um provider para um servidor de teste.
// Em produção o mapa fica vazio e a chamada vai ao site real.
func (s *Service) setAPIBase(host, base string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.apiBase == nil {
		s.apiBase = map[string]string{}
	}
	s.apiBase[host] = base
}

// apiBaseFor devolve o servidor substituto configurado por setAPIBase para o
// host; mapa nil ou host ausente devolve vazio para o provider usar a API real.
func (s *Service) apiBaseFor(host string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.apiBase == nil {
		return ""
	}
	return s.apiBase[host]
}

// identityKey é a identidade de um arquivo sem filhos marcados. O texto fica
// igual ao de antes (`provider::url::file::`) para os downloads que já existiam.
func identityKey(provider, rawURL string) string {
	return identityWith(provider, rawURL, false, nil)
}

// identityWith segue download_identity_key do Rust: id do provider, URL sem
// fragmento, "folder" ou "file", e os links marcados em ordem. A seleção entra
// na chave para duas escolhas da mesma lista não serem o mesmo download.
func identityWith(provider, rawURL string, folder bool, selected []string) string {
	kind := "file"
	var chosen string
	if folder || len(selected) > 0 {
		copied := append([]string(nil), selected...)
		sort.Strings(copied)
		chosen = strings.Join(copied, "|")
	}
	if folder {
		kind = "folder"
	}
	page := rawURL
	if cut := strings.Index(page, "#"); cut >= 0 {
		page = page[:cut]
	}
	return providerSlug(provider) + "::" + strings.TrimSpace(page) + "::" + kind + "::" + chosen
}

// providerSlug é o id curto que o Rust grava na identidade (pixeldrain, gofile...).
func providerSlug(provider string) string {
	switch provider {
	case "PixelDrain":
		return "pixeldrain"
	case "Gofile":
		return "gofile"
	case "MediaFire":
		return "mediafire"
	case "Google Drive":
		return "gdrive"
	case "OneDrive":
		return "onedrive"
	case "Direct HTTP", "HTTP":
		return "direct_http"
	default:
		return "unknown"
	}
}

// onedriveHostKey escolhe o host de API do OneDrive/SharePoint: 1drv.ms fica
// como está, subdomínios sharepoint.com são preservados e o restante cai em
// onedrive.live.com.
func onedriveHostKey(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "onedrive.live.com"
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case host == "1drv.ms":
		return "1drv.ms"
	case strings.HasSuffix(host, "sharepoint.com"):
		return host
	default:
		return "onedrive.live.com"
	}
}
