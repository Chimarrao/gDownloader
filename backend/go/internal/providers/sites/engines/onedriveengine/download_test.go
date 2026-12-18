package onedriveengine

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloadOneFileRetomaDoParcialComRange(t *testing.T) {
	drive := newFakeDrive(t)
	client, err := newClient()
	if err != nil {
		t.Fatal(err)
	}
	siteBase, _, err := bootstrap(client, drive.shareURL())
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	target := filepath.Join(dest, "a.txt")
	if err := os.WriteFile(target, []byte("ab"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := &Job{Status: "running"}
	child := ChildInfo{Filename: "a.txt", Size: 5, Path: "a.txt", SourceURL: testRoot + "/a.txt"}
	if err := downloadOneFile(client, siteBase, dest, child, job); err != nil {
		t.Fatalf("retomada falhou: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "abcde" {
		t.Fatalf("arquivo veio %q (err=%v), esperava abcde", got, err)
	}
	snap := job.snapshot()
	if snap.BytesDownloaded != 5 || snap.CurrentBytes != 5 || snap.CurrentTotal != 5 {
		t.Fatalf("progresso veio %+v, esperava 5/5/5", snap)
	}
	if snap.CurrentPath != "a.txt" || snap.CurrentFilename != "a.txt" {
		t.Fatalf("arquivo atual veio %q/%q", snap.CurrentPath, snap.CurrentFilename)
	}
	_, ranges, _, hits := drive.records()
	if hits != 1 || len(ranges) != 1 || ranges[0] != "bytes=2-" {
		t.Fatalf("downloads=%d ranges=%v, esperava 1 Range bytes=2-", hits, ranges)
	}
}

func TestDownloadOneFilePulaArquivoJaCompleto(t *testing.T) {
	dest := t.TempDir()
	target := filepath.Join(dest, "a.txt")
	if err := os.WriteFile(target, []byte("abcde"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := &Job{Status: "running"}
	child := ChildInfo{Filename: "a.txt", Size: 5, Path: "a.txt", SourceURL: testRoot + "/a.txt"}
	if err := downloadOneFile(nil, "", dest, child, job); err != nil {
		t.Fatalf("arquivo completo não devia falhar: %v", err)
	}
	snap := job.snapshot()
	if snap.BytesDownloaded != 5 || snap.CurrentBytes != 5 {
		t.Fatalf("progresso veio %+v, esperava 5/5", snap)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "abcde" {
		t.Fatalf("arquivo foi alterado: %q", got)
	}
}

func TestDownloadOneFileErroHTTPNaoCriaArquivo(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	client, err := newClient()
	if err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	child := ChildInfo{Filename: "a.txt", Size: 5, Path: "a.txt", SourceURL: "/personal/user/a.txt"}
	err = downloadOneFile(client, server.URL, dest, child, &Job{Status: "running"})
	if err == nil || !strings.Contains(err.Error(), "OneDrive HTTP 403 ao baixar a.txt") {
		t.Fatalf("erro veio %v, esperava OneDrive HTTP 403", err)
	}
	if _, statErr := os.Stat(filepath.Join(dest, "a.txt")); !os.IsNotExist(statErr) {
		t.Fatalf("arquivo destino não devia existir após erro, stat err=%v", statErr)
	}
}

func TestStartDownloadBaixaPastaInteiraEPulaFormseSelecao(t *testing.T) {
	drive := newFakeDrive(t)
	dest := t.TempDir()
	id := StartDownload(drive.shareURL(), dest, nil)
	snap := waitForJob(t, id)
	if snap.Status != "done" || snap.Error != "" {
		t.Fatalf("job veio %+v, esperava done sem erro", snap)
	}
	if snap.BytesDownloaded != 12 || snap.TotalBytes != 12 {
		t.Fatalf("progresso veio %d/%d, esperava 12/12", snap.BytesDownloaded, snap.TotalBytes)
	}
	if snap.CurrentPath != "sub/b.bin" || snap.CurrentFilename != "b.bin" || snap.CurrentBytes != 7 || snap.CurrentTotal != 7 {
		t.Fatalf("arquivo atual final veio %+v", snap)
	}
	a, errA := os.ReadFile(filepath.Join(dest, "a.txt"))
	b, errB := os.ReadFile(filepath.Join(dest, "sub", "b.bin"))
	if errA != nil || errB != nil || string(a) != "abcde" || string(b) != "1234567" {
		t.Fatalf("arquivos baixados = %q/%q (errs %v/%v)", a, b, errA, errB)
	}

	dest2 := t.TempDir()
	onlyB := []string{testRoot + "/sub/b.bin"}
	id2 := StartDownload(drive.shareURL(), dest2, onlyB)
	snap2 := waitForJob(t, id2)
	if snap2.Status != "done" || snap2.BytesDownloaded != 7 || snap2.TotalBytes != 7 {
		t.Fatalf("job filtrado veio %+v", snap2)
	}
	if _, err := os.Stat(filepath.Join(dest2, "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("a.txt não devia ser baixado quando só b.bin foi selecionado: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dest2, "sub", "b.bin")); err != nil || string(got) != "1234567" {
		t.Fatalf("b.bin filtrado veio %q (err=%v)", got, err)
	}
}
