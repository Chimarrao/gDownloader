package engine

import (
	"sort"
	"strings"
)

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
	case "pCloud":
		return "pcloud"
	case "Mega":
		return "mega"
	case "Terabox":
		return "terabox"
	case "YouTube":
		return "youtube"
	case "Direct HTTP", "HTTP":
		return "direct_http"
	default:
		return "unknown"
	}
}
