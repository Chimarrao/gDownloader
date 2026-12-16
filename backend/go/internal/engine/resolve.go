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

// plan (90 linhas) implementa plan (90 linhas) no pacote engine, conforme o contrato de resolve.go.
func (s *Service) plan(ctx context.Context, rawURL string) (downloadPlan, error) {
	pixel := providers.PixelDrainProvider{}
	if pixel.Matches(rawURL) {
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
	mediafire := providers.MediaFireProvider{}
	if mediafire.Matches(rawURL) {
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
	drive := providers.GDriveProvider{}
	if drive.Matches(rawURL) {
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
	onedrive := providers.SharePointProvider{}
	if onedrive.Matches(rawURL) {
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
	gofile := providers.GofileProvider{}
	if gofile.Matches(rawURL) {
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
	return downloadPlan{
		provider: "Direct HTTP",
		identity: identityKey("Direct HTTP", rawURL),
		fetchURL: rawURL,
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

// apiBaseFor (8 linhas) implementa apiBaseFor (8 linhas) no pacote engine, conforme o contrato de resolve.go.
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

// onedriveHostKey (15 linhas) implementa onedriveHostKey (15 linhas) no pacote engine, conforme o contrato de resolve.go.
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
