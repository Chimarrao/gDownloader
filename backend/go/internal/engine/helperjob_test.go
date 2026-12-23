package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// jobHelperFake é o helper do Electron para AkiraBox/Katfile: tem file_info, inicia um job que
// "baixa" gravando o arquivo no destino aos poucos, informa o status e aceita cancelar.
type jobHelperFake struct {
	*httptest.Server
	prefix   string // "akirabox" ou "katfile"
	content  []byte
	mode     string // "", "captcha", "erro", "lento"
	mu       sync.Mutex
	jobs     map[string]*fakeJob
	cancels  int
	starts   int
	pagePort string
}

type fakeJob struct {
	dest      string
	written   int
	polls     int
	cancelled bool
}

func newJobHelperFake(t *testing.T, prefix, mode string) *jobHelperFake {
	t.Helper()
	fake := &jobHelperFake{prefix: prefix, mode: mode, content: teraboxContent(40_000, 14), jobs: map[string]*fakeJob{}}
	fake.Server = httptest.NewServer(http.HandlerFunc(fake.serve))
	t.Cleanup(fake.Close)
	port := (&url.URL{Host: strings.TrimPrefix(fake.URL, "http://")}).Port()
	t.Setenv(strings.ToUpper(prefix)+"_PROXY_PORT", port)
	t.Setenv("GDOWNLOADER_HELPER_TOKEN", "token-helper")
	return fake
}

func (f *jobHelperFake) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet { // a página do Katfile
		fmt.Fprintf(w, `<html><input type="hidden" name="fname" value="filme.bin"><span id="fsize">%d KB</span></html>`, len(f.content)/1024)
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	action := strings.TrimPrefix(fmt.Sprint(body["action"]), f.prefix+"_")
	switch action {
	case "file_info":
		_ = json.NewEncoder(w).Encode(map[string]any{"filename": "filme.bin", "size": len(f.content)})
	case "download_file":
		f.mu.Lock()
		f.starts++
		id := fmt.Sprintf("job-%d", f.starts)
		f.jobs[id] = &fakeJob{dest: fmt.Sprint(body["destPath"])}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"jobId": id})
	case "job_status":
		f.status(w, fmt.Sprint(body["jobId"]))
	case "cancel":
		f.mu.Lock()
		for _, job := range f.jobs {
			if job.dest == fmt.Sprint(body["destPath"]) {
				job.cancelled = true
			}
		}
		f.cancels++
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]bool{"cancelled": true})
	default:
		http.Error(w, `{"error":"Error: ação desconhecida"}`, http.StatusInternalServerError)
	}
}

// status avança o job a cada consulta: grava mais um pedaço do arquivo no destino.
func (f *jobHelperFake) status(w http.ResponseWriter, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	job := f.jobs[id]
	job.polls++
	reply := map[string]any{"status": "downloading", "totalBytes": len(f.content)}
	switch {
	case job.cancelled:
		reply["status"] = "cancelled"
	case f.mode == "erro":
		reply["status"], reply["error"] = "error", "Katfile: Delay between free downloads must be not less than 120 minutes"
	case f.mode == "captcha" && job.polls <= 3:
		reply["status"], reply["solvingStage"] = "solving_captcha", "Resolvendo captcha com EzSolver..."
	case f.mode == "lento":
		job.written = min(job.written+1000, len(f.content))
	default:
		job.written = min(job.written+20_000, len(f.content))
	}
	if job.written > 0 {
		_ = os.MkdirAll(filepath.Dir(job.dest), 0o755)
		_ = os.WriteFile(job.dest, f.content[:job.written], 0o644)
	}
	reply["bytesDownloaded"] = job.written
	if job.written == len(f.content) {
		reply["status"] = "complete"
	}
	_ = json.NewEncoder(w).Encode(reply)
}

