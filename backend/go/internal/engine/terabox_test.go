package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gdownloader-go/internal/providers/sites/teraboxfake"
)

// teraboxContent gera bytes repetíveis e sem padrão curto, para um erro de posição aparecer.
func teraboxContent(size int, salt byte) []byte {
	out := make([]byte, size)
	for i := range out {
		out[i] = byte(i*29+i/241) ^ salt
	}
	return out
}

// waitCounts espera o helper falso registrar a liberação (ela roda ao fim do arquivo, um instante
// depois de o item mudar de status).
func waitCounts(t *testing.T, server *teraboxfake.Server, prepared, released int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if gotPrepared, gotReleased := server.Counts(); gotPrepared == prepared && gotReleased == released {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	gotPrepared, gotReleased := server.Counts()
	t.Fatalf("preparados/liberados = %d/%d, esperado %d/%d", gotPrepared, gotReleased, prepared, released)
}

// Arquivo único: o motor pede ao helper para preparar, baixa do endereço devolvido mandando o
// cookie da sessão (sem ele o servidor responde 403), segue o redirect e apaga a cópia no fim.
func TestTeraboxArquivoUnicoBaixaComASessaoELiberaACopia(t *testing.T) {
	plain := teraboxContent(300_000+11, 1)
	server := teraboxfake.New(t, []teraboxfake.File{{Path: "filme.bin", Content: plain}}, true)
	server.Env(t)
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: server.ShareURL, DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "Terabox" || got.Filename != "filme.bin" || got.Size != uint64(len(plain)) {
		t.Fatalf("item: provider=%s nome=%s tamanho=%d", got.Provider, got.Filename, got.Size)
	}
	if !strings.HasPrefix(got.IdentityKey, "terabox::") || !strings.HasSuffix(got.IdentityKey, "::file::") {
		t.Fatalf("identidade: %s", got.IdentityKey)
	}
	data, err := os.ReadFile(got.DestPath)
	if err != nil || !bytes.Equal(data, plain) {
		t.Fatalf("o arquivo gravado difere do original (erro %v, %d bytes)", err, len(data))
	}
	waitCounts(t, server, 1, 1)
}

// Adicionar o link só lista: nada é salvo na conta do usuário até o download começar.
func TestTeraboxPlanoNaoPreparaArquivoNenhum(t *testing.T) {
	server := teraboxfake.New(t, []teraboxfake.File{
		{Path: "a.bin", Content: []byte("aaa")}, {Path: "sub/b.bin", Content: []byte("bbbb")},
	}, false)
	server.Env(t)
	planned, err := New(openEngineDB(t), 1).plan(context.Background(), server.ShareURL)
	if err != nil {
		t.Fatal(err)
	}
	if !planned.folder || len(planned.files) != 2 || planned.size != 7 || planned.filename != "Compartilhado" {
		t.Fatalf("plano: pasta=%v arquivos=%d tamanho=%d nome=%s", planned.folder, len(planned.files), planned.size, planned.filename)
	}
	if prepared, _ := server.Counts(); prepared != 0 {
		t.Fatalf("o plano não pode salvar nada na conta (preparados: %d)", prepared)
	}
}

func TestTeraboxPastaBaixaSubpastasEUmaCopiaPorVez(t *testing.T) {
	files := []teraboxfake.File{
		{Path: "raiz.bin", Content: teraboxContent(1000, 2)},
		{Path: "Medio/p1.bin", Content: teraboxContent(70_000, 3)},
		{Path: "Medio/extras/p2.bin", Content: teraboxContent(5, 4)},
	}
	server := teraboxfake.New(t, files, false)
	server.Env(t)
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: server.ShareURL, DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	if got.Provider != "Terabox" || got.Filename != "Compartilhado" || !strings.HasSuffix(got.IdentityKey, "::folder::") {
		t.Fatalf("item: provider=%s nome=%s identidade=%s", got.Provider, got.Filename, got.IdentityKey)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(got.DestPath, filepath.FromSlash(file.Path)))
		if err != nil || !bytes.Equal(data, file.Content) {
			t.Errorf("%s: erro %v, conteúdo igual=%v", file.Path, err, bytes.Equal(data, file.Content))
		}
	}
	waitCounts(t, server, 3, 3)
}

