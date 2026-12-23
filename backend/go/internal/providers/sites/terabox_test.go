package sites

import (
	"context"
	"strings"
	"testing"
	"time"

	"gdownloader-go/internal/providers/sites/teraboxfake"
)

func TestTeraboxListaPastaComSubpastasETamanhosExatos(t *testing.T) {
	server := teraboxfake.New(t, []teraboxfake.File{
		{Path: "raiz.bin", Content: make([]byte, 10)},
		{Path: "Medio/p1.bin", Content: make([]byte, 4_187_593)},
	}, false)
	server.Env(t)
	info, err := TeraboxProvider{}.FileInfo(context.Background(), server.ShareURL)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsFolder || info.Filename != "Compartilhado" || info.Size != 4_187_603 || info.Children == nil || len(*info.Children) != 2 {
		t.Fatalf("info: %+v", info)
	}
	child := (*info.Children)[1]
	if child.Filename != "p1.bin" || child.Size != 4_187_593 || *child.Path != "Medio/p1.bin" || *child.SourceURL != server.FileURLs[1] {
		t.Fatalf("filho: %+v path=%s fonte=%s", child, *child.Path, *child.SourceURL)
	}
}

func TestTeraboxListaArquivoUnico(t *testing.T) {
	server := teraboxfake.New(t, []teraboxfake.File{{Path: "filme.bin", Content: make([]byte, 42)}}, true)
	server.Env(t)
	info, err := TeraboxProvider{}.FileInfo(context.Background(), server.ShareURL)
	if err != nil {
		t.Fatal(err)
	}
	if info.IsFolder || info.Filename != "filme.bin" || info.Size != 42 || info.Children != nil {
		t.Fatalf("info: %+v", info)
	}
}

// O mesmo link pedido de novo (Capturador, Add e cada tentativa) não navega a pasta outra vez.
func TestTeraboxListagemFicaEmCacheUmPouco(t *testing.T) {
	server := teraboxfake.New(t, []teraboxfake.File{{Path: "a.bin", Content: []byte("x")}}, true)
	server.Env(t)
	for range 3 {
		if _, err := (TeraboxProvider{}).List(context.Background(), server.ShareURL); err != nil {
			t.Fatal(err)
		}
	}
	server.Lock()
	listed := server.Listed
	server.Unlock()
	if listed != 1 {
		t.Fatalf("o helper listou %d vezes; esperado 1", listed)
	}
}

// Nomes vindos do site nunca saem da pasta do download nem usam caracteres proibidos.
func TestTeraboxNomesFicamSeguros(t *testing.T) {
	listing, err := parseTeraboxListing([]byte(`{"filename":"../Pasta:ruim","size":3,"is_folder":true,"children":[
		{"filename":"a?.bin","size":3,"path":"../x/a?.bin","sourceUrl":"u"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(listing.Name, "/:") || listing.Name == ".." {
		t.Fatalf("nome da pasta inseguro: %q", listing.Name)
	}
	path := listing.Files[0].Path
	if strings.Contains(path, "..") || strings.ContainsAny(listing.Files[0].Name, "?") {
		t.Fatalf("caminho inseguro: %q nome %q", path, listing.Files[0].Name)
	}
}

func TestTeraboxPastaVaziaDaErro(t *testing.T) {
	_, err := parseTeraboxListing([]byte(`{"filename":"x","size":0,"is_folder":true,"children":[]}`))
	if err == nil || !strings.Contains(err.Error(), "Compartilhamento do TeraBox vazio") {
		t.Fatalf("erro = %v", err)
	}
}

func TestTeraboxSemHelperDaMensagemClara(t *testing.T) {
	t.Setenv("TERABOX_PROXY_PORT", "")
	_, err := TeraboxProvider{}.List(context.Background(), "https://www.terabox.com/sharing/link?surl=SEMHELPER")
	if err == nil || !strings.Contains(err.Error(), "Helper local do TeraBox não disponível") {
		t.Fatalf("erro = %v", err)
	}
}

// O erro do helper chega sem o prefixo "Error: " do JavaScript.
func TestTeraboxErroDoHelperChegaLimpo(t *testing.T) {
	server := teraboxfake.New(t, []teraboxfake.File{{Path: "a.bin", Content: []byte("x")}}, true)
	server.Env(t)
	server.PrepareError = "Sem espaço na conta do TeraBox"
	_, _, err := TeraboxAcquire(context.Background(), server.ShareURL)
	if err == nil || err.Error() != "Sem espaço na conta do TeraBox" {
		t.Fatalf("erro = %v", err)
	}
}

// Entrega o endereço com o cookie e o User-Agent da sessão, e a liberação apaga a cópia.
func TestTeraboxAcquireEntregaCabecalhosELiberaACopia(t *testing.T) {
	server := teraboxfake.New(t, []teraboxfake.File{{Path: "a.bin", Content: []byte("conteudo")}}, true)
	server.Env(t)
	prepared, release, err := TeraboxAcquire(context.Background(), server.ShareURL)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Header.Get("Cookie") != teraboxfake.Cookie || prepared.Header.Get("User-Agent") != "UA-de-teste" || prepared.Size != 8 || prepared.Filename != "a.bin" {
		t.Fatalf("preparado: %+v", prepared)
	}
	release()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if preparedCount, released := server.Counts(); preparedCount == 1 && released == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a cópia não foi liberada")
}
