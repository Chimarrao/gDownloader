package sites

// Este arquivo reúne o catálogo de hosts exibido na interface: capacidades de cada
// um, o id estável usado no banco e a lista montada por AllProviderDescriptors.
// A lógica de internet (URL, nome de arquivo, tamanho) fica em common.go.

// ProviderCapabilities descreve o que o host suporta e quais limites aplicar na fila: pasta,
// captcha automático, helper de navegador, login manual, limite grátis e partes paralelas.
type ProviderCapabilities struct {
	MaxParallelDownloadsFree     *int    `json:"maxParallelDownloadsFree"`
	RequiresBrowserHelper        bool    `json:"requiresBrowserHelper"`
	SupportsFolder               bool    `json:"supportsFolder"`
	SupportsManualAuth           bool    `json:"supportsManualAuth"`
	SupportsAutoCaptcha          bool    `json:"supportsAutoCaptcha"`
	FreeCooldownSecs             *uint64 `json:"freeCooldownSecs"`
	RequiresAccountForLargeFiles bool    `json:"requiresAccountForLargeFiles"`
	SupportsParallelParts        bool    `json:"supportsParallelParts"`
}

// ProviderDescriptor é o registro que a rota /providers devolve para montar a lista de hosts:
// id estável, nome exibido, cor e capacidades.
type ProviderDescriptor struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Color        string               `json:"color"`
	Capabilities ProviderCapabilities `json:"capabilities"`
}

// ProviderID é o identificador estável do host, o mesmo do Rust
// (provider_id_from_name). Serve para chave de grupo e de identidade.
func ProviderID(name string) string {
	return providerIDFromName(name)
}

// providerIDFromName traduz o nome exibido do host para o id estável gravado no banco e nas
// chaves de grupo, igual ao provider_id_from_name do Rust; nome desconhecido vira "unknown".
func providerIDFromName(name string) string {
	switch name {
	case "Mega":
		return "mega"
	case "MediaFire":
		return "mediafire"
	case "Google Drive":
		return "gdrive"
	case "PixelDrain":
		return "pixeldrain"
	case "Gofile":
		return "gofile"
	case "1Fichier":
		return "fichier"
	case "Drime":
		return "drime"
	case "Rapidgator":
		return "rapidgator"
	case "BRUpload":
		return "brupload"
	case "BRFiles":
		return "brfiles"
	case "MoonDL":
		return "moondl"
	case "AkiraBox":
		return "akirabox"
	case "Katfile":
		return "katfile"
	case "Terabox":
		return "terabox"
	case "Transfer.it":
		return "transferit"
	case "Send.now":
		return "sendnow"
	case "Internet Archive":
		return "internetarchive"
	case "YouTube":
		return "youtube"
	case "OneDrive":
		return "onedrive"
	case "pCloud":
		return "pcloud"
	case "Direct HTTP":
		return "direct_http"
	default:
		return "unknown"
	}
}

// FreeCooldownSecs é o cooldown provável da cota grátis do host, em segundos (0 quando não há).
func FreeCooldownSecs(provider string) uint64 {
	if cooldown := capabilitiesForProviderName(provider).FreeCooldownSecs; cooldown != nil {
		return *cooldown
	}
	return 0
}

