package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gdownloader-go/internal/providers/sites/megafake"
)

// megaContent gera bytes repetíveis e sem padrão curto: um erro de decifragem num ponto qualquer
// do arquivo muda o resultado.
func megaContent(size int, salt byte) []byte {
	out := make([]byte, size)
	for i := range out {
		out[i] = byte(i*31+i/251) ^ salt
	}
	return out
}

// Arquivo grande o bastante para o motor usar partes paralelas: cada parte decifra a partir do
// seu próprio ponto do arquivo (contador AES-CTR), e o resultado tem de ser idêntico ao original.
func TestMegaArquivoBaixaDecifradoEmPartes(t *testing.T) {
	plain := megaContent(6<<20+123, 1)
	parts := uint32(4)
	server := megafake.New(t, []megafake.File{{Path: "filme.bin", Content: plain}})
	service := New(openEngineDB(t), 1)
	service.setAPIBase("mega.nz", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.FileURLs[0], DestDir: t.TempDir(), ParallelParts: &parts,
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "Mega" || got.Filename != "filme.bin" || got.Size != uint64(len(plain)) {
		t.Fatalf("item: provider=%s nome=%s tamanho=%d", got.Provider, got.Filename, got.Size)
	}
	if !strings.HasPrefix(got.IdentityKey, "mega::") {
		t.Fatalf("identidade: %s", got.IdentityKey)
	}
	data, err := os.ReadFile(got.DestPath)
	if err != nil || !bytes.Equal(data, plain) {
		t.Fatalf("o arquivo gravado difere do original (erro %v, %d bytes)", err, len(data))
	}
	if server.Calls["download"] < 2 {
		t.Fatalf("o arquivo deveria ter sido baixado em partes (pedidos ao servidor: %d)", server.Calls["download"])
	}
}

// Retomada: o arquivo parcial já tem o começo em claro; o motor pede o resto com Range e decifra a
// partir da posição certa, sem começar de novo.
func TestMegaArquivoRetomaDoMeioDecifrando(t *testing.T) {
	plain := megaContent(300_000+7, 2)
	server := megafake.New(t, []megafake.File{{Path: "parcial.bin", Content: plain}})
	service := New(openEngineDB(t), 1)
	service.setAPIBase("mega.nz", server.URL)
	one := uint32(1)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "parcial.bin"), plain[:100_001], 0o644); err != nil {
		t.Fatal(err)
	}
	item, err := service.Add(context.Background(), AddRequest{URL: server.FileURLs[0], DestDir: dir, ParallelParts: &one})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath)
	if err != nil || !bytes.Equal(data, plain) {
		t.Fatalf("arquivo retomado difere do original (erro %v)", err)
	}
}

func TestMegaPastaBaixaSubpastasDecifradas(t *testing.T) {
	files := []megafake.File{
		{Path: "raiz.txt", Content: megaContent(1000, 3)},
		{Path: "t1/ep1.bin", Content: megaContent(70_000, 4)},
		{Path: "t1/extras/making.bin", Content: megaContent(5, 5)},
	}
	server := megafake.New(t, files)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("mega.nz", server.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: server.FolderURL, DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "Mega" || got.Filename != "Pasta Teste" || !strings.HasSuffix(got.IdentityKey, "::folder::") {
		t.Fatalf("item: provider=%s nome=%s identidade=%s", got.Provider, got.Filename, got.IdentityKey)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(got.DestPath, filepath.FromSlash(file.Path)))
		if err != nil || !bytes.Equal(data, file.Content) {
			t.Errorf("%s: erro %v, conteúdo igual=%v", file.Path, err, bytes.Equal(data, file.Content))
		}
	}
}

// Marcar um arquivo da pasta baixa só ele (o link individual vem do /file-info) e a identidade
// guarda a seleção; o que não foi marcado não é nem criado.
func TestMegaPastaBaixaSoOArquivoMarcado(t *testing.T) {
	files := []megafake.File{
		{Path: "a.bin", Content: megaContent(500, 6)},
		{Path: "sub/b.bin", Content: megaContent(800, 7)},
	}
	server := megafake.New(t, files)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("mega.nz", server.URL)
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.FolderURL, DestDir: t.TempDir(), SelectedChildren: []string{server.FileURLs[1]},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if _, err := os.Stat(filepath.Join(got.DestPath, "a.bin")); !os.IsNotExist(err) {
		t.Fatalf("a.bin não foi marcado e não devia existir: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(got.DestPath, "sub", "b.bin"))
	if err != nil || !bytes.Equal(data, files[1].Content) {
		t.Fatalf("sub/b.bin: erro %v", err)
	}
	if !strings.Contains(got.IdentityKey, server.FileURLs[1]) {
		t.Fatalf("a identidade deveria guardar a seleção: %s", got.IdentityKey)
	}
}

func TestMegaSelecaoQueNaoCasaFalha(t *testing.T) {
	server := megafake.New(t, []megafake.File{{Path: "a.bin", Content: []byte("x")}})
	service := New(openEngineDB(t), 1)
	service.setAPIBase("mega.nz", server.URL)
	_, err := service.Add(context.Background(), AddRequest{
		URL: server.FolderURL, DestDir: t.TempDir(), SelectedChildren: []string{"https://mega.nz/file/NAO#EXISTE"},
	})
	if err == nil || !strings.Contains(err.Error(), "Pasta pública do Mega vazia ou sem arquivos acessíveis") {
		t.Fatalf("erro = %v", err)
	}
}

// Cota de transferência estourada (-17): o link ainda entra na fila (nome e tamanho vêm de um
// comando que não gasta cota), e a tentativa de baixar vira "rate_limited" com o motivo, em vez de
// erro definitivo. O motor tenta de novo sozinho depois do tempo informado.
func TestMegaCotaEstouradaViraRateLimit(t *testing.T) {
	server := megafake.New(t, []megafake.File{{Path: "a.bin", Content: []byte("x")}})
	server.QuotaOnDownload = true
	service := New(openEngineDB(t), 1)
	service.setAPIBase("mega.nz", server.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: server.FileURLs[0], DestDir: t.TempDir()})
	if err != nil {
		t.Fatalf("o link deve entrar na fila mesmo sem cota: %v", err)
	}
	waitStatus(t, service, item.ID, "rate_limited")
	got := mustItem(t, service, item.ID)
	if got.Filename != "a.bin" || got.Error == nil || !strings.Contains(*got.Error, "cota de transferência") {
		t.Fatalf("item: nome=%s erro=%v", got.Filename, got.Error)
	}
}
