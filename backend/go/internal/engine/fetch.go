package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// ProgressFunc recebe bytes já gravados e o total (0 se o servidor não disse).
type ProgressFunc func(done, total uint64)

// Fetch baixa a URL para dest. Se o arquivo já existe, pede Range e continua.
// Cancelar ctx interrompe a cópia e deixa o parcial no disco para a retomada.
func Fetch(ctx context.Context, client *http.Client, rawURL, dest string, onProgress ProgressFunc, headers http.Header, pace func(uint64)) (uint64, error) {
	if client == nil {
		client = &http.Client{Timeout: 0}
	}
	var already uint64
	if info, err := os.Stat(dest); err == nil {
		already = uint64(info.Size())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return already, fmt.Errorf("montar pedido: %w", err)
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if already > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", already))
	}
	resp, err := client.Do(req)
	if err != nil {
		return already, fmt.Errorf("baixar %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		return already, nil
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 240))
		text := strings.TrimSpace(string(snippet))
		if strings.HasPrefix(text, "RATE_LIMIT:") || strings.HasPrefix(text, "CAPTCHA_REQUIRED:") || strings.HasPrefix(text, "PREMIUM_REQUIRED:") || strings.HasPrefix(text, "REMOVED:") {
			return already, fmt.Errorf("%s", text)
		}
		return already, fmt.Errorf("servidor respondeu %s", resp.Status)
	}

	flags := os.O_CREATE | os.O_WRONLY
	if resp.StatusCode == http.StatusPartialContent {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
		already = 0
	}
	file, err := os.OpenFile(dest, flags, 0o644)
	if err != nil {
		return already, fmt.Errorf("abrir %s: %w", dest, err)
	}
	defer file.Close()

	total := already
	if resp.StatusCode == http.StatusPartialContent {
		if n := totalFromContentRange(resp.Header.Get("Content-Range")); n > 0 {
			total = n
		}
	} else if resp.ContentLength > 0 {
		total = uint64(resp.ContentLength)
	}

	buf := make([]byte, 32*1024)
	done := already
	lastReport := time.Now()
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := file.Write(buf[:n]); err != nil {
				return done, fmt.Errorf("gravar %s: %w", dest, err)
			}
			done += uint64(n)
			if pace != nil {
				pace(done)
			}
			if onProgress != nil && time.Since(lastReport) >= 100*time.Millisecond {
				onProgress(done, total)
				lastReport = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return done, fmt.Errorf("ler corpo: %w", readErr)
		}
	}
	if onProgress != nil {
		onProgress(done, total)
	}
	return done, nil
}

// totalFromContentRange (11 linhas) implementa totalFromContentRange (11 linhas) no pacote engine, conforme o contrato de fetch.go.
func totalFromContentRange(header string) uint64 {
	parts := strings.Split(header, "/")
	if len(parts) != 2 {
		return 0
	}
	n, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// HashFile devolve o SHA-256 em hex. Serve para o teste ponta a ponta.
func HashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("abrir para hash: %w", err)
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", fmt.Errorf("ler para hash: %w", err)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}
