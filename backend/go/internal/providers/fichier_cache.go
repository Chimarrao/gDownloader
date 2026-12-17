package providers

import (
	"database/sql"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const fichierCacheTTLSeconds = 24 * 60 * 60

// LoadCachedDirectLink consulta a tabela resolved_download_link_cache pelo par provider_id='fichier' e source_url, devolvendo o link direto apenas enquanto expires_at não venceu.
func (p FichierProvider) LoadCachedDirectLink(db *sql.DB, pageURL string) *string {
	if db == nil {
		return nil
	}
	var directURL string
	var expiresAt int64
	err := db.QueryRow(`SELECT direct_url, expires_at FROM resolved_download_link_cache WHERE provider_id='fichier' AND source_url=?`, pageURL).Scan(&directURL, &expiresAt)
	if err != nil {
		return nil
	}
	if time.Now().Unix() > expiresAt {
		return nil
	}
	return &directURL
}

// SaveCachedDirectLink grava ou atualiza o link direto resolvido com expires_at calculado pelo TTL de 24 horas e renova last_used_at na coluna correspondente.
func (p FichierProvider) SaveCachedDirectLink(db *sql.DB, pageURL, directURL string) {
	if db == nil {
		return
	}
	now := time.Now().Unix()
	expires := now + fichierCacheTTLSeconds
	_, _ = db.Exec(`INSERT INTO resolved_download_link_cache(provider_id,source_url,direct_url,referer_url,created_at,expires_at,last_used_at) VALUES('fichier',?,?,?,?,?,?) ON CONFLICT(provider_id,source_url) DO UPDATE SET direct_url=excluded.direct_url, referer_url=excluded.referer_url, expires_at=excluded.expires_at, last_used_at=excluded.last_used_at`,
		pageURL, directURL, pageURL, now, expires, now)
}

// TouchCachedDirectLink atualiza apenas a coluna last_used_at do registro existente, registrando o instante em que o link foi reutilizado.
func (p FichierProvider) TouchCachedDirectLink(db *sql.DB, pageURL string) {
	if db == nil {
		return
	}
	_, _ = db.Exec(`UPDATE resolved_download_link_cache SET last_used_at=? WHERE provider_id='fichier' AND source_url=?`, time.Now().Unix(), pageURL)
}

// RemoveCachedDirectLink apaga a linha correspondente ao pageURL na tabela de cache, forçando a resolução de um novo link direto na próxima tentativa.
func (p FichierProvider) RemoveCachedDirectLink(db *sql.DB, pageURL string) {
	if db == nil {
		return
	}
	_, _ = db.Exec(`DELETE FROM resolved_download_link_cache WHERE provider_id='fichier' AND source_url=?`, pageURL)
}

// CachedLinkIsInvalid reconhece mensagens de erro que indicam link direto expirado ou bloqueado, como "link temporário", 401, 403, 404 e 410.
func (p FichierProvider) CachedLinkIsInvalid(errMsg string) bool {
	lower := strings.ToLower(errMsg)
	return strings.Contains(lower, "link temporário não retornou arquivo binário") ||
		strings.Contains(lower, "401 unauthorized") ||
		strings.Contains(lower, "403 forbidden") ||
		strings.Contains(lower, "404 not found") ||
		strings.Contains(lower, "410 gone")
}
