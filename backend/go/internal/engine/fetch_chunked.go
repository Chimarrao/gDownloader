package engine

import (
	"context"
	"fmt"
	"net/http"
	"os"
)

// fetchChunkKey guarda no contexto o tamanho do pedaço de um download em pedaços.
type fetchChunkKey struct{}

// withFetchChunk pede que o arquivo seja baixado em pedidos de `bytes` bytes (Range fechado), um depois
// do outro, em vez de um pedido aberto até o fim. 0 mantém o pedido único.
func withFetchChunk(ctx context.Context, bytes uint64) context.Context {
	if bytes == 0 {
		return ctx
	}
	return context.WithValue(ctx, fetchChunkKey{}, bytes)
}

// fetchChunkOf lê o tamanho do pedaço pedido por withFetchChunk (0 = sem pedaços).
func fetchChunkOf(ctx context.Context) uint64 {
	bytes, _ := ctx.Value(fetchChunkKey{}).(uint64)
	return bytes
}

// fetchChunked baixa o arquivo pedaço por pedaço (Range bytes=a-b), cada um num pedido. É o jeito do
// Mega: a cota gratuita por IP é checada contra o que o pedido ABRE (um GET até o fim de um arquivo de 11 GB
// leva 509 na hora quando sobram só alguns GB de cota), enquanto o navegador, que baixa em pedaços, consome
// a cota que ainda existe. Servidor que ignora o Range (200) ou o recusa (405/501) cai no pedido único.
func fetchChunked(ctx context.Context, client *http.Client, rawURL, dest string, chunk uint64, onProgress ProgressFunc, headers http.Header, pace func(uint64)) (uint64, error) {
	var done, total uint64
	if info, err := os.Stat(dest); err == nil {
		done = uint64(info.Size())
	}
	for total == 0 || done < total {
		before := done
		var err error
		var fallback bool
		if done, total, fallback, err = fetchChunk(ctx, client, rawURL, dest, done, chunk, total, onProgress, headers, pace); err != nil {
			return done, err
		}
		if fallback {
			return fetchStream(ctx, client, rawURL, dest, onProgress, headers, pace)
		}
		if done == before && total != 0 && done < total {
			return done, fmt.Errorf("o servidor não enviou nenhum byte do trecho %d-%d de %s", before, before+chunk-1, dest)
		}
		if total == 0 {
			return done, nil // 416 sem total conhecido: o arquivo já estava completo
		}
	}
	if onProgress != nil {
		onProgress(done, total)
	}
	return done, nil
}

// fetchChunk baixa UM pedaço a partir de `from` e devolve o novo total gravado e o tamanho do arquivo.
// fallback é true quando o servidor não aceita pedaços e o chamador deve baixar de uma vez.
func fetchChunk(ctx context.Context, client *http.Client, rawURL, dest string, from, chunk, knownTotal uint64, onProgress ProgressFunc, headers http.Header, pace func(uint64)) (done, total uint64, fallback bool, err error) {
	request, err := newFetchRequest(ctx, rawURL, headers, 0)
	if err != nil {
		return from, knownTotal, false, err
	}
	request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, from+chunk-1))
	resp, err := client.Do(request)
	if err != nil {
		return from, knownTotal, false, fmt.Errorf("baixar %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusRequestedRangeNotSatisfiable:
		return from, knownTotal, false, nil
	case http.StatusOK, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return from, knownTotal, true, nil
	case http.StatusPartialContent:
	default:
		return from, knownTotal, false, responseStatusError(resp)
	}
	if err := applyDownloadCheck(ctx, resp); err != nil {
		return from, knownTotal, false, err
	}
	total = totalFromContentRange(resp.Header.Get("Content-Range"))
	if total == 0 {
		total = knownTotal
	}
	file, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return from, total, false, fmt.Errorf("abrir %s: %w", dest, err)
	}
	defer file.Close()
	done, err = copyFetchBody(file, decryptedBody(ctx, resp.Body, from), dest, from, total, onProgress, pace)
	return done, total, false, err
}
