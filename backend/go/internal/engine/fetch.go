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

type downloadCheckKey struct{}

// bodyDecrypter decifra um corpo de download que chega cifrado (Mega). body é a resposta HTTP e
// offset é a posição, dentro do arquivo final, do primeiro byte dela (importa na retomada e nas
// partes, que começam no meio do arquivo).
type bodyDecrypter func(body io.Reader, offset uint64) io.Reader

type bodyDecrypterKey struct{}

// withBodyDecrypter pede ao Fetch e às partes para decifrar o que chega antes de gravar.
func withBodyDecrypter(ctx context.Context, decrypt bodyDecrypter) context.Context {
	if decrypt == nil {
		return ctx
	}
	return context.WithValue(ctx, bodyDecrypterKey{}, decrypt)
}

// decryptedBody devolve o corpo já decifrado (se o contexto pediu) ou o próprio corpo.
func decryptedBody(ctx context.Context, body io.Reader, offset uint64) io.Reader {
	if decrypt, _ := ctx.Value(bodyDecrypterKey{}).(bodyDecrypter); decrypt != nil {
		return decrypt(body, offset)
	}
	return body
}

// withDownloadCheck pede ao Fetch para olhar a resposta antes de gravar.
// O Google Drive usa isso para não salvar a página de cota como arquivo.
func withDownloadCheck(ctx context.Context, check func(*http.Response) error) context.Context {
	return context.WithValue(ctx, downloadCheckKey{}, check)
}

func applyDownloadCheck(ctx context.Context, resp *http.Response) error {
	check, _ := ctx.Value(downloadCheckKey{}).(func(*http.Response) error)
	if check == nil || resp == nil {
		return nil
	}
	return check(resp)
}

// Fetch baixa a URL para dest. Se o arquivo já existe, pede Range e continua.
// Cancelar ctx interrompe a cópia e deixa o parcial no disco para a retomada.
func Fetch(ctx context.Context, client *http.Client, rawURL, dest string, onProgress ProgressFunc, headers http.Header, pace func(uint64)) (uint64, error) {
	if client == nil {
		client = &http.Client{Timeout: 0}
	}
	if chunk := fetchChunkOf(ctx); chunk > 0 {
		return fetchChunked(ctx, client, rawURL, dest, chunk, onProgress, headers, pace)
	}
	return fetchStream(ctx, client, rawURL, dest, onProgress, headers, pace)
}

// fetchStream baixa o arquivo num pedido só (a partir do que já está no disco).
func fetchStream(ctx context.Context, client *http.Client, rawURL, dest string, onProgress ProgressFunc, headers http.Header, pace func(uint64)) (uint64, error) {
	var already uint64
	if info, err := os.Stat(dest); err == nil {
		already = uint64(info.Size())
	}
	resp, err := requestFetch(ctx, client, rawURL, headers, already)
	if err != nil {
		return already, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		return already, nil
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return already, responseStatusError(resp)
	}
	if err := applyDownloadCheck(ctx, resp); err != nil {
		return already, err
	}

	file, start, err := openFetchFile(dest, resp, already)
	if err != nil {
		return start, err
	}
	defer file.Close()

	total := fetchTotal(resp, start)
	done, err := copyFetchBody(file, decryptedBody(ctx, resp.Body, start), dest, start, total, onProgress, pace)
	if err != nil {
		return done, err
	}
	if onProgress != nil {
		onProgress(done, total)
	}
	return done, nil
}

// requestFetch faz o GET do arquivo. Servidor que recusa o Range (405 ou 501, como o BRFiles, que
// anuncia Accept-Ranges e responde "Method not allowed") não consegue retomar: o pedido é refeito
// sem Range e o arquivo recomeça do zero (openFetchFile trunca no 200).
func requestFetch(ctx context.Context, client *http.Client, rawURL string, headers http.Header, already uint64) (*http.Response, error) {
	for {
		req, err := newFetchRequest(ctx, rawURL, headers, already)
		if err != nil {
			return nil, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("baixar %s: %w", rawURL, err)
		}
		if already > 0 && (resp.StatusCode == http.StatusMethodNotAllowed || resp.StatusCode == http.StatusNotImplemented) {
			resp.Body.Close()
			already = 0
			continue
		}
		return resp, nil
	}
}

