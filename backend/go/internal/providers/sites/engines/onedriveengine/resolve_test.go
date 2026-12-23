package onedriveengine

import (
	"context"
	"strings"
	"testing"
)

func TestResolveListaPastaNoHostDeTeste(t *testing.T) {
	drive := newFakeDrive(t)
	raw := "https://contoso-my.sharepoint.com/:f:/g/personal/user/token?e=1"
	resolved, err := Resolve(context.Background(), nil, raw, drive.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Name != "Minha Pasta" || resolved.Size != 12 || len(resolved.Files) != 2 {
		t.Fatalf("pasta = %+v, esperava Minha Pasta com 2 arquivos", resolved)
	}
	if !strings.Contains(resolved.Cookie, "FedAuth=anon") {
		t.Fatalf("cookie = %q, esperava FedAuth", resolved.Cookie)
	}
	if !strings.HasPrefix(resolved.Files[0].FetchURL, drive.server.URL+"/") {
		t.Fatalf("fetch = %s, esperava o servidor de teste", resolved.Files[0].FetchURL)
	}
	if resolved.Files[1].Path != "sub/b.bin" || resolved.Files[1].PageURL != testRoot+"/sub/b.bin" {
		t.Fatalf("filho = %+v", resolved.Files[1])
	}
	_, _, shareHits, _ := drive.records()
	if shareHits != 1 {
		t.Fatalf("bootstrap visitou o link %d vezes, esperava 1", shareHits)
	}
}

func TestResolveRecusaLinkQueNaoEPasta(t *testing.T) {
	_, err := Resolve(context.Background(), nil, "https://onedrive.live.com/arquivo", "")
	if err == nil || !strings.Contains(err.Error(), "não é pasta compartilhada") {
		t.Fatalf("erro = %v", err)
	}
}
