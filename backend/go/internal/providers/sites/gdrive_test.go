package sites

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestGDriveMatchesEPasta(t *testing.T) {
	p := GDriveProvider{}
	tests := []struct {
		name   string
		url    string
		match  bool
		folder bool
		id     string
	}{
		{name: "arquivo /file/d", url: "https://drive.google.com/file/d/abc/view", match: true, id: "abc"},
		{name: "arquivo /open", url: "https://drive.google.com/open?id=abc", match: true, id: "abc"},
		{name: "arquivo /uc", url: "https://drive.google.com/uc?id=abc&export=download", match: true, id: "abc"},
		{name: "pasta com query", url: "https://drive.google.com/drive/folders/1P6BHkRSXsfF2pCPi4ZlJ18GBtlODhX5Y?usp=sharing", match: true, folder: true, id: "1P6BHkRSXsfF2pCPi4ZlJ18GBtlODhX5Y"},
		{name: "host falso", url: "https://drive.google.com.evil.com/file/d/abc", match: false},
		{name: "outro host", url: "https://exemplo.com/drive.google.com/file/d/abc", match: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if p.Matches(tc.url) != tc.match || p.IsFolderURL(tc.url) != tc.folder {
				t.Fatalf("matches=%v pasta=%v", p.Matches(tc.url), p.IsFolderURL(tc.url))
			}
			if !tc.match {
				return
			}
			got := ""
			if tc.folder {
				if id := p.ExtractFolderID(tc.url); id != nil {
					got = *id
				}
			} else if id := p.ExtractID(tc.url); id != nil {
				got = *id
			}
			if got != tc.id {
				t.Fatalf("id %q, esperado %q", got, tc.id)
			}
		})
	}
}

func TestGDriveResolve(t *testing.T) {
	p := GDriveProvider{}
	tests := []struct {
		name string
		url  string
		run  func(t *testing.T, p GDriveProvider, rawURL string)
	}{
		{name: "arquivo binário", url: "https://drive.google.com/file/d/bin/view", run: checkGDriveBinary},
		{name: "arquivo grande confirma", url: "https://drive.google.com/uc?id=big&export=download", run: checkGDriveConfirm},
		{name: "url de arquivo inválida", url: "https://drive.google.com/drive/my-drive", run: checkGDriveFileURL},
		{name: "confirmação ausente", url: "https://drive.google.com/file/d/sem/view", run: checkGDriveNoConfirm},
		{name: "pasta recursiva", url: "https://drive.google.com/drive/folders/ROOT?usp=sharing", run: checkGDriveFolder},
		{name: "linha curta do ivd", url: "https://drive.google.com/drive/folders/CURTA", run: checkGDriveShortRow},
		{name: "pasta sem título", url: "https://drive.google.com/drive/folders/SEMTITULO", run: checkGDriveNoTitle},
		{name: "url de pasta inválida", url: "https://drive.google.com/drive/folders/", run: checkGDriveBadFolder},
		{name: "pasta sem metadados", url: "https://drive.google.com/drive/folders/SEMIVD", run: checkGDriveNoIVD},
		{name: "lista ilegível", url: "https://drive.google.com/drive/folders/LISTA", run: checkGDriveBadList},
		{name: "pasta vazia", url: "https://drive.google.com/drive/folders/VAZIA", run: checkGDriveEmpty},
		{name: "subpasta vazia aborta", url: "https://drive.google.com/drive/folders/COMVAZIA", run: checkGDriveEmptyChild},
		{name: "ciclo sem arquivo", url: "https://drive.google.com/drive/folders/CICLO", run: checkGDriveCycle},
		{name: "pasta http erro", url: "https://drive.google.com/drive/folders/ERRO", run: checkGDriveHTTP},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.run(t, p, tc.url)
		})
	}
}