func addAkirabox(t *testing.T, mode string) (*Service, *jobHelperFake, Item) {
	t.Helper()
	fake := newJobHelperFake(t, "akirabox", mode)
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: "https://akirabox.to/AbCd1234/file", DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return service, fake, item
}

// O helper baixa e o motor conduz: nome e tamanho do helper, progresso, e o arquivo no destino.
func TestAkiraboxMotorConduzOJobDoHelper(t *testing.T) {
	service, _, item := addAkirabox(t, "")
	if item.Provider != "AkiraBox" || item.Filename != "filme.bin" || item.Size != 40_000 || !strings.HasPrefix(item.IdentityKey, "akirabox::") {
		t.Fatalf("item: provider=%s nome=%s tamanho=%d identidade=%s", item.Provider, item.Filename, item.Size, item.IdentityKey)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if data, err := os.ReadFile(got.DestPath); err != nil || len(data) != 40_000 || got.Size != 40_000 {
		t.Fatalf("arquivo: erro=%v tamanho=%d item=%d", err, len(data), got.Size)
	}
}

// Pausar manda o helper parar (senão ele seguiria baixando e segurando a janela dos outros itens).
func TestAkiraboxPausarCancelaOJobNoHelper(t *testing.T) {
	service, fake, item := addAkirabox(t, "lento")
	waitStatus(t, service, item.ID, "downloading")
	time.Sleep(1200 * time.Millisecond)
	if err := service.Pause(item.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		fake.mu.Lock()
		cancels := fake.cancels
		fake.mu.Unlock()
		if cancels > 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("o helper não recebeu o pedido de cancelar")
}

// Falha do helper (ex.: espera de 2 h do Katfile) é falha temporária como qualquer outra: o motor
// conta a tentativa e reagenda; no fim, a mensagem do helper é a que o usuário lê.
func TestAkiraboxErroDoHelperContaComoTentativa(t *testing.T) {
	service, _, item := addAkirabox(t, "erro")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if got := mustItem(t, service, item.ID); got.RetryCount >= 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("o erro do helper não gerou nova tentativa: %+v", mustItem(t, service, item.ID).Status)
}

// Katfile: nome e tamanho vêm da página (HTTP); o captcha aparece como "waiting_captcha" com o que o
// solver está fazendo e some quando o download começa.
func TestKatfileCaptchaAparecePeloHelperEDepoisBaixa(t *testing.T) {
	fake := newJobHelperFake(t, "katfile", "captcha")
	service := New(openEngineDB(t), 1)
	service.setAPIBase("katfile", fake.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: "https://katfile.com/abcd1234efgh", DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if item.Provider != "Katfile" || item.Filename != "filme.bin" || item.Size != 39*1024 {
		t.Fatalf("item: provider=%s nome=%s tamanho=%d", item.Provider, item.Filename, item.Size)
	}
	waitStatus(t, service, item.ID, "waiting_captcha")
	if got := mustItem(t, service, item.ID); got.Error == nil || *got.Error != "Resolvendo captcha com EzSolver..." {
		t.Fatalf("texto do solver: %v", got.Error)
	}
	waitStatus(t, service, item.ID, "complete")
	if got := mustItem(t, service, item.ID); got.Error != nil || got.Size != 40_000 {
		t.Fatalf("depois de concluir: erro=%v tamanho=%d", got.Error, got.Size)
	}
}

func TestKatfileArquivoRemovidoNaoEntraNaFila(t *testing.T) {
	removed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<html><img src="404-remove.png">File has been removed</html>`)
	}))
	defer removed.Close()
	service := New(openEngineDB(t), 1)
	service.setAPIBase("katfile", removed.URL)
	_, err := service.Add(context.Background(), AddRequest{URL: "https://katfile.com/abcd1234efgh", DestDir: t.TempDir()})
	if err == nil || !strings.HasPrefix(err.Error(), "REMOVED:Katfile:") {
		t.Fatalf("erro = %v", err)
	}
}
