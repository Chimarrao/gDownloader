package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/db/migrations"
)

func TestBaixaArquivoLocalPausaERetoma(t *testing.T) {
	payload := bytes.Repeat([]byte("abcdef"), 20_000)
	release := make(chan struct{})
	var served atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		served.Add(1)
		start := 0
		if header := r.Header.Get("Range"); header != "" {
			fmt.Sscanf(header, "bytes=%d-", &start)
		}
		w.Header().Set("Accept-Ranges", "bytes")
		if start > 0 {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[start:])
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write(payload[:4096])
		if flusher != nil {
			flusher.Flush()
		}
		select {
		case <-release:
			_, _ = w.Write(payload[4096:])
		case <-r.Context().Done():
		}
	}))
	defer server.Close()

	database := openEngineDB(t)
	service := New(database, 1)
	dir := t.TempDir()
	name := "arquivo.bin"
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.URL + "/arquivo.bin", DestDir: dir, Filename: &name,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "downloading")
	if err := service.Pause(item.ID); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "paused")
	close(release)
	if err := service.Resume(item.ID); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")

	got, err := HashFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	if got != hex.EncodeToString(sum[:]) {
		t.Fatalf("arquivo diferente do que o servidor enviou")
	}
	if served.Load() < 2 {
		t.Fatalf("retomada não pediu o resto, pedidos=%d", served.Load())
	}
}

func waitStatus(t *testing.T, service *Service, id, status string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, item := range service.List() {
			if item.ID == id && item.Status == status {
				return
			}
		}
		time.Sleep(15 * time.Millisecond)
	}
	for _, item := range service.List() {
		if item.ID == id {
			e := ""
			if item.Error != nil {
				e = *item.Error
			}
			t.Fatalf("não chegou em %s: status=%s erro=%s bytes=%d", status, item.Status, e, item.BytesDownloaded)
		}
	}
	t.Fatalf("não chegou em %s", status)
}

func openEngineDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "fila.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := migrations.Run(database); err != nil {
		t.Fatal(err)
	}
	return database
}
