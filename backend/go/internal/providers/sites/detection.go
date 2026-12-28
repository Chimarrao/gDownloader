// Package sites tem um arquivo (ou poucos) por site de download: reconhece o link (Matches), lê nome,
// tamanho e pasta (FileInfo) e descobre o endereço real do arquivo (Resolve), com os erros que o motor
// da fila entende (RATE_LIMIT, CAPTCHA_REQUIRED, PREMIUM_REQUIRED, REMOVED). detection.go decide a qual
// site um link pertence; flow.go, helper.go e helperjob.go são a caixa de ferramentas comum.
package sites

import "strings"

// Este arquivo reúne o reconhecimento dos sites pequenos (Mega, Terabox, Katfile, pCloud, OneDrive de
// empresa) e a lista que decide a qual site um link pertence. A regra de ouro: validar o HOST e o
// FORMATO do caminho, não só o host. Um link com host certo e formato errado (ex.: katfile.com/login)
// NÃO é daquele site.

// megaMatches reconhece links do Mega pelos hosts exatos (megafile.rs matches).
func megaMatches(rawURL string) bool {
	return HostMatches(rawURL, []string{"mega.nz", "www.mega.nz", "mega.co.nz", "www.mega.co.nz"})
}

// teraboxMatches reconhece links do Terabox: hosts exatos e caminho com os
// segmentos `/sharing/link` ou `/sharing/videoPlay` (terabox.rs matches).
func teraboxMatches(rawURL string) bool {
	hosts := []string{
		"1024tera.com",
		"www.1024tera.com",
		"terabox.com",
		"www.terabox.com",
		"terabox.app",
		"www.terabox.app",
	}
	if !HostMatches(rawURL, hosts) {
		return false
	}
	segs := PathSegments(rawURL)
	for i := 0; i+1 < len(segs); i++ {
		if segs[i] == "sharing" && (segs[i+1] == "link" || segs[i+1] == "videoPlay") {
			return true
		}
	}
	return false
}

// katfileMatches reconhece links do Katfile: hosts exatos e EXATAMENTE um
// segmento de caminho com 8+ caracteres alfanuméricos (katfile.rs matches).
func katfileMatches(rawURL string) bool {
	hosts := []string{
		"katfile.ws", "www.katfile.ws",
		"katfile.com", "www.katfile.com",
		"katfile.space", "www.katfile.space",
	}
	if !HostMatches(rawURL, hosts) {
		return false
	}
	segs := PathSegments(rawURL)
	if len(segs) != 1 {
		return false
	}
	code := segs[0]
	if len(code) < 8 {
		return false
	}
	for _, ch := range code {
		ok := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9')
		if !ok {
			return false
		}
	}
	return true
}

// oneDriveBusinessMatches reconhece links de compartilhamento de empresa:
// host com "sharepoint.com" e caminho contendo "/:f:/" (onedrive_business.rs).
func oneDriveBusinessMatches(rawURL string) bool {
	u := ParseURL(rawURL)
	if u == nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.Contains(host, "sharepoint.com") && strings.Contains(u.Path, "/:f:/")
}

// pCloudMatches reconhece links públicos do pCloud: host com "pcloud.link" ou
// "pcloud.com", caminho contendo "/publink/show" e query com a chave "code"
// (pcloud.rs matches). O Rust devolve "Unknown" porque não tem descritor de
// pCloud; no Go devolvemos o descritor de pCloud (comportamento correto).
func pCloudMatches(rawURL string) bool {
	u := ParseURL(rawURL)
	if u == nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if !strings.Contains(host, "pcloud.link") && !strings.Contains(host, "pcloud.com") {
		return false
	}
	if !strings.Contains(u.Path, "/publink/show") {
		return false
	}
	for key := range u.Query() {
		if key == "code" {
			return true
		}
	}
	return false
}

// detectors é a lista de providers na ordem em que o link é testado; o primeiro que reconhece vence.
// A ordem é a de detect_provider do antigo Rust (o golden tools/e2e/detect_golden.json a prova): o
// OneDrive de empresa vem antes do SharePoint genérico, e o link solto (Direct HTTP) é o último.
// Cada provider valida host E formato do caminho.
var detectors = []struct {
	name    string
	matches func(rawURL string) bool
}{
	{"Mega", megaMatches},
	{"MediaFire", MediaFireProvider{}.Matches},
	{"Drime", DrimeProvider{}.Matches},
	{"1Fichier", FichierProvider{}.Matches},
	{"Terabox", teraboxMatches},
	{"Transfer.it", TransferItProvider{}.Matches},
	{"Send.now", SendNowProvider{}.Matches},
	{"Internet Archive", ArchiveProvider{}.Matches},
	{"YouTube", YouTubeProvider{}.Matches},
	{"OneDrive", oneDriveBusinessMatches},
	{"OneDrive", SharePointProvider{}.Matches},
	{"pCloud", pCloudMatches},
	{"Google Drive", GDriveProvider{}.Matches},
	{"Gofile", GofileProvider{}.Matches},
	{"PixelDrain", PixelDrainProvider{}.Matches},
	{"Rapidgator", RapidgatorProvider{}.Matches},
	{"BRUpload", BruploadProvider{}.Matches},
	{"BRFiles", BrfilesProvider{}.Matches},
	{"MoonDL", MoonDLProvider{}.Matches},
	{"AkiraBox", AkiraboxProvider{}.Matches},
	{"Katfile", katfileMatches},
	{"Direct HTTP", DirectHTTPProvider{}.Matches},
}

// detectProviderName devolve o nome do provider que reconhece a URL, ou "" quando nenhum reconhece.
func detectProviderName(rawURL string) string {
	for _, detector := range detectors {
		if detector.matches(rawURL) {
			return detector.name
		}
	}
	return ""
}

// DetectProviderName devolve o nome do provider de uma URL ("PixelDrain",
// "MediaFire"...) ou "" quando nenhum reconhece. É o mesmo nome gravado na
// coluna `provider` da tabela downloads.
func DetectProviderName(rawURL string) string {
	return detectProviderName(rawURL)
}
