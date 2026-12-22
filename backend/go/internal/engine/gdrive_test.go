package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func TestGoogleDriveBaixaPastaComSubpasta(t *testing.T) {
	var pageA, pageB atomic.Int32
	server := driveFolderServer(t, &pageA, &pageB)
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("drive.google.com", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://drive.google.com/drive/folders/ROOT", DestDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "Google Drive" || !got.IsFolder || got.Filename != "Album" {
		t.Fatalf("item: %+v", got)
	}
	if got.IdentityKey != "gdrive::https://drive.google.com/drive/folders/ROOT::folder::" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	// O primeiro GET descobre se a resposta já é o arquivo. O segundo grava.
	// O Rust faz as duas chamadas em resolve_download_url e no download.
	if pageA.Load() != 2 || pageB.Load() != 2 {
		t.Fatalf("páginas a=%d b=%d", pageA.Load(), pageB.Load())
	}
	bodyA, err := os.ReadFile(got.DestPath + "/a.bin")
	bodyB, errB := os.ReadFile(got.DestPath + "/extra/b.bin")
	if err != nil || errB != nil || string(bodyA) != "aaaa" || string(bodyB) != "bbbb" {
		t.Fatalf("arquivos %q %q %v %v", bodyA, bodyB, err, errB)
	}
}

func TestGoogleDrivePastaBaixaSoOMarcadoEPulaOPronto(t *testing.T) {
	var pageA, pageB atomic.Int32
	server := driveFolderServer(t, &pageA, &pageB)
	defer server.Close()

	dest := t.TempDir()
	if err := os.MkdirAll(dest+"/Album/extra", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest+"/Album/extra/b.bin", []byte("bbbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := New(openEngineDB(t), 1)
	service.setAPIBase("drive.google.com", server.URL)
	page := "https://drive.google.com/file/d/b/view"
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://drive.google.com/drive/folders/ROOT", DestDir: dest,
		SelectedChildren: []string{page},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if pageA.Load() != 0 || pageB.Load() != 0 {
		t.Fatalf("não devia abrir página de arquivo pronto: a=%d b=%d", pageA.Load(), pageB.Load())
	}
	if _, err := os.Stat(got.DestPath + "/a.bin"); !os.IsNotExist(err) {
		t.Fatalf("baixou o arquivo não marcado: %v", err)
	}
	if !strings.Contains(got.IdentityKey, page) {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
}

func TestGoogleDriveCotaNaoGravaHTML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/uc" {
			fmt.Fprintf(w, `<html><form id="download-form" action="http://%s/bytes"><input type="hidden" name="id" value="abc123"></form></html>`, r.Host)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><p class="uc-error-caption">Quota exceeded</p></html>`))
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
	waitStatus(t, service, item.ID, "rate_limited")
	got := mustItem(t, service, item.ID)
	if got.Error == nil || !strings.Contains(*got.Error, "cota pública") {
		t.Fatalf("erro: %+v", got)
	}
	if _, err := os.Stat(got.DestPath); !os.IsNotExist(err) {
		body, _ := os.ReadFile(got.DestPath)
		t.Fatalf("gravou a página: %q %v", body, err)
	}
}

func driveFolderServer(t *testing.T, pageA, pageB *atomic.Int32) *httptest.Server {
	t.Helper()
	root := drivePage("Album - Google Drive", `[[["a",["x"],"a.bin","text/plain",0,null,0,0,0,0,0,null,null,4],["sub",["x"],"extra","application/vnd.google-apps.folder",0,null,0,0,0,0,0,null,null,0]]]`)
	sub := drivePage("extra", `[[["b",["x"],"b.bin","text/plain",0,null,0,0,0,0,0,null,null,4]]]`)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/drive/folders/ROOT":
			_, _ = w.Write([]byte(root))
		case r.URL.Path == "/drive/folders/sub":
			_, _ = w.Write([]byte(sub))
		case r.URL.Path == "/uc" && r.URL.Query().Get("id") == "a":
			pageA.Add(1)
			writeDriveBytes(w, "a.bin", "aaaa")
		case r.URL.Path == "/uc" && r.URL.Query().Get("id") == "b":
			pageB.Add(1)
			writeDriveBytes(w, "b.bin", "bbbb")
		default:
			http.NotFound(w, r)
		}
	}))
}

func drivePage(title, ivd string) string {
	return "<title>" + title + "</title>window['_DRIVE_ivd'] = '" + ivd + "';"
}

func writeDriveBytes(w http.ResponseWriter, name, body string) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	_, _ = w.Write([]byte(body))
}
