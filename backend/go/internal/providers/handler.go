// Package providers é a camada HTTP dos sites de download: lista os sites, detecta de qual
// site é um link, devolve nome e tamanho de um arquivo (/file-info) e mantém o cache dessas
// respostas. A lógica de cada site (reconhecer o link, resolver o endereço real) fica em
// providers/sites; aqui só entram as rotas e o encaixe com o banco.
package providers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers/sites"
)

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// accountStateForProvider diz se há conta ligada ao provider (hoje só o TeraBox guarda conta): o
// /providers e o /detect devolvem isso para a interface mostrar "conectado".
func accountStateForProvider(providerName string, secure models.SecureSettings) *ProviderAccountState {
	if providerName == "Terabox" && secure.TeraboxAccount != nil {
		acc := secure.TeraboxAccount
		connected := len(acc.Cookies) > 0 || acc.VerifiedAt != nil
		return &ProviderAccountState{Connected: connected, VerifiedAt: acc.VerifiedAt}
	}
	return nil
}

// ProviderAccountState é o estado da conta de um provider, como a interface o lê.
type ProviderAccountState struct {
	Connected  bool    `json:"connected"`
	VerifiedAt *string `json:"verifiedAt,omitempty"`
}

// descriptorByName acha o descritor (nome, cor, capacidades) de um provider pelo nome exibido.
func descriptorByName(name string) sites.ProviderDescriptor {
	descs := sites.AllProviderDescriptors()
	for _, d := range descs {
		if d.Name == name {
			return d
		}
	}
	// pCloud não está na lista do Rust (/providers), mas o /detect do Go o
	// reconhece e devolve o descritor correto; por isso ele é montado aqui.
	if name == "pCloud" {
		return sites.ProviderDescriptor{
			ID:           "pcloud",
			Name:         "pCloud",
			Color:        "#2563eb",
			Capabilities: sites.ProviderCapabilities{SupportsParallelParts: true},
		}
	}
	return sites.ProviderDescriptor{ID: "unknown", Name: "Unknown", Color: "#64748b"}
}

// ListProviders atende GET /providers: a lista de sites com cor, capacidades e estado da conta.
func ListProviders(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	secure, _ := db.LoadSecureSettings(database)
	descs := sites.AllProviderDescriptors()
	// O /providers do Rust devolve id, name, color, capabilities e
	// accountState (quando existe); não tem o campo icon, que só o /detect usa.
	type enriched struct {
		ID           string                     `json:"id"`
		Name         string                     `json:"name"`
		Color        string                     `json:"color"`
		Capabilities sites.ProviderCapabilities `json:"capabilities"`
		AccountState *ProviderAccountState      `json:"accountState,omitempty"`
	}
	var out []enriched
	for _, d := range descs {
		// Normalize ID using providerIDFromName
		id := sites.ProviderID(d.Name)
		acc := accountStateForProvider(d.Name, secure)
		out = append(out, enriched{
			ID: id, Name: d.Name, Color: d.Color, Capabilities: d.Capabilities, AccountState: acc,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// DetectProvider atende GET /detect?url=...: diz de qual site é o link, ou 400 se nenhum o reconhece.
func DetectProvider(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	rawURL := r.URL.Query().Get("url")
	if strings.TrimSpace(rawURL) == "" {
		writeError(w, http.StatusBadRequest, "url obrigatório")
		return
	}
	name := sites.DetectProviderName(rawURL)
	if name == "" {
		writeError(w, http.StatusBadRequest, "URL não reconhecida por nenhum provider suportado")
		return
	}
	secure, _ := db.LoadSecureSettings(database)
	desc := descriptorByName(name)
	// Enrich account state
	acc := accountStateForProvider(desc.Name, secure)
	// Ensure ID uses providerIDFromName mapping
	id := sites.ProviderID(desc.Name)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":           id,
		"name":         desc.Name,
		"icon":         id,
		"color":        desc.Color,
		"capabilities": desc.Capabilities,
		"accountState": acc,
	})
}

// CachedFileInfo atende GET /file-info/cache?url=...: o que o app já leu desse link (404 se nada).
func CachedFileInfo(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	rawURL := r.URL.Query().Get("url")
	if strings.TrimSpace(rawURL) == "" {
		writeError(w, http.StatusBadRequest, "url obrigatório")
		return
	}
	cached, err := db.LoadCachedFileInfo(database, rawURL)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Falha ao consultar o cache local: "+err.Error())
		return
	}
	if cached == nil {
		writeError(w, http.StatusNotFound, "Nenhum cache local encontrado para este link")
		return
	}
	writeJSON(w, http.StatusOK, cached)
}

// FileInfoCacheStats atende GET /file-info/cache/stats: quantas respostas estão guardadas e quantos bytes.
func FileInfoCacheStats(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	entries, bytes, err := db.FileInfoCacheStats(database)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Falha ao medir o cache local: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"entries": entries, "bytes": bytes})
}

// ClearFileInfoCache atende DELETE /file-info/cache: apaga todas as respostas guardadas.
func ClearFileInfoCache(w http.ResponseWriter, r *http.Request, database *sql.DB) {
	removed, err := db.ClearFileInfoCache(database)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Falha ao limpar o cache local: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"removed": removed})
}