func TestGDriveFilterSelected(t *testing.T) {
	p := GDriveProvider{}
	page := "https://drive.google.com/file/d/a/view"
	files := []GDriveFile{{Name: "a.bin", PageURL: page}, {Name: "b.bin", PageURL: "https://drive.google.com/file/d/b/view"}}
	tests := []struct {
		name     string
		selected []string
		want     int
		wantErr  string
	}{
		{name: "sem marca baixa tudo", want: 2},
		{name: "marca acha a pageURL", selected: []string{page}, want: 1},
		{name: "marca desconhecida", selected: []string{"https://drive.google.com/file/d/nao/view"}, wantErr: "Itens selecionados não encontrados na pasta do Google Drive"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.FilterSelected(files, tc.selected)
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("erro %v", err)
				}
				return
			}
			if err != nil || len(got) != tc.want {
				t.Fatalf("filtro %+v %v", got, err)
			}
			if tc.want == 1 && got[0].PageURL != page {
				t.Fatalf("page %s", got[0].PageURL)
			}
		})
	}
}

func checkGDriveBinary(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	srv, client := gdriveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/uc" || r.URL.Query().Get("id") != "bin" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("arquivo sem User-Agent")
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="foto:1.bin"`)
		w.Header().Set("Content-Length", "4")
		_, _ = w.Write([]byte("abcd"))
	})
	got, err := p.Resolve(context.Background(), client, rawURL, srv.URL)
	if err != nil || got.Folder || got.Title != "foto_1.bin" || len(got.Files) != 1 {
		t.Fatalf("resolve %+v %v", got, err)
	}
	file := got.Files[0]
	if file.Name != "foto_1.bin" || file.Size != 4 || file.FetchURL != srv.URL+"/uc?export=download&id=bin" {
		t.Fatalf("arquivo %+v", file)
	}
	if file.PageURL != "https://drive.google.com/file/d/bin/view" {
		t.Fatalf("page %s", file.PageURL)
	}
}

func checkGDriveConfirm(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	const html = `<span class="uc-name-size"><a href="/open?id=big">arquivo:grande.mkv</a> (2.5G)</span> is too large
<form id="download-form" action="https://drive.usercontent.google.com/download">
<input type="hidden" name="id" value="big">
<input type="hidden" name="export" value="download">
<input type="hidden" name="confirm" value="t">
<input type="hidden" name="uuid" value="uuid-123">
</form>`
	srv, client := gdriveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, html)
	})
	got, err := p.Resolve(context.Background(), client, rawURL, srv.URL)
	if err != nil || got.Title != "arquivo_grande.mkv" || len(got.Files) != 1 {
		t.Fatalf("confirma %+v %v", got, err)
	}
	fetch := got.Files[0].FetchURL
	for _, part := range []string{"drive.usercontent.google.com/download", "id=big", "export=download", "confirm=t", "uuid=uuid-123"} {
		if !strings.Contains(fetch, part) {
			t.Fatalf("link %s sem %s", fetch, part)
		}
	}
	if got.Files[0].Size != uint64(2.5*1024*1024*1024) {
		t.Fatalf("tamanho %d", got.Files[0].Size)
	}
}

func checkGDriveFileURL(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	_, err := p.Resolve(context.Background(), gdriveBlockedClient(t), rawURL, "http://127.0.0.1:9")
	if err == nil || err.Error() != "URL do Google Drive inválida" {
		t.Fatalf("url: %v", err)
	}
}

func checkGDriveNoConfirm(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	srv, client := gdriveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<html><title>x</title></html>")
	})
	_, err := p.Resolve(context.Background(), client, rawURL, srv.URL)
	if err == nil || err.Error() != "Google Drive não expôs o link final de confirmação" {
		t.Fatalf("confirma: %v", err)
	}
}

func checkGDriveFolder(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	var hits []string
	root := driveHTML("Meu:Album - Google Drive", ivdList(
		ivdRow("file1", "Movie.mkv", "video/x-matroska", 12345),
		ivdRow("sub", "Sub:pasta", GDriveFolderMime, 0),
		ivdRow("dup1", "1.jpeg", "image/jpeg", 10),
		ivdRow("dup2", "1.jpeg", "image/jpeg", 11),
	))
	sub := driveHTML("Sub", ivdList(
		ivdRow("file9", "dentro.txt", "text/plain", 7),
		ivdRow("mais", "Mais", GDriveFolderMime, 0),
		ivdRow("ROOT", "DeNovo", GDriveFolderMime, 0),
	))
	mais := driveHTML("Mais", ivdList(ivdRow("fileA", "a.txt", "text/plain", 3)))
	srv, client := gdriveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path+"?"+r.URL.RawQuery)
		if len(hits) > 8 {
			http.Error(w, "loop", http.StatusTooManyRequests)
			return
		}
		if r.Header.Get("User-Agent") == "" {
			t.Errorf("pasta sem User-Agent")
		}
		switch {
		case r.URL.Path == "/drive/folders/ROOT":
			_, _ = io.WriteString(w, root)
		case r.URL.Path == "/drive/folders/sub":
			_, _ = io.WriteString(w, sub)
		case r.URL.Path == "/drive/folders/mais":
			_, _ = io.WriteString(w, mais)
		case r.URL.Path == "/uc" && r.URL.Query().Get("id") == "file1":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="Movie.mkv"`)
			w.Header().Set("Content-Length", "3")
			_, _ = w.Write([]byte("xyz"))
		default:
			http.NotFound(w, r)
		}
	})
	got, err := p.Resolve(context.Background(), client, rawURL, srv.URL)
	if err != nil || !got.Folder || got.Title != "Meu_Album" || len(got.Files) != 5 {
		t.Fatalf("pasta %+v %v hits=%v", got, err, hits)
	}
	want := []GDriveFile{
		{Name: "Movie.mkv", RelPath: "Movie.mkv", Size: 12345, Mime: "video/x-matroska", PageURL: "https://drive.google.com/file/d/file1/view"},
		{Name: "1.jpeg", RelPath: "1.jpeg", Size: 10, Mime: "image/jpeg", PageURL: "https://drive.google.com/file/d/dup1/view"},
		{Name: "1 (2).jpeg", RelPath: "1 (2).jpeg", Size: 11, Mime: "image/jpeg", PageURL: "https://drive.google.com/file/d/dup2/view"},
		{Name: "dentro.txt", RelPath: "Sub:pasta/dentro.txt", Size: 7, Mime: "text/plain", PageURL: "https://drive.google.com/file/d/file9/view"},
		{Name: "a.txt", RelPath: "Sub:pasta/Mais/a.txt", Size: 3, Mime: "text/plain", PageURL: "https://drive.google.com/file/d/fileA/view"},
	}
	for i, file := range want {
		if got.Files[i] != file {
			t.Fatalf("filho %d\n got %+v\nwant %+v", i, got.Files[i], file)
		}
	}
	if strings.Contains(strings.Join(hits, " "), "drive.google.com") {
		t.Fatalf("saiu do teste: %v", hits)
	}
	rootHits := 0
	for _, hit := range hits {
		if strings.HasPrefix(hit, "/drive/folders/ROOT") {
			rootHits++
		}
	}
	if rootHits != 1 {
		t.Fatalf("ciclo releu a raiz: %v", hits)
	}
	kept, err := p.FilterSelected(got.Files, []string{want[0].PageURL, want[4].PageURL})
	if err != nil || len(kept) != 2 || kept[0].Name != "Movie.mkv" || kept[1].RelPath != "Sub:pasta/Mais/a.txt" {
		t.Fatalf("seleção %+v %v", kept, err)
	}
	name, size, fetch, err := p.PlanDownload(context.Background(), client, want[0].PageURL, srv.URL)
	if err != nil || name != "Movie.mkv" || size != 3 || fetch != srv.URL+"/uc?export=download&id=file1" {
		t.Fatalf("tarde %s %d %s %v", name, size, fetch, err)
	}
}

