package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// encodeJSON guarda um valor no texto que o Rust também grava.
// Nil vira NULL no SQLite. O leitor aceita NULL e o texto "null".
func encodeJSON(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if string(raw) == "null" {
		return nil, nil
	}
	return string(raw), nil
}

// decodeJSON desserializa uma coluna JSON nullable em dest; NULL, vazio ou o
// texto "null" não alteram dest, e JSON inválido devolve erro com a origem.
func decodeJSON(raw sql.NullString, dest any) error {
	if !raw.Valid || raw.String == "" || raw.String == "null" {
		return nil
	}
	if err := json.Unmarshal([]byte(raw.String), dest); err != nil {
		return fmt.Errorf("ler json do download: %w", err)
	}
	return nil
}

const downloadSelectColumns = `
	id, url, provider, identity_key, filename, dest_path, size, bytes_downloaded,
	status, is_folder, children_json, retry_count, max_retries, speed_limit_kib,
	parallel_parts, selected_children_json, expected_hash_json, retry_at,
	captcha_type, captcha_sitekey, captcha_page_url, captcha_token, error, error_kind,
	priority, created_at, started_at, completed_at, last_progress_at,
	COALESCE(pinned, 0), package_id, network_route_json, duration_secs,
	thumbnail_url, thumbnail_data, channel_name, channel_thumbnail_url,
	COALESCE(auto_tor_on_limit, 0), COALESCE(tor_required, 0)`

