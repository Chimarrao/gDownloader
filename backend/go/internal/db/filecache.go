package db

import (
	"database/sql"
	"encoding/json"
	"strings"

	"gdownloader-go/internal/models"
)

// cachedFileInfoRow guarda as colunas cruas da tabela file_info_cache antes de
// virarem o struct do modelo: as colunas que aceitam NULL ficam em
// sql.NullString/NullInt64, e o inteiro de is_folder fica como int.
type cachedFileInfoRow struct {
	url, providerID, name                                string
	size                                                 int64
	isFolder                                             int
	mime, childrenJSON, thumb, channelName, channelThumb sql.NullString
	cachedAt, lastChecked, duration                      sql.NullInt64
}

// LoadCachedFileInfo busca no cache de /file-info a linha cuja url é
// exatamente rawURL (sem normalizar). Devolve (nil, nil) quando não há cache
// (sql.ErrNoRows) ou quando a tabela ainda não existe; outros erros de banco
// sobem para quem chama. A conversão de NULL para ponteiro fica em toModel.
func LoadCachedFileInfo(db *sql.DB, rawURL string) (*models.CachedFileInfo, error) {
	row := db.QueryRow(`SELECT url, provider_id, name, size, mime_type, is_folder, children_json, thumbnail_url, channel_name, channel_thumbnail_url, cached_at, last_checked_at, duration_secs FROM file_info_cache WHERE url = ?`, rawURL)
	raw, err := loadCachedFileInfoRow(row)
	if err != nil {
		if err == sql.ErrNoRows || strings.Contains(err.Error(), "no such table") {
			return nil, nil
		}
		return nil, err
	}
	return raw.toModel(), nil
}

// loadCachedFileInfoRow faz o Scan de uma linha já consultada em
// file_info_cache para a struct cachedFileInfoRow, sem interpretar os NULLs.
// O erro é repassado sem tradução para LoadCachedFileInfo decidir o que fazer.
func loadCachedFileInfoRow(row *sql.Row) (cachedFileInfoRow, error) {
	var r cachedFileInfoRow
	err := row.Scan(&r.url, &r.providerID, &r.name, &r.size, &r.mime, &r.isFolder, &r.childrenJSON, &r.thumb, &r.channelName, &r.channelThumb, &r.cachedAt, &r.lastChecked, &r.duration)
	return r, err
}

// toModel converte as colunas cruas no struct CachedFileInfo: cada campo
// nullable só ganha ponteiro quando era não nulo no banco, is_folder vira bool
// e os horários (segundos) viram uint64. children_json passa por
// parseCachedChildren. O resultado é sempre um struct novo, nunca nil.
func (r cachedFileInfoRow) toModel() *models.CachedFileInfo {
	c := &models.CachedFileInfo{
		URL:        r.url,
		ProviderID: r.providerID,
		Name:       r.name,
		Size:       uint64(r.size),
		IsFolder:   r.isFolder != 0,
	}
	if r.mime.Valid {
		c.MimeType = &r.mime.String
	}
	if r.childrenJSON.Valid && r.childrenJSON.String != "" {
		c.Children = parseCachedChildren(r.childrenJSON.String)
	}
	if r.thumb.Valid {
		c.ThumbnailURL = &r.thumb.String
	}
	if r.channelName.Valid {
		c.ChannelName = &r.channelName.String
	}
	if r.channelThumb.Valid {
		c.ChannelThumbnailURL = &r.channelThumb.String
	}
	if r.cachedAt.Valid {
		c.CachedAt = uint64(r.cachedAt.Int64)
	}
	if r.lastChecked.Valid {
		v := uint64(r.lastChecked.Int64)
		c.LastCheckedAt = &v
	}
	if r.duration.Valid {
		v := uint64(r.duration.Int64)
		c.DurationSecs = &v
	}
	return c
}

// parseCachedChildren decodifica a coluna children_json. O Rust grava ora o
// array direto de FileChildInfo, ora o array embrulhado no Option do serde
// (null ou [..]); por isso a função tenta o formato direto primeiro e, se o
// array não vier, tenta o formato embrulhado. Em JSON inválido devolve nil,
// porque children é opcional e cache antigo não deve quebrar a resposta.
func parseCachedChildren(raw string) *[]models.FileChildInfo {
	var children []models.FileChildInfo
	_ = json.Unmarshal([]byte(raw), &children)
	if children != nil {
		return &children
	}
	var opt *[]models.FileChildInfo
	if err := json.Unmarshal([]byte(raw), &opt); err == nil {
		return opt
	}
	return nil
}

// SaveCachedFileInfo grava (ou substitui, pelo ON CONFLICT em url) uma linha
// de file_info_cache. mimeType e durationSecs nil viram NULL; isFolder vira
// 0/1; children é serializado como JSON (um ponteiro nil vira "null"); e
// cached_at e last_checked_at recebem o mesmo instante atual em segundos.
func SaveCachedFileInfo(db *sql.DB, url, providerID, name string, size uint64, durationSecs *uint64, mimeType *string, isFolder bool, children *[]models.FileChildInfo, thumbnailURL *string, channelName *string, channelThumbnailURL *string) error {
	childrenJSON, _ := json.Marshal(children)
	var mime interface{}
	if mimeType != nil {
		mime = *mimeType
	}
	var dur interface{}
	if durationSecs != nil {
		dur = int64(*durationSecs)
	}
	now := nowSecs()
	_, err := db.Exec(`INSERT INTO file_info_cache (url, provider_id, name, size, mime_type, is_folder, children_json, thumbnail_url, channel_name, channel_thumbnail_url, cached_at, last_checked_at, duration_secs) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(url) DO UPDATE SET provider_id=excluded.provider_id, name=excluded.name, size=excluded.size, mime_type=excluded.mime_type, is_folder=excluded.is_folder, children_json=excluded.children_json, thumbnail_url=excluded.thumbnail_url, channel_name=excluded.channel_name, channel_thumbnail_url=excluded.channel_thumbnail_url, duration_secs=excluded.duration_secs, cached_at=excluded.cached_at, last_checked_at=excluded.last_checked_at`, url, providerID, name, int64(size), mime, boolToInt(isFolder), string(childrenJSON), thumbnailURL, channelName, channelThumbnailURL, now, now, dur)
	return err
}

// FileInfoCacheStats devolve a quantidade de itens e o total de bytes de texto
// guardados em file_info_cache. O tamanho é uma estimativa (soma LENGTH() de
// url, provider_id, name, mime_type e children_json), suficiente para a tela
// de cache; não conta os campos numéricos nem os demais textos. Tabela
// ausente conta como cache vazio (0, 0, nil).
func FileInfoCacheStats(db *sql.DB) (uint64, uint64, error) {
	var count int64
	var bytes sql.NullInt64
	err := db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(LENGTH(url) + LENGTH(provider_id) + LENGTH(name) + COALESCE(LENGTH(mime_type),0) + COALESCE(LENGTH(children_json),0)),0) FROM file_info_cache`).Scan(&count, &bytes)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	var b uint64
	if bytes.Valid {
		b = uint64(bytes.Int64)
	}
	return uint64(count), b, nil
}

// ClearFileInfoCache apaga todas as linhas de file_info_cache e devolve
// quantas foram removidas. Tabela ausente devolve (0, nil), pois o cache já
// está vazio nesse caso.
func ClearFileInfoCache(db *sql.DB) (uint64, error) {
	res, err := db.Exec(`DELETE FROM file_info_cache`)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return 0, nil
		}
		return 0, err
	}
	n, _ := res.RowsAffected()
	return uint64(n), nil
}