func checkGDriveShortRow(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	html := driveHTML("Curta", `[[["curto",["x"],"curto.bin"]]]`)
	srv, client := gdriveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, html)
	})
	got, err := p.Resolve(context.Background(), client, rawURL, srv.URL)
	if err != nil || len(got.Files) != 1 || got.Files[0].Name != "curto.bin" || got.Files[0].Size != 0 || got.Files[0].Mime != "" {
		t.Fatalf("curta %+v %v", got, err)
	}
	if got.Files[0].PageURL != "https://drive.google.com/file/d/curto/view" || got.Files[0].FetchURL != "" {
		t.Fatalf("page %+v", got.Files[0])
	}
}

func checkGDriveNoTitle(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	html := `<html>window['_DRIVE_ivd'] = '` + ivdList(ivdRow("f", "a.bin", "text/plain", 1)) + `';</html>`
	srv, client := gdriveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, html)
	})
	got, err := p.Resolve(context.Background(), client, rawURL, srv.URL)
	if err != nil || got.Title != "gdrive_SEMTITULO" || len(got.Files) != 1 || got.Files[0].FetchURL != "" {
		t.Fatalf("sem título %+v %v", got, err)
	}
}

func checkGDriveBadFolder(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	_, err := p.Resolve(context.Background(), gdriveBlockedClient(t), rawURL, "http://127.0.0.1:9")
	want := "URL de pasta do Google Drive inválida: " + rawURL
	if err == nil || err.Error() != want {
		t.Fatalf("pasta: %v", err)
	}
}

