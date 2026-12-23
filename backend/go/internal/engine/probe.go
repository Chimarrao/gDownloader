package engine

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

type probeResult struct {
	size         uint64
	ranges       bool
	etag         string
	lastModified string
}

// probeTransfer tenta HEAD para descobrir tamanho, ETag, Last-Modified e se o
// servidor aceita Range; se o HEAD falhar, responder 405 ou status >= 400, cai
// para a sonda com GET Range bytes=0-0.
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

// probeRange faz um GET pedindo só o primeiro byte (Range bytes=0-0) para
// descobrir tamanho e suporte a Range quando o HEAD não serve; status >= 400
// vira erro com o status do servidor.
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
		if err := hostWaitError(resp); err != nil {
			return probeResult{}, err
		}
		return probeResult{}, fmt.Errorf("sondar %s: %s", rawURL, resp.Status)
	}
	return readProbe(resp), nil
}

// readProbe extrai ETag e Last-Modified e calcula o tamanho pelo Content-Length
// ou pelo total de Content-Range; marca ranges quando há Accept-Ranges: bytes
// ou a resposta é 206 Partial Content.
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
