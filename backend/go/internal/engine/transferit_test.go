package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gdownloader-go/internal/providers/sites/transferitfake"
)

const transferLink = "https://transfer.it/t/" + transferitfake.Handle

func transferFiles() []transferitfake.File {
	return []transferitfake.File{
		{Name: "episódio 1.bin", Content: teraboxContent(300_000+13, 6)},
		{Name: "extras.bin", Content: teraboxContent(70_001, 7)},
	}
}

// Várias peças: vira pasta, cada arquivo decifrado (nome e conteúdo) com o endereço pedido na hora.
func TestTransferItPastaDecifraNomesEConteudo(t *testing.T) {
	files := transferFiles()
	server := transferitfake.New(t, "Minha Transferência", files)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("transfer.it", server.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: transferLink, DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if item.Provider != "Transfer.it" || !item.IsFolder || item.Filename != "Minha Transferência" || len(item.Children) != 2 {
		t.Fatalf("item: provider=%s pasta=%v nome=%s filhos=%d", item.Provider, item.IsFolder, item.Filename, len(item.Children))
	}
	if !strings.HasPrefix(item.IdentityKey, "transferit::") {
		t.Fatalf("identidade: %s", item.IdentityKey)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(got.DestPath, file.Name))
		if err != nil || !bytes.Equal(data, file.Content) {
			t.Errorf("%s: erro %v, conteúdo igual=%v", file.Name, err, bytes.Equal(data, file.Content))
		}
	}
}

func TestTransferItBaixaSoOMarcado(t *testing.T) {
	files := transferFiles()
	server := transferitfake.New(t, "Minha Transferência", files)
	service := New(openEngineDB(t), 1)
	service.setAPIBase("transfer.it", server.URL)
	item, err := service.Add(context.Background(), AddRequest{URL: transferLink, DestDir: t.TempDir(), SelectedChildren: []string{server.SourceURL(1)}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if _, err := os.Stat(filepath.Join(got.DestPath, "episódio 1.bin")); !os.IsNotExist(err) {
		t.Fatalf("o episódio não foi marcado: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(got.DestPath, "extras.bin")); err != nil || !bytes.Equal(data, files[1].Content) {
		t.Fatalf("extras: erro %v", err)
	}
}

func TestTransferItSelecaoQueNaoCasaFalha(t *testing.T) {
	server := transferitfake.New(t, "x", transferFiles())
	service := New(openEngineDB(t), 1)
	service.setAPIBase("transfer.it", server.URL)
	_, err := service.Add(context.Background(), AddRequest{URL: transferLink, DestDir: t.TempDir(), SelectedChildren: []string{"https://transfer.it/t/x#n=nao"}})
	if err == nil || !strings.Contains(err.Error(), "Transfer.it sem arquivos selecionados") {
		t.Fatalf("erro = %v", err)
	}
}

// Um arquivo só: download único, decifrado, em 3 partes paralelas e com retomada do meio
// (o contador do AES-CTR permite começar de qualquer ponto).
func TestTransferItArquivoUnicoEmPartesEComRetomada(t *testing.T) {
	file := transferitfake.File{Name: "unico.bin", Content: teraboxContent(6<<20+17, 8)}
	server := transferitfake.New(t, "Um", []transferitfake.File{file})
	service := New(openEngineDB(t), 1)
	service.setAPIBase("transfer.it", server.URL)
	parts := uint32(3)
	item, err := service.Add(context.Background(), AddRequest{URL: transferLink, DestDir: t.TempDir(), ParallelParts: &parts})
	if err != nil {
		t.Fatal(err)
	}
	if item.IsFolder || item.Filename != "unico.bin" || item.Size != uint64(len(file.Content)) {
		t.Fatalf("item: pasta=%v nome=%s tamanho=%d", item.IsFolder, item.Filename, item.Size)
	}
	waitStatus(t, service, item.ID, "complete")
	if data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath); err != nil || !bytes.Equal(data, file.Content) {
		t.Fatalf("arquivo decifrado difere do original (erro %v)", err)
	}
}
