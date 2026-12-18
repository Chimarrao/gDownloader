package archivepasswords

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/db/migrations"
)

func TestSenhaManualNaoRebaixaOrigemAuto(t *testing.T) {
	ctx := context.Background()
	database := openTestDB(t)
	if err := RecordSuccess(ctx, database, " segredo ", "auto"); err != nil {
		t.Fatal(err)
	}
	if err := Add(ctx, database, "segredo", "manual"); err != nil {
		t.Fatal(err)
	}
	items, err := List(ctx, database, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("esperava 1 senha, veio %d", len(items))
	}
	if items[0].Source != "auto" {
		t.Fatalf("origem auto não pode virar manual, veio %q", items[0].Source)
	}
	if items[0].SuccessCount != 1 {
		t.Fatalf("contador: %d", items[0].SuccessCount)
	}
	if items[0].Password != "segredo" {
		t.Fatalf("senha normalizada: %q", items[0].Password)
	}

	if err := RecordSuccess(ctx, database, "segredo", "auto"); err != nil {
		t.Fatal(err)
	}
	items, err = List(ctx, database, 10)
	if err != nil {
		t.Fatal(err)
	}
	if items[0].SuccessCount != 2 || items[0].LastUsedAt == nil {
		t.Fatalf("sucesso não somou: %+v", items[0])
	}

	if err := Forget(ctx, database, "segredo"); err != nil {
		t.Fatal(err)
	}
	items, err = List(ctx, database, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("senha devia sumir, veio %+v", items)
	}
}

func TestSenhaVaziaNaoGrava(t *testing.T) {
	database := openTestDB(t)
	if err := Add(context.Background(), database, "   ", "manual"); err != nil {
		t.Fatal(err)
	}
	items, err := List(context.Background(), database, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("vazio não pode gravar: %+v", items)
	}
}

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "senhas.sqlite")
	database, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := migrations.Run(database); err != nil {
		t.Fatal(err)
	}
	return database
}