// newFetchRequest monta o GET com os cabeçalhos do provider e, quando já há
// bytes no disco, adiciona Range aberto para o servidor continuar dali.
func newFetchRequest(ctx context.Context, rawURL string, headers http.Header, already uint64) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("montar pedido: %w", err)
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if already > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", already))
	}
	return req, nil
}

// responseStatusError lê até 240 bytes do corpo de erro: mensagens especiais
// (RATE_LIMIT, CAPTCHA_REQUIRED, PREMIUM_REQUIRED, REMOVED) são repassadas como
// estão para o classificador de falhas; o resto vira o status HTTP.
func responseStatusError(resp *http.Response) error {
	if err := hostWaitError(resp); err != nil {
		return err
	}
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 240))
	text := strings.TrimSpace(string(snippet))
	if strings.HasPrefix(text, "RATE_LIMIT:") || strings.HasPrefix(text, "CAPTCHA_REQUIRED:") || strings.HasPrefix(text, "PREMIUM_REQUIRED:") || strings.HasPrefix(text, "REMOVED:") {
		return fmt.Errorf("%s", text)
	}
	return fmt.Errorf("servidor respondeu %s", resp.Status)
}

// openFetchFile abre dest no modo append para 206 (retomada) ou truncando para
// 200; devolve o already ajustado (0 quando o servidor ignorou o Range) para o
// cálculo do total e para o valor de retorno em caso de falha de abertura.
func openFetchFile(dest string, resp *http.Response, already uint64) (*os.File, uint64, error) {
	flags := os.O_CREATE | os.O_WRONLY
	if resp.StatusCode == http.StatusPartialContent {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
		already = 0
	}
	file, err := os.OpenFile(dest, flags, 0o644)
	if err != nil {
		return nil, already, fmt.Errorf("abrir %s: %w", dest, err)
	}
	return file, already, nil
}

// fetchTotal calcula o total de bytes do arquivo: em 206 usa o Content-Range
// (ou o já existente) e em 200 usa Content-Length quando presente.
func fetchTotal(resp *http.Response, already uint64) uint64 {
	if resp.StatusCode == http.StatusPartialContent {
		if n := totalFromContentRange(resp.Header.Get("Content-Range")); n > 0 {
			return n
		}
		return already
	}
	if resp.ContentLength > 0 {
		return uint64(resp.ContentLength)
	}
	return already
}

// copyFetchBody copia o corpo em blocos de 32 KiB, aplicando pace a cada bloco
// e reportando progresso no máximo a cada 100 ms; erros preservam a mensagem
// de gravação/leitura usada pelo retry.
func copyFetchBody(file *os.File, body io.Reader, dest string, done, total uint64, onProgress ProgressFunc, pace func(uint64)) (uint64, error) {
	// Gravação em blocos grandes (ver volumes.go): o buffer é descarregado ao sair, por qualquer caminho,
	// para a retomada continuar do tamanho real do arquivo.
	out := newBufferedFile(file)
	finish := func(count uint64, err error) (uint64, error) {
		if flushErr := out.Flush(); flushErr != nil && err == nil {
			err = fmt.Errorf("gravar %s: %w", dest, flushErr)
		}
		return count, err
	}
	buf := make([]byte, 128*1024)
	lastReport := time.Now()
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				return finish(done, fmt.Errorf("gravar %s: %w", dest, err))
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
			return finish(done, nil)
		}
		if readErr != nil {
			return finish(done, fmt.Errorf("ler corpo: %w", readErr))
		}
	}
}

// totalFromContentRange lê o total depois da barra em Content-Range
// (ex.: "bytes 100-199/1000") e devolve 0 se o cabeçalho não tiver esse formato.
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