// Marcar um arquivo da pasta baixa só ele (o link individual vem do /file-info): o resto nem é
// preparado, então nada dele passa pela conta do usuário.
func TestTeraboxPastaBaixaSoOArquivoMarcado(t *testing.T) {
	files := []teraboxfake.File{
		{Path: "a.bin", Content: teraboxContent(500, 5)},
		{Path: "sub/b.bin", Content: teraboxContent(800, 6)},
	}
	server := teraboxfake.New(t, files, false)
	server.Env(t)
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.ShareURL, DestDir: t.TempDir(), SelectedChildren: []string{server.FileURLs[1]},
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
	waitCounts(t, server, 1, 1)
}

func TestTeraboxSelecaoQueNaoCasaFalha(t *testing.T) {
	server := teraboxfake.New(t, []teraboxfake.File{{Path: "a.bin", Content: []byte("x")}}, false)
	server.Env(t)
	_, err := New(openEngineDB(t), 1).Add(context.Background(), AddRequest{
		URL: server.ShareURL, DestDir: t.TempDir(), SelectedChildren: []string{"https://www.terabox.com/sharing/link?surl=NAO"},
	})
	if err == nil || !strings.Contains(err.Error(), "Compartilhamento do TeraBox vazio") {
		t.Fatalf("erro = %v", err)
	}
}

// Retomada: o começo do arquivo já está no disco; o motor pede só o resto com Range, ao endereço
// novo que o helper prepara a cada tentativa (o endereço expira em ~1 h).
func TestTeraboxArquivoRetomaDoMeio(t *testing.T) {
	plain := teraboxContent(400_000+3, 7)
	server := teraboxfake.New(t, []teraboxfake.File{{Path: "parcial.bin", Content: plain}}, true)
	server.Env(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "parcial.bin"), plain[:150_001], 0o644); err != nil {
		t.Fatal(err)
	}
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: server.ShareURL, DestDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	data, err := os.ReadFile(mustItem(t, service, item.ID).DestPath)
	if err != nil || !bytes.Equal(data, plain) {
		t.Fatalf("arquivo retomado difere do original (erro %v, %d bytes)", err, len(data))
	}
	waitCounts(t, server, 1, 1)
}

// Arquivo que sumiu do compartilhamento é falha definitiva (não adianta tentar de novo), e o
// motivo do helper chega ao item.
func TestTeraboxArquivoRemovidoViraErroDefinitivo(t *testing.T) {
	server := teraboxfake.New(t, []teraboxfake.File{{Path: "a.bin", Content: []byte("conteudo")}}, true)
	server.Env(t)
	server.PrepareError = `O arquivo "a.bin" não está mais nesta pasta compartilhada do TeraBox.`
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: server.ShareURL, DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "error")
	got := mustItem(t, service, item.ID)
	if got.Error == nil || !strings.Contains(*got.Error, "não está mais nesta pasta compartilhada") {
		t.Fatalf("erro do item: %v", got.Error)
	}
}

// Cancelar enquanto o helper ainda salva o arquivo na conta: a cópia que ele acabar criando é
// apagada mesmo assim, porque o motor pede a liberação do lease ao desistir.
func TestTeraboxCancelarDuranteOPreparoApagaACopia(t *testing.T) {
	server := teraboxfake.New(t, []teraboxfake.File{{Path: "a.bin", Content: teraboxContent(1000, 8)}}, true)
	server.Env(t)
	server.PrepareDelay = 300 * time.Millisecond
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: server.ShareURL, DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if err := service.Cancel(item.ID); err != nil {
		t.Fatal(err)
	}
	waitCounts(t, server, 1, 1)
}
