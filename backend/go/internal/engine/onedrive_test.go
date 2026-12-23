package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

const oneDriveRoot = "/personal/user/Documents/Album"

func TestOneDrivePastaBaixaArquivoESubpasta(t *testing.T) {
	server := oneDriveServer(t)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("tenant.sharepoint.com", server.URL)
	raw := "https://tenant.sharepoint.com/:f:/g/personal/user/token?e=1"
	item, err := service.Add(context.Background(), AddRequest{URL: raw, DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "OneDrive" || got.Filename != "Album" {
		t.Fatalf("item: %+v", got)
	}
	if got.IdentityKey != "onedrive::"+raw+"::folder::" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	a, err := os.ReadFile(got.DestPath + "/a.bin")
	if err != nil || string(a) != "aaaa" {
		t.Fatalf("a.bin = %q (%v)", a, err)
	}
	b, err := os.ReadFile(got.DestPath + "/extra/b.bin")
	if err != nil || string(b) != "bbbb" {
		t.Fatalf("b.bin = %q (%v)", b, err)
	}
}

func TestOneDrivePastaBaixaSoOMarcado(t *testing.T) {
	server := oneDriveServer(t)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("tenant.sharepoint.com", server.URL)
	raw := "https://tenant.sharepoint.com/:f:/g/personal/user/token"
	marked := oneDriveRoot + "/extra/b.bin"
	item, err := service.Add(context.Background(), AddRequest{
		URL: raw, DestDir: t.TempDir(), SelectedChildren: []string{marked},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.IdentityKey != "onedrive::"+raw+"::folder::"+marked {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	if _, err := os.Stat(got.DestPath + "/a.bin"); !os.IsNotExist(err) {
		t.Fatalf("a.bin não devia existir: %v", err)
	}
	body, err := os.ReadFile(got.DestPath + "/extra/b.bin")
	if err != nil || string(body) != "bbbb" {
		t.Fatalf("b.bin = %q (%v)", body, err)
	}
}

func TestOneDriveSelecaoQueNaoCasaFalha(t *testing.T) {
	server := oneDriveServer(t)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("tenant.sharepoint.com", server.URL)
	_, err := service.Add(context.Background(), AddRequest{
		URL: "https://tenant.sharepoint.com/:f:/g/personal/user/token", DestDir: t.TempDir(),
		SelectedChildren: []string{"/nao-existe"},
	})
	if err == nil || !strings.Contains(err.Error(), "pasta do OneDrive vazia ou sem arquivos selecionados") {
		t.Fatalf("erro = %v", err)
	}
}

func oneDriveServer(t *testing.T) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/:f:/") {
			http.SetCookie(w, &http.Cookie{Name: "FedAuth", Value: "anon", Path: "/"})
			target := "/personal/user/_layouts/15/onedrive.aspx?id=" + url.QueryEscape(oneDriveRoot)
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if c, err := r.Cookie("FedAuth"); err != nil || c.Value != "anon" {
			if !strings.Contains(r.Header.Get("Cookie"), "FedAuth=anon") {
				http.Error(w, "sem cookie anônimo", http.StatusUnauthorized)
				return
			}
		}
		if r.URL.Path == "/personal/user/_layouts/15/download.aspx" {
			body := map[string]string{
				oneDriveRoot + "/a.bin":       "aaaa",
				oneDriveRoot + "/extra/b.bin": "bbbb",
			}[r.URL.Query().Get("SourceUrl")]
			if body == "" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write([]byte(body))
			return
		}
		if strings.Contains(r.URL.Path, "GetFolderByServerRelativeUrl('") {
			oneDriveList(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	return server
}

func oneDriveList(w http.ResponseWriter, r *http.Request) {
	marker := "GetFolderByServerRelativeUrl('"
	i := strings.Index(r.URL.Path, marker)
	if i < 0 {
		http.NotFound(w, r)
		return
	}
	rest := r.URL.Path[i+len(marker):]
	j := strings.Index(rest, "')/")
	if j < 0 {
		http.NotFound(w, r)
		return
	}
	folder, kind := rest[:j], rest[j+len("')/"):]
	type item struct {
		Name              string `json:"Name"`
		ServerRelativeUrl string `json:"ServerRelativeUrl"`
		Length            string `json:"Length"`
	}
	var results []item
	switch {
	case folder == oneDriveRoot && kind == "Files":
		results = []item{{Name: "a.bin", ServerRelativeUrl: oneDriveRoot + "/a.bin", Length: "4"}}
	case folder == oneDriveRoot && kind == "Folders":
		results = []item{
			{Name: "Forms", ServerRelativeUrl: oneDriveRoot + "/Forms"},
			{Name: "extra", ServerRelativeUrl: oneDriveRoot + "/extra"},
		}
	case folder == oneDriveRoot+"/extra" && kind == "Files":
		results = []item{{Name: "b.bin", ServerRelativeUrl: oneDriveRoot + "/extra/b.bin", Length: "4"}}
	case folder == oneDriveRoot+"/extra" && kind == "Folders":
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json;odata=verbose")
	_ = json.NewEncoder(w).Encode(map[string]any{"d": map[string]any{"results": results}})
}
