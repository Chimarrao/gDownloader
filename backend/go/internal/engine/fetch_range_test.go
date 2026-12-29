package engine

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Servidor que anuncia Accept-Ranges mas responde 405 ao Range (o BRFiles): a retomada recomeça do
// zero em vez de falhar, e o arquivo final fica inteiro.
func TestFetchRecomecaQuandoOServidorRecusaRange(t *testing.T) {
	data := teraboxContent(50_000, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			http.Error(w, "Error: Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		_, _ = w.Write(data)
	}))
	defer server.Close()
	dest := filepath.Join(t.TempDir(), "arq.bin")
	if err := os.WriteFile(dest, data[:10_000], 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := Fetch(context.Background(), nil, server.URL, dest, nil, nil, nil)
	if err != nil || got != uint64(len(data)) {
		t.Fatalf("baixou %d bytes, erro %v", got, err)
	}
	if saved, _ := os.ReadFile(dest); !bytes.Equal(saved, data) {
		t.Fatal("o arquivo não ficou igual ao original")
	}
}

// Download em pedaços (Mega): cada pedido é um Range fechado, e o arquivo sai inteiro e igual.
func TestFetchEmPedacosBaixaOArquivoInteiro(t *testing.T) {
	data := teraboxContent(5_500, 8)
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Header.Get("Range"))
		http.ServeContent(w, r, "a.bin", time.Time{}, bytes.NewReader(data))
	}))
	defer server.Close()
	dest := filepath.Join(t.TempDir(), "a.bin")
	got, err := Fetch(withFetchChunk(context.Background(), 1000), nil, server.URL, dest, nil, nil, nil)
	if err != nil || got != uint64(len(data)) {
		t.Fatalf("baixou %d bytes, erro %v", got, err)
	}
	if saved, _ := os.ReadFile(dest); !bytes.Equal(saved, data) {
		t.Fatal("o arquivo não ficou igual ao original")
	}
	if len(requests) != 6 || requests[0] != "bytes=0-999" || requests[5] != "bytes=5000-5999" {
		t.Fatalf("pedidos: %v", requests)
	}
}

// Cota estourando no meio: o pedaço que a cota não cobre leva 509 e o erro vem com o que já foi
// gravado; ao voltar, o download continua do ponto em que parou.
func TestFetchEmPedacosRetomaDepoisDeUmaCotaEstourada(t *testing.T) {
	data := teraboxContent(4_000, 9)
	var overQuota atomic.Bool
	overQuota.Store(false)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if overQuota.Load() && strings.HasPrefix(r.Header.Get("Range"), "bytes=2000-") {
			w.WriteHeader(509)
			return
		}
		http.ServeContent(w, r, "a.bin", time.Time{}, bytes.NewReader(data))
	}))
	defer server.Close()
	overQuota.Store(true)
	dest := filepath.Join(t.TempDir(), "a.bin")
	ctx := withFetchChunk(context.Background(), 1000)
	got, err := Fetch(ctx, nil, server.URL, dest, nil, nil, nil)
	if err == nil || got != 2000 {
		t.Fatalf("esperava parar em 2000 bytes com erro, veio %d bytes e erro %v", got, err)
	}
	overQuota.Store(false)
	got, err = Fetch(ctx, nil, server.URL, dest, nil, nil, nil)
	if err != nil || got != 4000 {
		t.Fatalf("a retomada baixou %d bytes, erro %v", got, err)
	}
	if saved, _ := os.ReadFile(dest); !bytes.Equal(saved, data) {
		t.Fatal("o arquivo retomado não ficou igual")
	}
}

// Servidor que ignora o Range (200) cai no pedido único.
func TestFetchEmPedacosCaiNoPedidoUnicoSeOServidorIgnoraRange(t *testing.T) {
	data := teraboxContent(3_000, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(data) }))
	defer server.Close()
	dest := filepath.Join(t.TempDir(), "a.bin")
	got, err := Fetch(withFetchChunk(context.Background(), 1000), nil, server.URL, dest, nil, nil, nil)
	if err != nil || got != 3000 {
		t.Fatalf("baixou %d bytes, erro %v", got, err)
	}
}
