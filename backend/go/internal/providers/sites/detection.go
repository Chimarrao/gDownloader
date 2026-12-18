package sites

import "strings"

// detection.go concentra os `matches()` copiados de backend/rust/src/providers/*.rs
// que ainda não tinham equivalente em Go (Mega, Terabox, Katfile, pCloud e o
// OneDrive de empresa). A regra de ouro é a mesma do Rust: validar o HOST e o
// FORMATO do caminho, não só o host. Um link com host certo e formato errado
// (ex.: katfile.com/login) NÃO é daquele provider.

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

// detectProviderName devolve o nome do provider que reconhece a URL, seguindo
// EXATAMENTE a ordem de detect_provider em backend/rust/src/providers/mod.rs.
// Cada provider valida host E formato do caminho (a mesma lógica de matches()
// do Rust); o primeiro que casar vence. Por último, qualquer URL http/https
// vira "Direct HTTP" (a regra que o Go precisa manter depois de tirar o Rust).
func detectProviderName(rawURL string) string {
	if megaMatches(rawURL) {
		return "Mega"
	}
	if (MediaFireProvider{}).Matches(rawURL) {
		return "MediaFire"
	}
	if (DrimeProvider{}).Matches(rawURL) {
		return "Drime"
	}
	if (FichierProvider{}).Matches(rawURL) {
		return "1Fichier"
	}
	if teraboxMatches(rawURL) {
		return "Terabox"
	}
	if (TransferItProvider{}).Matches(rawURL) {
		return "Transfer.it"
	}
	if (SendNowProvider{}).Matches(rawURL) {
		return "Send.now"
	}
	if (ArchiveProvider{}).Matches(rawURL) {
		return "Internet Archive"
	}
	if (YouTubeProvider{}).Matches(rawURL) {
		return "YouTube"
	}
	// O OneDrive de empresa vem antes do SharePoint genérico (como no Rust).
	if oneDriveBusinessMatches(rawURL) {
		return "OneDrive"
	}
	if (SharePointProvider{}).Matches(rawURL) {
		return "OneDrive"
	}
	if pCloudMatches(rawURL) {
		return "pCloud"
	}
	if (GDriveProvider{}).Matches(rawURL) {
		return "Google Drive"
	}
	if (GofileProvider{}).Matches(rawURL) {
		return "Gofile"
	}
	if (PixelDrainProvider{}).Matches(rawURL) {
		return "PixelDrain"
	}
	if (RapidgatorProvider{}).Matches(rawURL) {
		return "Rapidgator"
	}
	if (BruploadProvider{}).Matches(rawURL) {
		return "BRUpload"
	}
	if (BrfilesProvider{}).Matches(rawURL) {
		return "BRFiles"
	}
	if (MoonDLProvider{}).Matches(rawURL) {
		return "MoonDL"
	}
	if (AkiraboxProvider{}).Matches(rawURL) {
		return "AkiraBox"
	}
	if katfileMatches(rawURL) {
		return "Katfile"
	}
	if (DirectHTTPProvider{}).Matches(rawURL) {
		return "Direct HTTP"
	}
	return ""
}

// DetectProviderName devolve o nome do provider de uma URL ("PixelDrain",
// "MediaFire"...) ou "" quando nenhum reconhece. É o mesmo nome gravado na
// coluna `provider` da tabela downloads.
func DetectProviderName(rawURL string) string {
	return detectProviderName(rawURL)
}
