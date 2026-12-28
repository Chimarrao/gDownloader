package engine

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Teste AO VIVO genérico: lê links de qualquer site (um por linha, num arquivo FORA do git), mostra
// o que o Capturador veria (nome, tamanho, filhos) e, com GDL_LIVE_BYTES, baixa até esse tanto de
// bytes de cada link para o disco interno e cancela. Ignorado sem a variável.
//
//	GDL_LIVE_LINKS=/tmp/links.txt GDL_LIVE_BYTES=5000000 go test -run SiteAoVivo -v ./internal/engine
func TestSiteAoVivo(t *testing.T) {
	path := os.Getenv("GDL_LIVE_LINKS")
	if path == "" {
		t.Skip("GDL_LIVE_LINKS não definida: teste ao vivo ignorado")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var limit uint64
	if value := os.Getenv("GDL_LIVE_BYTES"); value != "" {
		for _, digit := range value {
			limit = limit*10 + uint64(digit-'0')
		}
	}
	for _, link := range strings.Split(string(raw), "\n") {
		if link = strings.TrimSpace(link); link != "" {
			liveOne(t, link, limit)
		}
	}
}

// liveOne adiciona o link, acompanha o status e, ao passar do limite de bytes, cancela e apaga.
func liveOne(t *testing.T, link string, limit uint64) {
	t.Helper()
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: link, DestDir: t.TempDir()})
	if err != nil {
		t.Logf("%s: Add falhou: %v", host(link), err)
		return
	}
	t.Logf("%s: provider=%s nome=%q tamanho=%d pasta=%v filhos=%d", host(link), item.Provider, item.Filename, item.Size, item.IsFolder, len(item.Children))
	if limit == 0 {
		return
	}
	deadline := time.Now().Add(6 * time.Minute)
	for time.Now().Before(deadline) {
		got := mustItem(t, service, item.ID)
		message := ""
		if got.Error != nil {
			message = *got.Error
		}
		t.Logf("   status=%s bytes=%d %s", got.Status, got.BytesDownloaded, message)
		if got.Status == "complete" || got.BytesDownloaded >= limit || got.Status == "error" || got.Status == "corrupted" || got.Status == "waiting_captcha" {
			break
		}
		time.Sleep(3 * time.Second)
	}
	_ = service.Cancel(item.ID)
	_ = service.RemoveWithFiles(item.ID)
}

func host(link string) string {
	trimmed := strings.TrimPrefix(strings.TrimPrefix(link, "https://"), "http://")
	return strings.SplitN(trimmed, "/", 2)[0]
}
