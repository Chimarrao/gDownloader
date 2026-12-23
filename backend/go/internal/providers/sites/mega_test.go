package sites

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"gdownloader-go/internal/providers/sites/megafake"
)

func TestMegaParseTarget(t *testing.T) {
	key := MegaBase64Encode(bytes.Repeat([]byte{7}, 32))
	short := MegaBase64Encode(bytes.Repeat([]byte{7}, 16))
	tests := []struct {
		name   string
		url    string
		handle string
		folder bool
		ok     bool
	}{
		{name: "arquivo novo", url: "https://mega.nz/file/AbCdEfGh#" + key, handle: "AbCdEfGh", ok: true},
		{name: "arquivo antigo", url: "https://mega.nz/#!AbCdEfGh!" + key, handle: "AbCdEfGh", ok: true},
		{name: "pasta nova", url: "https://mega.nz/folder/FoLdEr01#" + short, handle: "FoLdEr01", folder: true, ok: true},
		{name: "pasta antiga", url: "https://mega.co.nz/#F!FoLdEr01!" + short, handle: "FoLdEr01", folder: true, ok: true},
		{name: "pasta apontando um arquivo", url: "https://mega.nz/folder/FoLdEr01#" + short + "/file/XyZ12345", handle: "FoLdEr01", folder: true, ok: true},
		{name: "pasta apontando uma subpasta", url: "https://mega.nz/folder/FoLdEr01#" + short + "/folder/SuB12345", handle: "FoLdEr01", folder: true, ok: true},
		{name: "com query antes do #", url: "https://mega.nz/file/AbCdEfGh?x=1#" + key, handle: "AbCdEfGh", ok: true},
		{name: "sem chave", url: "https://mega.nz/file/AbCdEfGh"},
		{name: "chave curta", url: "https://mega.nz/file/AbCdEfGh#abc"},
		{name: "host falso", url: "https://mega.nz.evil.com/file/AbCdEfGh#" + key},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MegaProvider{}.ParseTarget(tt.url)
			if !tt.ok {
				if got != nil {
					t.Fatalf("ParseTarget(%q) veio %+v, esperava nil", tt.url, got)
				}
				return
			}
			if got == nil || got.Handle != tt.handle || got.Folder != tt.folder {
				t.Fatalf("ParseTarget(%q) veio %+v, esperava handle %q e folder=%v", tt.url, got, tt.handle, tt.folder)
			}
		})
	}
}

// A chave da pasta com sufixo "/file/<id>" não pode entrar no base64: a chave tem de sair com 16 bytes.
func TestMegaChaveDaPastaIgnoraSufixoDoLink(t *testing.T) {
	short := MegaBase64Encode(bytes.Repeat([]byte{9}, 16))
	target := MegaProvider{}.ParseTarget("https://mega.nz/folder/FoLdEr01#" + short + "/file/XyZ12345")
	if target == nil || !bytes.Equal(target.Key, bytes.Repeat([]byte{9}, 16)) {
		t.Fatalf("chave veio %v, esperava 16 bytes iguais a 9", target)
	}
}

// Decifrar a partir de qualquer posição tem de dar os mesmos bytes que decifrar tudo desde o início:
// é isso que permite retomar um download e baixar partes do meio com Range.
func TestMegaDecifraDeQualquerPosicao(t *testing.T) {
	plain := make([]byte, 5000)
	for i := range plain {
		plain[i] = byte(i * 7)
	}
	server := megafake.New(t, []megafake.File{{Path: "a.bin", Content: plain}})
	key := MegaProvider{}.ParseTarget(server.FileURLs[0]).Key
	_ = key
	decrypt := MegaDecryptReader(key)
	cipherText := fetchCipher(t, server.URL+"/dl/FILE0000")
	for _, offset := range []uint64{0, 1, 15, 16, 17, 1000, 4999} {
		got, err := io.ReadAll(decrypt(bytes.NewReader(cipherText[offset:]), offset))
		if err != nil || !bytes.Equal(got, plain[offset:]) {
			t.Fatalf("decifrar a partir de %d: erro %v, bytes iguais=%v", offset, err, bytes.Equal(got, plain[offset:]))
		}
	}
}

func TestMegaArquivoUnico(t *testing.T) {
	server := megafake.New(t, []megafake.File{{Path: "filme_ruim.mkv", Content: []byte("conteudo")}})
	info, err := MegaProvider{}.FileInfo(context.Background(), server.Client(), server.FileURLs[0], server.URL)
	if err != nil {
		t.Fatalf("FileInfo devolveu erro: %v", err)
	}
	if info.Filename != "filme_ruim.mkv" || info.Size != 8 || info.IsFolder {
		t.Errorf("FileInfo veio %+v, esperava filme_ruim.mkv com 8 bytes", info)
	}
}

