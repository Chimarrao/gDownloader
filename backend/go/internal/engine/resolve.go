package engine

import (
	"context"
	"net/http"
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
	case "Direct HTTP", "HTTP":
		id = "direct_http"
	}
	page := rawURL
	if cut := strings.Index(page, "#"); cut >= 0 {
		page = page[:cut]
	}
	return id + "::" + strings.TrimSpace(page) + "::file::"
}
