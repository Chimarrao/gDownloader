package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

func TestKillSwitchNaoBaixaNemLigaTor(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	service := New(openEngineDB(t), 2)
	required := true
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.URL + "/arquivo.bin", DestDir: t.TempDir(), TorRequired: &required,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := mustItem(t, service, item.ID)
	if got.Status != "pending" || got.ErrorKind == nil || *got.ErrorKind != "tor_required" {
		t.Fatalf("devia esperar Tor, status=%s kind=%v", got.Status, got.ErrorKind)
	}
	if err := service.Force(item.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(400 * time.Millisecond)
	for time.Now().Before(deadline) {
		got := mustItem(t, service, item.ID)
		if got.Status == "downloading" || hits.Load() > 0 {
			t.Fatalf("o kill switch baixou sem Tor, status=%s pedidos=%d", got.Status, hits.Load())
		}
		time.Sleep(20 * time.Millisecond)
	}
	got = mustItem(t, service, item.ID)
	if got.ErrorKind == nil || *got.ErrorKind != "tor_required" {
		t.Fatalf("forçar também espera Tor, kind=%v", got.ErrorKind)
	}
}

func TestPrioridadeEscolheQuemComeca(t *testing.T) {
	release := make(chan struct{})
	var lowHits atomic.Int32
	block := func(hits *atomic.Int32) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if hits != nil {
				hits.Add(1)
			}
			w.WriteHeader(http.StatusOK)
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
	}
	low := httptest.NewServer(block(&lowHits))
	defer low.Close()
	high := httptest.NewServer(block(nil))
	defer high.Close()

	service := New(openEngineDB(t), 1)
	service.PauseAll()
	dir := t.TempDir()
	lowName := "baixo.bin"
	highName := "alto.bin"
	lowItem, err := service.Add(context.Background(), AddRequest{URL: low.URL, DestDir: dir, Filename: &lowName})
	if err != nil {
		t.Fatal(err)
	}
	highItem, err := service.Add(context.Background(), AddRequest{URL: high.URL, DestDir: dir, Filename: &highName})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SetPriority(highItem.ID, 10); err != nil {
		t.Fatal(err)
	}
	if resumed := service.ResumeAll(); resumed != 0 {
		t.Fatalf("ninguém estava pausado, retomados=%d", resumed)
	}
	waitStatus(t, service, highItem.ID, "downloading")
	if mustItem(t, service, lowItem.ID).Status != "pending" {
		t.Fatalf("o de baixa prioridade não devia começar")
	}
	if lowHits.Load() != 0 {
		t.Fatalf("o segundo host foi pedido cedo demais")
	}
	close(release)
	waitStatus(t, service, highItem.ID, "complete")
	waitStatus(t, service, lowItem.ID, "complete")
}

func TestComandosDeFilaEArquivo(t *testing.T) {
	database := openEngineDB(t)
	service := New(database, 1)
	dir := t.TempDir()
	finalPath := filepath.Join(dir, "video.mp4")
	if err := os.WriteFile(finalPath, []byte("final"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(finalPath+".part0", []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "outro.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	service.seed(Item{ID: "ativo", Status: "downloading", DestPath: filepath.Join(dir, "ativo.bin"), Filename: "ativo.bin"})
	service.seed(Item{ID: "pronto", Status: "complete", DestPath: finalPath, Filename: "video.mp4", BytesDownloaded: 5, Size: 5})
	service.seed(Item{ID: "parcial", Status: "error", DestPath: filepath.Join(dir, "parcial.bin"), Filename: "parcial.bin", BytesDownloaded: 20, Size: 100})
	service.seed(Item{ID: "pausa", Status: "paused", DestPath: filepath.Join(dir, "pausa.bin"), Filename: "pausa.bin"})

	if err := service.Remove("ativo"); err == nil {
		t.Fatal("não pode remover item que ainda está aberto")
	}
	if err := service.Cancel("ativo"); err != nil {
		t.Fatal(err)
	}
	if mustItem(t, service, "ativo").Status != "cancelled" {
		t.Fatal("cancelar")
	}
	rows, err := service.Log("ativo")
	if err != nil || len(rows) == 0 || rows[0].Kind != "cancelled" {
		t.Fatalf("evento: %+v %v", rows, err)
	}
	if err := service.Remove("ativo"); err != nil {
		t.Fatal(err)
	}

	if err := service.ClearFinished(); err != nil {
		t.Fatal(err)
	}
	if _, ok := findItem(service, "pronto"); ok {
		t.Fatal("concluído devia sair")
	}
	if mustItem(t, service, "parcial").Status != "error" {
		t.Fatal("parcial retomável devia ficar")
	}
	if _, err := os.Stat(filepath.Join(dir, "outro.mp4")); err != nil {
		t.Fatal(err)
	}

	if err := service.TogglePin("pausa"); err != nil {
		t.Fatal(err)
	}
	if !mustItem(t, service, "pausa").Pinned {
		t.Fatal("pin")
	}
	var pinned int
	if err := database.QueryRow(`SELECT pinned FROM downloads WHERE id = ?`, "pausa").Scan(&pinned); err != nil || pinned != 1 {
		t.Fatalf("pin no sqlite: %d %v", pinned, err)
	}
	if err := service.SetAutoTor("pausa", true); err != nil {
		t.Fatal(err)
	}
	if !mustItem(t, service, "pausa").AutoTorOnLimit {
		t.Fatal("auto tor")
	}

	dest := t.TempDir()
	if err := service.Move("parcial", dest); err != nil {
		t.Fatal(err)
	}
	moved := mustItem(t, service, "parcial")
	if filepath.Dir(moved.DestPath) != dest {
		t.Fatalf("caminho: %s", moved.DestPath)
	}
}

func TestRotasDeComandoEMainDesligado(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.seed(Item{ID: "dl-1", Status: "pending", Filename: "a.bin", DestPath: filepath.Join(t.TempDir(), "a.bin")})
	router := mux.NewRouter()
	Register(router, service)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/downloads/pause-all", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"paused":1`) {
		t.Fatalf("pause-all: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/downloads/nao-existe/pin", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "Download not found") {
		t.Fatalf("pin: %d %s", rec.Code, rec.Body.String())
	}

	source, err := os.ReadFile(filepath.Join("..", "..", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	if strings.Contains(text, `"gdownloader-go/internal/engine"`) || strings.Contains(text, "engine.Register(") {
		t.Fatal("a fila não pode subir no processo principal enquanto o Rust baixa os mesmos itens")
	}
}

func mustItem(t *testing.T, service *Service, id string) Item {
	t.Helper()
	item, ok := findItem(service, id)
	if !ok {
		t.Fatalf("item %s sumiu", id)
	}
	return item
}

func findItem(service *Service, id string) (Item, bool) {
	for _, item := range service.List() {
		if item.ID == id {
			return item, true
		}
	}
	return Item{}, false
}
