package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"gdownloader-go/internal/tools/ws"
)

func TestPixelDrainBaixaArquivoEAvisaNoWebSocket(t *testing.T) {
	payload := []byte("pixeldrain-ok")
	var downloads atomic.Int32
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/file/abc/info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "foto.bin", "size": len(payload), "mime_type": "application/octet-stream",
			})
		case "/api/file/abc":
			downloads.Add(1)
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer files.Close()

	socket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" {
			ws.Handler(w, r)
			return
		}
		http.NotFound(w, r)
	}))
	defer socket.Close()
	conn, _, err := websocket.DefaultDialer.Dial(wsURL(socket.URL), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("pixeldrain.com", files.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://pixeldrain.com/u/abc", DestDir: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "PixelDrain" || got.Filename != "foto.bin" {
		t.Fatalf("item: %+v", got)
	}
	if got.URL != "https://pixeldrain.com/u/abc" {
		t.Fatalf("a fila guardou a URL da API no lugar da página: %s", got.URL)
	}
	if got.IdentityKey != "pixeldrain::https://pixeldrain.com/u/abc::file::" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	body, err := os.ReadFile(got.DestPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != string(payload) {
		t.Fatalf("arquivo: %q", body)
	}
	if downloads.Load() == 0 {
		t.Fatal("não pediu o arquivo da API")
	}
	if !readWSUntil(t, conn, item.ID, "complete") {
		t.Fatal("o hub /ws não entregou o complete")
	}

	_, err = service.Add(context.Background(), AddRequest{
		URL: "https://pixeldrain.com/login", DestDir: t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "URL do PixelDrain inválida") {
		t.Fatalf("caminho estranho: %v", err)
	}
}

func TestPixelDrainBaixaListaInteiraMesmoComIndice(t *testing.T) {
	var a, b atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/list/lista":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"title": "Pacote",
				"files": []map[string]any{
					{"id": "a1", "name": "a.bin", "size": 4},
					{"id": "b2", "name": "b.bin", "size": 4},
				},
			})
		case "/api/file/a1":
			a.Add(1)
			_, _ = w.Write([]byte("aaaa"))
		case "/api/file/b2":
			b.Add(1)
			_, _ = w.Write([]byte("bbbb"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.setAPIBase("pixeldrain.com", server.URL)
	dest := t.TempDir()
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://pixeldrain.com/l/lista#item=1", DestDir: dest,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if !got.IsFolder || got.Filename != "Pacote" || got.Provider != "PixelDrain" {
		t.Fatalf("item: %+v", got)
	}
	if got.IdentityKey != "pixeldrain::https://pixeldrain.com/l/lista::folder::" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	if a.Load() != 1 || b.Load() != 1 {
		t.Fatalf("pedidos a=%d b=%d (o #item=1 não pode filtrar a lista)", a.Load(), b.Load())
	}
	bodyA, err := os.ReadFile(got.DestPath + "/a.bin")
	if err != nil || string(bodyA) != "aaaa" {
		t.Fatalf("a.bin: %q %v", bodyA, err)
	}
	bodyB, err := os.ReadFile(got.DestPath + "/b.bin")
	if err != nil || string(bodyB) != "bbbb" {
		t.Fatalf("b.bin: %q %v", bodyB, err)
	}
}

func TestPixelDrainListaBaixaSoOMarcadoERetomaOPronto(t *testing.T) {
	var a, b atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/list/lista":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"title": "Pacote",
				"files": []map[string]any{
					{"id": "a1", "name": "a.bin", "size": 4},
					{"id": "b2", "name": "b.bin", "size": 4},
				},
			})
		case "/api/file/a1":
			a.Add(1)
			_, _ = w.Write([]byte("aaaa"))
		case "/api/file/b2":
			b.Add(1)
			_, _ = w.Write([]byte("bbbb"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dest := t.TempDir()
	if err := os.MkdirAll(dest+"/Pacote", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest+"/Pacote/b.bin", []byte("bbbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := New(openEngineDB(t), 1)
	service.setAPIBase("pixeldrain.com", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://pixeldrain.com/l/lista", DestDir: dest,
		SelectedChildren: []string{"https://pixeldrain.com/u/a1", "https://pixeldrain.com/u/b2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.IdentityKey != "pixeldrain::https://pixeldrain.com/l/lista::folder::https://pixeldrain.com/u/a1|https://pixeldrain.com/u/b2" {
		t.Fatalf("identity: %s", got.IdentityKey)
	}
	if a.Load() != 1 || b.Load() != 0 {
		t.Fatalf("pedidos a=%d b=%d (b.bin já estava completo)", a.Load(), b.Load())
	}
	if _, err := os.Stat(dest + "/Pacote/a.bin"); err != nil {
		t.Fatal(err)
	}
}

func wsURL(httpURL string) string {
	return "ws" + strings.TrimPrefix(httpURL, "http") + "/ws"
}

func readWSUntil(t *testing.T, conn *websocket.Conn, id, kind string) bool {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("ler ws: %v", err)
		}
		var event map[string]any
		if err := json.Unmarshal(data, &event); err != nil {
			continue
		}
		if event["type"] == kind && event["id"] == id {
			return true
		}
	}
}