func TestMegaPastaComSubpastas(t *testing.T) {
	server := megafake.New(t, []megafake.File{
		{Path: "raiz.txt", Content: []byte("aaa")},
		{Path: "temporada1/ep1.mkv", Content: []byte("bbbbbb")},
		{Path: "temporada1/extras/making.mp4", Content: []byte("cc")},
	})
	info, err := MegaProvider{}.FileInfo(context.Background(), server.Client(), server.FolderURL, server.URL)
	if err != nil {
		t.Fatalf("FileInfo devolveu erro: %v", err)
	}
	if info.Filename != "Pasta Teste" || !info.IsFolder || info.Size != 11 || info.Children == nil {
		t.Fatalf("FileInfo veio %+v, esperava a pasta Pasta Teste com 11 bytes", info)
	}
	paths := map[string]uint64{}
	for _, child := range *info.Children {
		if child.Path == nil || child.SourceURL == nil || !strings.HasPrefix(*child.SourceURL, "https://mega.nz/file/") {
			t.Fatalf("filho sem caminho ou link individual: %+v", child)
		}
		paths[*child.Path] = child.Size
	}
	want := map[string]uint64{"raiz.txt": 3, "temporada1/ep1.mkv": 6, "temporada1/extras/making.mp4": 2}
	for path, size := range want {
		if paths[path] != size {
			t.Errorf("caminho %q veio com %d bytes, esperava %d (todos: %v)", path, paths[path], size, paths)
		}
	}
}

func TestMegaErros(t *testing.T) {
	megaAgainWaits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	server := megafake.New(t, []megafake.File{{Path: "a.bin", Content: []byte("x")}})
	ctx := context.Background()

	missing := "https://mega.nz/file/NAOEXISTE#" + MegaBase64Encode(bytes.Repeat([]byte{1}, 32))
	if _, err := (MegaProvider{}).FileInfo(ctx, server.Client(), missing, server.URL); err == nil || !strings.Contains(err.Error(), "Mega retornou erro -9") {
		t.Errorf("arquivo inexistente: erro veio %v, esperava 'Mega retornou erro -9...'", err)
	}

	// Cota estourada: o plano ainda traz nome e tamanho (o link continua visível) e carrega o
	// erro RATE_LIMIT para a tentativa de baixar; o Capturador mostra o arquivo normalmente.
	server.QuotaOnDownload = true
	plan, err := MegaProvider{}.PlanFile(ctx, server.Client(), server.FileURLs[0], server.URL)
	if err != nil || plan.Name != "a.bin" || plan.FetchURL != "" || plan.Quota == nil || !strings.HasPrefix(plan.Quota.Error(), "RATE_LIMIT:3600:") {
		t.Errorf("cota estourada: plano %+v, erro %v; esperava nome a.bin, sem URL e Quota RATE_LIMIT:3600:", plan, err)
	}
	if info, err := (MegaProvider{}).FileInfo(ctx, server.Client(), server.FileURLs[0], server.URL); err != nil || info.Filename != "a.bin" {
		t.Errorf("sem cota o Capturador ainda mostra o arquivo: info %+v, erro %v", info, err)
	}

	server.QuotaOnDownload = false
	server.ListError = -16
	_, err = MegaProvider{}.FileInfo(ctx, server.Client(), server.FolderURL, server.URL)
	if err == nil || err.Error() != "Mega retornou erro -16 ao listar a pasta pública" {
		t.Errorf("pasta bloqueada: erro veio %v", err)
	}
}

// O erro -3 (tente de novo) é passageiro: a chamada repete e acaba funcionando.
func TestMegaRepeteQuandoAPIManda3(t *testing.T) {
	megaAgainWaits = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	server := megafake.New(t, []megafake.File{{Path: "a.bin", Content: []byte("x")}})
	server.AgainFirst = 2
	if _, err := (MegaProvider{}).FileInfo(context.Background(), server.Client(), server.FileURLs[0], server.URL); err != nil {
		t.Fatalf("deveria vencer o -3 repetindo: %v", err)
	}
	server.AgainFirst = 99
	_, err := MegaProvider{}.PlanFile(context.Background(), server.Client(), server.FileURLs[0], server.URL)
	var apiErr *MegaAPIError
	if !errors.As(err, &apiErr) && (err == nil || !strings.Contains(err.Error(), "-3")) {
		t.Errorf("depois de esgotar as tentativas o erro -3 deve aparecer; veio %v", err)
	}
}

// fetchCipher baixa os bytes cifrados do servidor falso (sem decifrar).
func fetchCipher(t *testing.T, url string) []byte {
	t.Helper()
	resp, err := (&httpClient{}).get(url)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
