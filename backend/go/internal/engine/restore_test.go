package engine

import (
	"context"
	"os"
	"testing"
)

// Toda a fila volta do banco, qualquer que seja o provider, e um download que estava baixando na
// hora em que o app fechou volta como pendente, com os bytes.
func TestRestoreCarregaTodaAFila(t *testing.T) {
	database := openEngineDB(t)
	ctx := context.Background()
	rows := []Item{
		{ID: "px-1", URL: "https://pixeldrain.com/u/a", Provider: "PixelDrain", Filename: "a.bin",
			DestPath: "/tmp/a.bin", Status: "downloading", BytesDownloaded: 10, CreatedAt: 1},
		{ID: "mg-1", URL: "https://mega.nz/file/x", Provider: "Mega", Filename: "m.bin",
			DestPath: "/tmp/m.bin", Status: "pending", CreatedAt: 2},
		{ID: "px-2", URL: "https://pixeldrain.com/u/b", Provider: "PixelDrain", Filename: "b.bin",
			DestPath: "/tmp/b.bin", Status: "complete", CreatedAt: 3},
	}
	for _, row := range rows {
		if err := Save(ctx, database, row); err != nil {
			t.Fatalf("gravar %s: %v", row.ID, err)
		}
	}

	service := New(database, 1)
	service.pausedAll = true // não deixa o agendador tentar baixar de verdade
	if err := service.Restore(ctx); err != nil {
		t.Fatalf("restaurar: %v", err)
	}

	if !service.Has("px-1") || !service.Has("px-2") || !service.Has("mg-1") {
		t.Fatalf("a fila inteira devia voltar")
	}
	interrupted := itemByID(t, service, "px-1")
	if interrupted.Status != "pending" || interrupted.BytesDownloaded != 10 {
		t.Fatalf("baixando devia voltar pendente com os bytes: %+v", interrupted)
	}
	if finished := itemByID(t, service, "px-2"); finished.Status != "complete" {
		t.Fatalf("concluído devia continuar concluído: %+v", finished)
	}
}

// A espera de um limite que já passou é desfeita; a que ainda vale mostra o tempo que falta; quem
// terminou em falha perde os temporários órfãos.
func TestRestoreAcertaEsperasETemporarios(t *testing.T) {
	database := openEngineDB(t)
	ctx := context.Background()
	dir := t.TempDir()
	past, future := nowUnix()-60, nowUnix()+600
	failedDest := dir + "/falhou.bin"
	if err := os.WriteFile(failedDest+".part0", []byte("lixo"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, row := range []Item{
		{ID: "vencido", Provider: "Rapidgator", Status: "rate_limited", RetryAt: &past, CreatedAt: 1, DestPath: dir + "/v.bin"},
		{ID: "esperando", Provider: "Rapidgator", Status: "rate_limited", RetryAt: &future, CreatedAt: 2, DestPath: dir + "/e.bin"},
		{ID: "falhou", Provider: "Direct HTTP", Status: "error", CreatedAt: 3, DestPath: failedDest},
	} {
		if err := Save(ctx, database, row); err != nil {
			t.Fatal(err)
		}
	}
	service := New(database, 1)
	service.pausedAll = true
	if err := service.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if got := itemByID(t, service, "vencido"); got.Status != "pending" || got.RetryAt != nil {
		t.Fatalf("limite vencido deveria voltar pendente: %+v", got)
	}
	if got := itemByID(t, service, "esperando"); got.Status != "rate_limited" || got.EtaSecs == 0 || got.EtaSecs > 600 {
		t.Fatalf("limite vigente deveria mostrar o tempo que falta: %+v", got)
	}
	if _, err := os.Stat(failedDest + ".part0"); !os.IsNotExist(err) {
		t.Fatalf("o temporário do download que falhou deveria ter sido apagado: %v", err)
	}
}

func itemByID(t *testing.T, service *Service, id string) Item {
	t.Helper()
	for _, item := range service.List() {
		if item.ID == id {
			return item
		}
	}
	t.Fatalf("item %s não está na fila", id)
	return Item{}
}