// capabilitiesForProviderName devolve as capacidades do host pelo nome exibido; o padrão
// libera partes paralelas e mantém pasta, captcha e helper desligados.
func capabilitiesForProviderName(name string) ProviderCapabilities {
	switch name {
	case "BRFiles":
		return ProviderCapabilities{MaxParallelDownloadsFree: intPtr(1), FreeCooldownSecs: u64Ptr(3600), SupportsParallelParts: true}
	case "MoonDL":
		return ProviderCapabilities{SupportsAutoCaptcha: true, FreeCooldownSecs: u64Ptr(3600), MaxParallelDownloadsFree: intPtr(1), SupportsParallelParts: true}
	case "1Fichier":
		return ProviderCapabilities{FreeCooldownSecs: u64Ptr(300), MaxParallelDownloadsFree: intPtr(1), SupportsParallelParts: true}
	case "AkiraBox":
		return ProviderCapabilities{RequiresBrowserHelper: true, SupportsAutoCaptcha: true, MaxParallelDownloadsFree: intPtr(1), SupportsParallelParts: true}
	case "Katfile":
		return ProviderCapabilities{RequiresBrowserHelper: true, SupportsAutoCaptcha: true, MaxParallelDownloadsFree: intPtr(1), SupportsParallelParts: true}
	case "Terabox":
		return ProviderCapabilities{RequiresBrowserHelper: true, SupportsFolder: true, SupportsManualAuth: true, MaxParallelDownloadsFree: intPtr(1), SupportsParallelParts: true}
	case "MediaFire":
		return ProviderCapabilities{SupportsFolder: true, SupportsParallelParts: true}
	case "Mega":
		return ProviderCapabilities{SupportsFolder: true, MaxParallelDownloadsFree: intPtr(1), FreeCooldownSecs: u64Ptr(1800), SupportsParallelParts: true}
	case "Google Drive":
		return ProviderCapabilities{SupportsFolder: true, SupportsParallelParts: true}
	case "YouTube":
		return ProviderCapabilities{SupportsFolder: true, SupportsParallelParts: false}
	case "Send.now":
		return ProviderCapabilities{SupportsFolder: true, SupportsParallelParts: false}
	case "Internet Archive":
		return ProviderCapabilities{SupportsFolder: true, SupportsParallelParts: true}
	case "Rapidgator":
		return ProviderCapabilities{SupportsAutoCaptcha: true, FreeCooldownSecs: u64Ptr(3600), MaxParallelDownloadsFree: intPtr(1), SupportsParallelParts: true}
	case "BRUpload":
		return ProviderCapabilities{SupportsAutoCaptcha: true, FreeCooldownSecs: u64Ptr(60), MaxParallelDownloadsFree: intPtr(1), SupportsParallelParts: true}
	default:
		return ProviderCapabilities{SupportsParallelParts: true}
	}
}

// intPtr e u64Ptr devolvem o ponteiro para a cópia do valor recebido; usados para
// preencher os campos opcionais (limite grátis e espera) das capacidades.
func intPtr(v int) *int       { return &v }
func u64Ptr(v uint64) *uint64 { return &v }

// AllProviderDescriptors devolve a lista completa de hosts na ordem exibida na interface, com
// cor e capacidades, preenchendo o id estável a partir da tabela de nomes.
func AllProviderDescriptors() []ProviderDescriptor {
	names := []struct {
		name  string
		color string
	}{
		{"Mega", "#e84d3d"},
		{"MediaFire", "#0062C7"},
		{"Google Drive", "#4285F4"},
		{"PixelDrain", "#ff6600"},
		{"Gofile", "#1a1d29"},
		{"1Fichier", "#e67e22"},
		{"Drime", "#2ec4b6"},
		{"Rapidgator", "#23a2dc"},
		{"BRUpload", "#f97316"},
		{"BRFiles", "#22c55e"},
		{"MoonDL", "#64748b"},
		{"AkiraBox", "#0f172a"},
		{"Katfile", "#2563eb"},
		{"Terabox", "#2a6df5"},
		{"Transfer.it", "#1D81FF"},
		{"Send.now", "#d9ecff"},
		{"Internet Archive", "#5d6472"},
		{"YouTube", "#FF0000"},
		{"OneDrive", "#0a66d9"},
		{"Direct HTTP", "#0f766e"},
	}
	out := make([]ProviderDescriptor, 0, len(names))
	for _, n := range names {
		out = append(out, ProviderDescriptor{
			ID:           providerIDFromName(n.name),
			Name:         n.name,
			Color:        n.color,
			Capabilities: capabilitiesForProviderName(n.name),
		})
	}
	return out
}