// loadItems lê do banco os downloads dos providers pedidos.
// Quem estava baixando quando o processo morreu volta pendente, para o
// agendador retomar do arquivo parcial.
func loadItems(ctx context.Context, database *sql.DB, providerNames []string) ([]Item, error) {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(providerNames)), ",")
	args := make([]any, len(providerNames))
	for index, name := range providerNames {
		args[index] = name
	}
	rows, err := database.QueryContext(ctx, `
		SELECT `+downloadSelectColumns+`
		FROM downloads
		WHERE provider IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("ler downloads do motor: %w", err)
	}
	defer rows.Close()
	return collectItems(rows, true)
}

// loadStored lê um único download pelo id no SQLite sem rebaixar estados
// ativos; devolve erro quando a consulta falha ou quando a linha não existe.
func loadStored(ctx context.Context, database *sql.DB, id string) (Item, error) {
	rows, err := database.QueryContext(ctx, `
		SELECT `+downloadSelectColumns+`
		FROM downloads
		WHERE id = ?`, id)
	if err != nil {
		return Item{}, fmt.Errorf("ler download %s: %w", id, err)
	}
	defer rows.Close()
	items, err := collectItems(rows, false)
	if err != nil {
		return Item{}, err
	}
	if len(items) == 0 {
		return Item{}, fmt.Errorf("download %s não está no banco", id)
	}
	return items[0], nil
}

// collectItems percorre as linhas chamando scanItem e, quando resumeInterrupted
// é true (restauração), converte downloading/verifying em pending para que o
// agendador retome do parcial; erro de iteração é embrulhado para o chamador.
func collectItems(rows *sql.Rows, resumeInterrupted bool) ([]Item, error) {
	var items []Item
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		if resumeInterrupted && (item.Status == "downloading" || item.Status == "verifying") {
			item.Status = "pending"
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("ler downloads do motor: %w", err)
	}
	return items, nil
}

// scannedItem separa os valores crus da linha (inteiros 0/1, timestamps e
// textos nullable) dos campos já convertidos de Item antes de buildItem.
type scannedItem struct {
	item                                                   Item
	size, downloaded, created                              int64
	retries, maxRetries, limitKib, parts                   int64
	priority, isFolder, pinned, autoTor, torRequired       int64
	started, completed, lastProgress, retryAt, duration    sql.NullInt64
	children, selected, hash, route                        sql.NullString
	captchaType, captchaSite, captchaPage, captchaToken    sql.NullString
	packageID, errorText, errorKind                        sql.NullString
	thumbnailURL, thumbnailData, channelName, channelThumb sql.NullString
}

// scanItem lê as 38 colunas de downloadSelectColumns na ordem exata da query
// para scannedItem e delega a conversão de tipos e JSONs a buildItem.
func scanItem(rows *sql.Rows) (Item, error) {
	var s scannedItem
	err := rows.Scan(
		&s.item.ID, &s.item.URL, &s.item.Provider, &s.item.IdentityKey, &s.item.Filename, &s.item.DestPath,
		&s.size, &s.downloaded, &s.item.Status, &s.isFolder, &s.children, &s.retries, &s.maxRetries, &s.limitKib,
		&s.parts, &s.selected, &s.hash, &s.retryAt,
		&s.captchaType, &s.captchaSite, &s.captchaPage, &s.captchaToken, &s.errorText, &s.errorKind,
		&s.priority, &s.created, &s.started, &s.completed, &s.lastProgress,
		&s.pinned, &s.packageID, &s.route, &s.duration,
		&s.thumbnailURL, &s.thumbnailData, &s.channelName, &s.channelThumb,
		&s.autoTor, &s.torRequired,
	)
	if err != nil {
		return Item{}, fmt.Errorf("ler linha de download do motor: %w", err)
	}
	return buildItem(s)
}

// buildItem converte os inteiros e textos nullable de scannedItem nos campos
// tipados de Item (uint64, uint32, ponteiros) e decodifica os quatro JSONs
// armazenados (filhos, seleção, hash e rota).
func buildItem(s scannedItem) (Item, error) {
	item := s.item
	item.Size = uint64(s.size)
	item.BytesDownloaded = uint64(s.downloaded)
	item.IsFolder = s.isFolder != 0
	item.RetryCount = uint32(s.retries)
	item.MaxRetries = uint32(s.maxRetries)
	item.SpeedLimitKib = uint64(s.limitKib)
	item.ParallelParts = uint32(s.parts)
	item.Priority = int32(s.priority)
	item.CreatedAt = uint64(s.created)
	item.StartedAt = nullableUint(s.started)
	item.CompletedAt = nullableUint(s.completed)
	item.LastProgressAt = nullableUint(s.lastProgress)
	item.RetryAt = nullableUint(s.retryAt)
	item.DurationSecs = nullableUint(s.duration)
	item.Pinned = s.pinned != 0
	item.AutoTorOnLimit = s.autoTor != 0
	item.TorRequired = s.torRequired != 0
	item.PackageID = nullableString(s.packageID)
	item.Error = nullableString(s.errorText)
	item.ErrorKind = nullableString(s.errorKind)
	item.CaptchaType = nullableString(s.captchaType)
	item.CaptchaSiteKey = nullableString(s.captchaSite)
	item.CaptchaPageURL = nullableString(s.captchaPage)
	item.CaptchaToken = nullableString(s.captchaToken)
	item.ThumbnailURL = nullableString(s.thumbnailURL)
	item.ThumbnailData = nullableString(s.thumbnailData)
	item.ChannelName = nullableString(s.channelName)
	item.ChannelThumbnailURL = nullableString(s.channelThumb)
	if err := decodeItemJSON(&item, s.children, s.selected, s.hash, s.route); err != nil {
		return Item{}, err
	}
	return item, nil
}

// decodeItemJSON aplica decodeJSON às quatro colunas JSON do download na
// mesma ordem do Rust para que erros de formato apontem a primeira inválida.
func decodeItemJSON(item *Item, children, selected, hash, route sql.NullString) error {
	if err := decodeJSON(children, &item.Children); err != nil {
		return err
	}
	if err := decodeJSON(selected, &item.SelectedChildren); err != nil {
		return err
	}
	if err := decodeJSON(hash, &item.ExpectedHash); err != nil {
		return err
	}
	return decodeJSON(route, &item.NetworkRoute)
}

func nullableUint(value sql.NullInt64) *uint64 {
	if !value.Valid {
		return nil
	}
	converted := uint64(value.Int64)
	return &converted
}

func nullableString(value sql.NullString) *string {
	if !value.Valid || value.String == "" {
		return nil
	}
	return &value.String
}
