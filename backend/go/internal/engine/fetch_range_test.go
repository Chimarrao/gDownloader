package engine

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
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
