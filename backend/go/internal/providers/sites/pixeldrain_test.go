package sites

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPixelDrainReconheceOQueORustReconhecia(t *testing.T) {
	p := PixelDrainProvider{}
	cases := []struct {
		name    string
		url     string
		matches bool
		kind    PixelDrainTargetType
		id      string
		index   int
	}{
		{name: "arquivo", url: "https://pixeldrain.com/u/AbCdEfGh", matches: true, kind: PixelDrainFile, id: "AbCdEfGh"},
		{name: "www", url: "https://www.pixeldrain.com/u/AbCdEfGh", matches: true, kind: PixelDrainFile, id: "AbCdEfGh"},
		{name: "lista com índice", url: "https://pixeldrain.com/l/B5LnKF1N#item=3", matches: true, kind: PixelDrainList, id: "B5LnKF1N", index: 3},
		{name: "índice inválido cai em zero", url: "https://pixeldrain.com/l/B5LnKF1N#item=abc&item=4", matches: true, kind: PixelDrainList, id: "B5LnKF1N", index: 4},
		{name: "host parecido não casa", url: "https://pixeldrain.com.evil.com/u/abc", matches: false},
		{name: "outro site", url: "https://mega.nz/file/abc", matches: false},
		{name: "caminho estranho casa o host e não vira alvo", url: "https://pixeldrain.com/login", matches: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if p.Matches(tc.url) != tc.matches {
				t.Fatalf("Matches de %s veio %v, esperava %v", tc.url, p.Matches(tc.url), tc.matches)
			}
			target := p.ParseTarget(tc.url)
			if !tc.matches || tc.id == "" {
				if target != nil {
					t.Fatalf("alvo de %s veio %+v, esperava nil", tc.url, target)
				}
				return
			}
			if target == nil || target.Type != tc.kind || target.ID != tc.id || target.SelectedIndex != tc.index {
				t.Fatalf("alvo de %s veio %+v, esperava %s %s índice %d", tc.url, target, tc.kind, tc.id, tc.index)
			}
		})
	}
}

func TestPixelDrainFileInfoArquivoELista(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/file/abc/info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "foto.bin", "size": 12, "mime_type": "application/octet-stream",
			})
		case "/api/list/lista":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"title": "Pacote/A",
				"files": []map[string]any{
					{"id": "a1", "name": "a.bin", "size": 4, "mime_type": "text/plain"},
					{"id": "b2", "name": "b.bin", "size": 5},
				},
			})
		case "/api/list/sem":
			_ = json.NewEncoder(w).Encode(map[string]any{"title": "vazia"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	p := PixelDrainProvider{}
	info, err := p.FileInfo(context.Background(), server.Client(), "https://pixeldrain.com/u/abc", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if info.Filename != "foto.bin" || info.Size != 12 || info.IsFolder || info.MimeType == nil || *info.MimeType != "application/octet-stream" {
		t.Fatalf("arquivo: %+v", info)
	}

	list, err := p.FileInfo(context.Background(), server.Client(), "https://pixeldrain.com/l/lista#item=1", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if list.Filename != "Pacote_A" || list.Size != 9 || !list.IsFolder || list.Children == nil || len(*list.Children) != 2 {
		t.Fatalf("lista: %+v", list)
	}
	first := (*list.Children)[0]
	if first.Filename != "a.bin" || first.SourceURL == nil || *first.SourceURL != "https://pixeldrain.com/u/a1" {
		t.Fatalf("filho: %+v", first)
	}

	_, err = p.FileInfo(context.Background(), server.Client(), "https://pixeldrain.com/login", server.URL)
	if err == nil || !strings.Contains(err.Error(), "URL do PixelDrain inválida: https://pixeldrain.com/login") {
		t.Fatalf("caminho estranho: %v", err)
	}
	empty, err := p.FileInfo(context.Background(), server.Client(), "https://pixeldrain.com/l/sem", server.URL)
	if err != nil || !empty.IsFolder || empty.Filename != "vazia" || empty.Children == nil || len(*empty.Children) != 0 {
		t.Fatalf("lista sem files: %+v %v", empty, err)
	}
	_, _, err = p.PlanList(context.Background(), server.Client(), "https://pixeldrain.com/l/sem", server.URL)
	if err == nil || err.Error() != "Lista do PixelDrain sem arquivos" {
		t.Fatalf("baixar lista sem files: %v", err)
	}
}

func TestPixelDrainPlanSeparaPaginaDaAPI(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/file/abc/info":
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "a/b.bin", "size": 3})
		case "/api/list/lista":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"title": "Pacote",
				"files": []map[string]any{
					{"id": "a1", "name": "", "size": 1},
					{"name": "sem-id.bin", "size": 2},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	p := PixelDrainProvider{}
	name, size, fetchURL, err := p.PlanDownload(context.Background(), server.Client(), "https://pixeldrain.com/u/abc", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if name != "a_b.bin" || size != 3 || fetchURL != server.URL+"/api/file/abc" {
		t.Fatalf("plano do arquivo: %s %d %s", name, size, fetchURL)
	}

	title, files, err := p.PlanList(context.Background(), server.Client(), "https://www.pixeldrain.com/l/lista", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if title != "Pacote" || len(files) != 2 {
		t.Fatalf("plano da lista: %s %+v", title, files)
	}
	if files[0].Name != "arquivo_0" || files[0].PageURL != "https://pixeldrain.com/u/a1" || files[0].FetchURL != server.URL+"/api/file/a1" {
		t.Fatalf("primeiro arquivo: %+v", files[0])
	}
	if files[1].FetchURL != "" || files[1].Name != "sem-id.bin" {
		t.Fatalf("arquivo sem id: %+v", files[1])
	}
}
