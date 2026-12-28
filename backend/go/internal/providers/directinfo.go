package providers

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers/sites"
)

// directInfo lê um link solto (um site que nenhum provider conhece): descobre o nome, o tamanho e o
// tipo do arquivo olhando só o cabeçalho da resposta.
func directInfo(ctx context.Context, client *http.Client, _ *sql.DB, rawURL string) (models.FileInfo, error) {
	if client == nil {
		client = &http.Client{}
	}
	resp, err := probeDirect(ctx, client, rawURL)
	if err != nil {
		return models.FileInfo{}, err
	}
	defer resp.Body.Close()
	filename := filenameFromDisposition(resp.Header.Get("Content-Disposition"))
	if filename == "" {
		filename = filenameFromURL(rawURL)
	}
	info := models.FileInfo{Filename: sites.SanitizeFilename(filename, "arquivo"), Size: sizeFromHeaders(resp.Header)}
	if contentType := resp.Header.Get("Content-Type"); contentType != "" {
		info.MimeType = &contentType
	}
	return info, nil
}

// probeDirect pede o cabeçalho do arquivo, do jeito mais leve que o servidor aceitar: HEAD; se ele
// recusar, o primeiro byte (GET com Range 0-0); e por último o GET inteiro (alguns servidores ignoram
// Range). Erro HTTP (4xx/5xx) na última tentativa vira erro. Quem chama fecha o corpo da resposta.
func probeDirect(ctx context.Context, client *http.Client, rawURL string) (*http.Response, error) {
	attempts := []struct{ method, rangeHeader string }{{http.MethodHead, ""}, {http.MethodGet, "bytes=0-0"}, {http.MethodGet, ""}}
	var lastErr error
	for _, attempt := range attempts {
		request, err := http.NewRequestWithContext(ctx, attempt.method, rawURL, nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("User-Agent", sites.DefaultUserAgent)
		if attempt.rangeHeader != "" {
			request.Header.Set("Range", attempt.rangeHeader)
		}
		resp, err := client.Do(request)
		if err != nil {
			lastErr = err
			continue
		}
		if resp.StatusCode < 400 || resp.StatusCode == http.StatusPartialContent {
			return resp, nil
		}
		_ = resp.Body.Close()
		lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil, lastErr
}

// sizeFromHeaders lê o tamanho total: o número depois da barra de Content-Range ("bytes 0-0/12345")
// ou, sem ele, o Content-Length.
func sizeFromHeaders(header http.Header) uint64 {
	if _, total, found := strings.Cut(header.Get("Content-Range"), "/"); found {
		if size, err := strconv.ParseUint(strings.TrimSpace(total), 10, 64); err == nil {
			return size
		}
	}
	size, _ := strconv.ParseUint(header.Get("Content-Length"), 10, 64)
	return size
}

// filenameFromDisposition lê o nome do cabeçalho Content-Disposition (filename= e filename*=UTF-8”).
// Vazio quando não há nome.
func filenameFromDisposition(value string) string {
	for _, part := range strings.Split(value, ";") {
		key, raw, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found {
			continue
		}
		raw = strings.Trim(strings.TrimSpace(raw), "\"")
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "filename":
			if raw != "" {
				return unescapeName(raw)
			}
		case "filename*":
			return unescapeName(strings.TrimPrefix(raw, "UTF-8''"))
		}
	}
	return ""
}

// unescapeName desfaz o %XX de um nome de arquivo; se não for válido, devolve como veio.
func unescapeName(raw string) string {
	if decoded, err := url.QueryUnescape(raw); err == nil {
		return decoded
	}
	return raw
}

// filenameFromURL usa o último pedaço do caminho da URL como nome ("arquivo" se não houver).
func filenameFromURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "arquivo"
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	last := unescapeName(segments[len(segments)-1])
	if strings.TrimSpace(last) == "" {
		return "arquivo"
	}
	return last
}