func checkGDriveNoIVD(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	expectGDriveFolderErr(t, p, rawURL, "<title>Album</title>", "Google Drive não retornou metadados da pasta pública")
}

func checkGDriveBadList(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	expectGDriveFolderErr(t, p, rawURL, driveHTML("Album", "[]"), "Google Drive não retornou a lista de arquivos da pasta")
}

func checkGDriveEmpty(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	expectGDriveFolderErr(t, p, rawURL, driveHTML("Album", "[[]]"), "Pasta do Google Drive vazia ou sem arquivos acessíveis")
}

func checkGDriveEmptyChild(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	root := driveHTML("Album", ivdList(
		ivdRow("file1", "Movie.mkv", "video/x-matroska", 4),
		ivdRow("vazia", "Vazia", GDriveFolderMime, 0),
	))
	srv, client := gdriveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/drive/folders/vazia" {
			_, _ = io.WriteString(w, driveHTML("Vazia", "[[]]"))
			return
		}
		_, _ = io.WriteString(w, root)
	})
	_, err := p.Resolve(context.Background(), client, rawURL, srv.URL)
	if err == nil || err.Error() != "Pasta do Google Drive vazia ou sem arquivos acessíveis" {
		t.Fatalf("subpasta: %v", err)
	}
}

func checkGDriveCycle(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	html := driveHTML("Album", ivdList(ivdRow("CICLO", "Eu", GDriveFolderMime, 0)))
	expectGDriveFolderErr(t, p, rawURL, html, "Pasta do Google Drive vazia ou sem arquivos acessíveis")
}

func checkGDriveHTTP(t *testing.T, p GDriveProvider, rawURL string) {
	t.Helper()
	srv, client := gdriveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nao", http.StatusNotFound)
	})
	_, err := p.Resolve(context.Background(), client, rawURL, srv.URL)
	if err == nil || err.Error() != "Google Drive respondeu 404 Not Found" {
		t.Fatalf("http: %v", err)
	}
}

func expectGDriveFolderErr(t *testing.T, p GDriveProvider, rawURL, html, want string) {
	t.Helper()
	srv, client := gdriveTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, html)
	})
	_, err := p.Resolve(context.Background(), client, rawURL, srv.URL)
	if err == nil || err.Error() != want {
		t.Fatalf("erro %v, esperado %s", err, want)
	}
}

func driveHTML(title, ivd string) string {
	return "<title>" + title + "</title>window['_DRIVE_ivd'] = '" + ivd + "';"
}

func ivdList(rows ...string) string {
	return "[[" + strings.Join(rows, ",") + "]]"
}

func ivdRow(id, name, mime string, size int) string {
	return fmt.Sprintf(`["%s",["x"],"%s","%s",0,null,0,0,0,0,0,null,null,%d]`, id, name, mime, size)
}

func gdriveTestServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	base, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	inner := srv.Client().Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != base.Host {
			return nil, fmt.Errorf("não deve sair do teste: %s", r.URL)
		}
		return inner.RoundTrip(r)
	})}
	return srv, client
}

func gdriveBlockedClient(t *testing.T) *http.Client {
	t.Helper()
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Errorf("não devia pedir a rede: %s", r.URL)
		return nil, fmt.Errorf("não deve sair do teste: %s", r.URL)
	})}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
