package engine

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gdownloader-go/internal/providers"
)

// transfer baixa a URL para dest. Com mais de uma parte e servidor que aceita
// Range, grava dest.part0, dest.part1... e junta no final. Sem Range, usa um
// fluxo só. Os nomes batem com o Rust para um parcial poder ser retomado.
func transfer(ctx context.Context, database *sql.DB, client *http.Client, rawURL, dest string, partCount uint32, headers http.Header, onProgress ProgressFunc, pace func(uint64)) (uint64, error) {
	if client == nil {
		client = &http.Client{Timeout: 0}
	}
	meta, err := probeTransfer(ctx, client, rawURL, headers)
	if err != nil || !meta.ranges || meta.size == 0 || partCount < 2 {
		return Fetch(ctx, client, rawURL, dest, onProgress, headers, pace)
	}
	parts := providers.BuildParts(meta.size, int(partCount))
	if len(parts) < 2 {
		return Fetch(ctx, client, rawURL, dest, onProgress, headers, pace)
	}
	key := providers.DirectHTTPProvider{}.DownloadKey(rawURL, dest)
	if err := dropStaleParts(ctx, database, key, dest, parts, meta.etag, meta.lastModified); err != nil {
		return 0, err
	}
	partCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var once sync.Once
	var partErr error
	var group sync.WaitGroup
	for _, part := range parts {
		group.Add(1)
		go func(part providers.PartRange) {
			defer group.Done()
			err := copyPart(partCtx, client, rawURL, partFile(dest, part.Index), part, headers, func(got uint64) {
				savePart(ctx, database, key, rawURL, meta, part, got)
				total := sumParts(dest, parts)
				if pace != nil {
					pace(total)
				}
				if onProgress != nil {
					onProgress(total, meta.size)
				}
			})
			if err != nil {
				once.Do(func() {
					partErr = err
					cancel()
				})
			}
		}(part)
	}
	group.Wait()
	if partErr != nil {
		return sumParts(dest, parts), partErr
	}
	paths := make([]string, len(parts))
	for i, part := range parts {
		paths[i] = partFile(dest, part.Index)
	}
	if err := providers.MergePartsInto(dest, paths, meta.size); err != nil {
		return sumParts(dest, parts), fmt.Errorf("juntar partes de %s: %w", dest, err)
	}
	clearParts(ctx, database, key)
	if onProgress != nil {
		onProgress(meta.size, meta.size)
	}
	return meta.size, nil
}

type probeResult struct {
	size         uint64
	ranges       bool
	etag         string
	lastModified string
}

// probeTransfer (16 linhas) implementa probeTransfer (16 linhas) no pacote engine, conforme o contrato de parts.go.
func probeTransfer(ctx context.Context, client *http.Client, rawURL string, headers http.Header) (probeResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return probeResult{}, fmt.Errorf("montar sonda: %w", err)
	}
	copyHeaders(req.Header, headers)
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode >= 400 {
		if resp != nil {
			resp.Body.Close()
		}
		return probeRange(ctx, client, rawURL, headers)
	}
	defer resp.Body.Close()
	return readProbe(resp), nil
}

// probeRange (17 linhas) implementa probeRange (17 linhas) no pacote engine, conforme o contrato de parts.go.
func probeRange(ctx context.Context, client *http.Client, rawURL string, headers http.Header) (probeResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return probeResult{}, fmt.Errorf("montar sonda: %w", err)
	}
	copyHeaders(req.Header, headers)
	req.Header.Set("Range", "bytes=0-0")
	resp, err := client.Do(req)
	if err != nil {
		return probeResult{}, fmt.Errorf("sondar %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return probeResult{}, fmt.Errorf("sondar %s: %s", rawURL, resp.Status)
	}
	return readProbe(resp), nil
}

// readProbe (16 linhas) implementa readProbe (16 linhas) no pacote engine, conforme o contrato de parts.go.
func readProbe(resp *http.Response) probeResult {
	result := probeResult{
		etag:         resp.Header.Get("ETag"),
		lastModified: resp.Header.Get("Last-Modified"),
	}
	if n, err := strconv.ParseUint(resp.Header.Get("Content-Length"), 10, 64); err == nil {
		result.size = n
	}
	if total := totalFromContentRange(resp.Header.Get("Content-Range")); total > result.size {
		result.size = total
	}
	if strings.Contains(strings.ToLower(resp.Header.Get("Accept-Ranges")), "bytes") || resp.StatusCode == http.StatusPartialContent {
		result.ranges = true
	}
	return result
}

