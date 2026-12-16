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

// decodeJSON (9 linhas) implementa decodeJSON (9 linhas) no pacote engine, conforme o contrato de record.go.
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

// loadStored (18 linhas) implementa loadStored (18 linhas) no pacote engine, conforme o contrato de record.go.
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

// collectItems (17 linhas) implementa collectItems (17 linhas) no pacote engine, conforme o contrato de record.go.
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

// scanItem (66 linhas) implementa scanItem (66 linhas) no pacote engine, conforme o contrato de record.go.
func scanItem(rows *sql.Rows) (Item, error) {
	var item Item
	var (
		size, downloaded, created, retries, maxRetries, limitKib, parts int64
		priority, isFolder, pinned, autoTor, torRequired                int64
		started, completed, lastProgress, retryAt, duration             sql.NullInt64
		children, selected, hash, route                                 sql.NullString
		captchaType, captchaSite, captchaPage, captchaToken             sql.NullString
		packageID, errorText, errorKind                                 sql.NullString
		thumbnailURL, thumbnailData, channelName, channelThumb          sql.NullString
	)
	err := rows.Scan(
		&item.ID, &item.URL, &item.Provider, &item.IdentityKey, &item.Filename, &item.DestPath,
		&size, &downloaded, &item.Status, &isFolder, &children, &retries, &maxRetries, &limitKib,
		&parts, &selected, &hash, &retryAt,
		&captchaType, &captchaSite, &captchaPage, &captchaToken, &errorText, &errorKind,
		&priority, &created, &started, &completed, &lastProgress,
		&pinned, &packageID, &route, &duration,
		&thumbnailURL, &thumbnailData, &channelName, &channelThumb,
		&autoTor, &torRequired,
	)
	if err != nil {
		return Item{}, fmt.Errorf("ler linha de download do motor: %w", err)
	}
	item.Size = uint64(size)
	item.BytesDownloaded = uint64(downloaded)
	item.IsFolder = isFolder != 0
	item.RetryCount = uint32(retries)
	item.MaxRetries = uint32(maxRetries)
	item.SpeedLimitKib = uint64(limitKib)
	item.ParallelParts = uint32(parts)
	item.Priority = int32(priority)
	item.CreatedAt = uint64(created)
	item.StartedAt = nullableUint(started)
	item.CompletedAt = nullableUint(completed)
	item.LastProgressAt = nullableUint(lastProgress)
	item.RetryAt = nullableUint(retryAt)
	item.DurationSecs = nullableUint(duration)
	item.Pinned = pinned != 0
	item.AutoTorOnLimit = autoTor != 0
	item.TorRequired = torRequired != 0
	item.PackageID = nullableString(packageID)
	item.Error = nullableString(errorText)
	item.ErrorKind = nullableString(errorKind)
	item.CaptchaType = nullableString(captchaType)
	item.CaptchaSiteKey = nullableString(captchaSite)
	item.CaptchaPageURL = nullableString(captchaPage)
	item.CaptchaToken = nullableString(captchaToken)
	item.ThumbnailURL = nullableString(thumbnailURL)
	item.ThumbnailData = nullableString(thumbnailData)
	item.ChannelName = nullableString(channelName)
	item.ChannelThumbnailURL = nullableString(channelThumb)
	if err := decodeJSON(children, &item.Children); err != nil {
		return Item{}, err
	}
	if err := decodeJSON(selected, &item.SelectedChildren); err != nil {
		return Item{}, err
	}
	if err := decodeJSON(hash, &item.ExpectedHash); err != nil {
		return Item{}, err
	}
	if err := decodeJSON(route, &item.NetworkRoute); err != nil {
		return Item{}, err
	}
	return item, nil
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
