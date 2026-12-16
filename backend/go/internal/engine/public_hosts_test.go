package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestGoogleDriveBaixaPelaConfirmacao(t *testing.T) {
	payload := []byte("drive-ok")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/uc":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, `<html><span class="uc-name-size"><a href="/x">foto.bin</a></span>
<form id="download-form" action="http://%s/bytes"><input type="hidden" name="confirm" value="t"></form></html>`, r.Host)
		case r.URL.Path == "/bytes":
			if r.URL.Query().Get("confirm") != "t" {
				http.Error(w, "sem confirm", http.StatusForbidden)
				return
			}
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("drive.google.com", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://drive.google.com/file/d/abc123/view", DestDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "Google Drive" || got.Filename != "foto.bin" {
		t.Fatalf("item: %+v", got)
	}
	if got.IdentityKey != "gdrive::https://drive.google.com/file/d/abc123/view::file::" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	body, err := os.ReadFile(got.DestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != string(payload) {
		t.Fatalf("arquivo: %q", body)
	}

	_, err = service.Add(context.Background(), AddRequest{
		URL: "https://drive.google.com/drive/folders/pasta", DestDir: t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "pasta") {
		t.Fatalf("pasta: %v", err)
	}
}

func TestOneDrivePublicoBaixaComDownload(t *testing.T) {
	payload := []byte("onedrive-ok")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("download") != "1" {
			http.Error(w, "sem download", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="foto.bin"`)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("onedrive.live.com", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://onedrive.live.com/personal/foto.bin", DestDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "OneDrive" || got.Filename != "foto.bin" {
		t.Fatalf("item: %+v", got)
	}
	if got.IdentityKey != "onedrive::https://onedrive.live.com/personal/foto.bin::file::" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	body, err := os.ReadFile(got.DestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != string(payload) {
		t.Fatalf("arquivo: %q", body)
	}
}