// copyPart (57 linhas) implementa copyPart (57 linhas) no pacote engine, conforme o contrato de parts.go.
func copyPart(ctx context.Context, client *http.Client, rawURL, path string, part providers.PartRange, headers http.Header, onChunk func(uint64)) error {
	var already uint64
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		already = uint64(info.Size())
	}
	partLen := part.End - part.Start + 1
	if already >= partLen {
		onChunk(partLen)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("criar pasta da parte: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf("montar parte: %w", err)
	}
	copyHeaders(req.Header, headers)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", part.Start+already, part.End))
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("baixar parte %d: %w", part.Index, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return fmt.Errorf("parte %d respondeu %s", part.Index, resp.Status)
	}
	flags := os.O_CREATE | os.O_WRONLY
	if already > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	file, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return fmt.Errorf("abrir parte %d: %w", part.Index, err)
	}
	defer file.Close()
	buf := make([]byte, 32*1024)
	got := already
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := file.Write(buf[:n]); err != nil {
				return fmt.Errorf("gravar parte %d: %w", part.Index, err)
			}
			got += uint64(n)
			onChunk(got)
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("ler parte %d: %w", part.Index, readErr)
		}
	}
}

// savePart (16 linhas) implementa savePart (16 linhas) no pacote engine, conforme o contrato de parts.go.
func savePart(ctx context.Context, database *sql.DB, key, rawURL string, meta probeResult, part providers.PartRange, got uint64) {
	if database == nil {
		return
	}
	_, _ = database.ExecContext(ctx, `
		INSERT INTO direct_http_parts (
			download_key, part_index, url, etag, last_modified, start_byte, end_byte, bytes_downloaded, updated_at
		) VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(download_key, part_index) DO UPDATE SET
			url = excluded.url, etag = excluded.etag, last_modified = excluded.last_modified,
			start_byte = excluded.start_byte, end_byte = excluded.end_byte,
			bytes_downloaded = excluded.bytes_downloaded, updated_at = excluded.updated_at`,
		key, part.Index, rawURL, nullText(meta.etag), nullText(meta.lastModified),
		part.Start, part.End, got, time.Now().Unix(),
	)
}

// dropStaleParts (29 linhas) implementa dropStaleParts (29 linhas) no pacote engine, conforme o contrato de parts.go.
func dropStaleParts(ctx context.Context, database *sql.DB, key, dest string, parts []providers.PartRange, etag, lastModified string) error {
	if database == nil {
		return nil
	}
	rows, err := database.QueryContext(ctx, `
		SELECT etag, last_modified FROM direct_http_parts WHERE download_key = ?`, key)
	if err != nil {
		return fmt.Errorf("ler partes de %s: %w", key, err)
	}
	defer rows.Close()
	stale := false
	for rows.Next() {
		var storedEtag, storedModified sql.NullString
		if err := rows.Scan(&storedEtag, &storedModified); err != nil {
			return fmt.Errorf("ler partes de %s: %w", key, err)
		}
		if storedEtag.String != etag || storedModified.String != lastModified {
			stale = true
		}
	}
	if !stale {
		return nil
	}
	clearParts(ctx, database, key)
	for _, part := range parts {
		_ = os.Remove(partFile(dest, part.Index))
	}
	return nil
}

func clearParts(ctx context.Context, database *sql.DB, key string) {
	if database == nil {
		return
	}
	_, _ = database.ExecContext(ctx, `DELETE FROM direct_http_parts WHERE download_key = ?`, key)
}

// sumParts (10 linhas) implementa sumParts (10 linhas) no pacote engine, conforme o contrato de parts.go.
func sumParts(dest string, parts []providers.PartRange) uint64 {
	var total uint64
	for _, part := range parts {
		info, err := os.Stat(partFile(dest, part.Index))
		if err == nil && !info.IsDir() {
			total += uint64(info.Size())
		}
	}
	return total
}

func partFile(dest string, index int) string {
	return fmt.Sprintf("%s.part%d", dest, index)
}

func copyHeaders(dst, src http.Header) {
	for key, values := range src {
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

func nullText(value string) any {
	if value == "" {
		return nil
	}
	return value
}
