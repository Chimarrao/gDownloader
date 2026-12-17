package engine

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"gdownloader-go/internal/providers"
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
}

// plan escolhe o primeiro provider cujo Matches aceita a URL e delega a
// resolução; links sem provider conhecido viram Direct HTTP usando a própria
// URL como fetchURL e identidade "direct_http".
func (s *Service) plan(ctx context.Context, rawURL string) (downloadPlan, error) {
	pixel := providers.PixelDrainProvider{}
	if pixel.Matches(rawURL) {
		return s.planPixelDrain(ctx, pixel, rawURL)
	}
	mediafire := providers.MediaFireProvider{}
	if mediafire.Matches(rawURL) {
		return s.planMediaFire(ctx, mediafire, rawURL)
	}
	drive := providers.GDriveProvider{}
	if drive.Matches(rawURL) {
		return s.planGoogleDrive(ctx, drive, rawURL)
	}
	onedrive := providers.SharePointProvider{}
	if onedrive.Matches(rawURL) {
		return s.planOneDrive(ctx, onedrive, rawURL)
	}
	gofile := providers.GofileProvider{}
	if gofile.Matches(rawURL) {
		return s.planGofile(ctx, gofile, rawURL)
	}
	return downloadPlan{
		provider: "Direct HTTP",
		identity: identityKey("Direct HTTP", rawURL),
		fetchURL: rawURL,
	}, nil
}

// planPixelDrain resolve um link do PixelDrain pela API (com apiBase de teste)
// e devolve o plano com o nome, tamanho e URL de download obtidos.
func (s *Service) planPixelDrain(ctx context.Context, pixel providers.PixelDrainProvider, rawURL string) (downloadPlan, error) {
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

// planMediaFire resolve um link do MediaFire pela API e devolve o plano com
// nome, tamanho e URL direta; erros do provider sobem sem alteração.
func (s *Service) planMediaFire(ctx context.Context, mediafire providers.MediaFireProvider, rawURL string) (downloadPlan, error) {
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

// planGoogleDrive resolve um link do Google Drive pela API, incluindo a
// confirmação de arquivo grande quando o provider fizer, e devolve o plano.
func (s *Service) planGoogleDrive(ctx context.Context, drive providers.GDriveProvider, rawURL string) (downloadPlan, error) {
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
func (s *Service) planOneDrive(ctx context.Context, onedrive providers.SharePointProvider, rawURL string) (downloadPlan, error) {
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

// planGofile resolve um link do Gofile e devolve o plano com o cabeçalho
// Cookie accountToken=<token> exigido pela API de download.
func (s *Service) planGofile(ctx context.Context, gofile providers.GofileProvider, rawURL string) (downloadPlan, error) {
	name, size, fetchURL, token, err := gofile.PlanDownload(
		ctx, nil, rawURL, s.apiBaseFor("gofile.io"),
	)
	if err != nil {
		return downloadPlan{}, err
	}
	header := http.Header{}
	header.Set("Cookie", "accountToken="+token)
	return downloadPlan{
		provider: "Gofile",
		identity: identityKey("Gofile", rawURL),
		filename: name,
		size:     size,
		fetchURL: fetchURL,
		header:   header,
	}, nil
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

// identityKey segue download_identity_key do Rust: provider, URL sem
// fragmento, arquivo e sem filhos selecionados.
func identityKey(provider, rawURL string) string {
	id := "unknown"
	switch provider {
	case "PixelDrain":
		id = "pixeldrain"
	case "Gofile":
		id = "gofile"
	case "MediaFire":
		id = "mediafire"
	case "Google Drive":
		id = "gdrive"
	case "OneDrive":
		id = "onedrive"
	case "Direct HTTP", "HTTP":
		id = "direct_http"
	}
	page := rawURL
	if cut := strings.Index(page, "#"); cut >= 0 {
		page = page[:cut]
	}
	return id + "::" + strings.TrimSpace(page) + "::file::"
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
