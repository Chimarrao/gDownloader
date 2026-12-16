package engine

import (
	"context"
	"testing"
)

// Só os providers que o motor assumiu voltam do banco, e um download que
// estava baixando na hora em que o app fechou volta como pendente.
func TestRestoreCarregaSoOsProvidersDoMotor(t *testing.T) {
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
	service.SetProviders([]string{"PixelDrain"})
	if err := service.Restore(ctx); err != nil {
		t.Fatalf("restaurar: %v", err)
	}

	if !service.Has("px-1") || !service.Has("px-2") {
		t.Fatalf("downloads do PixelDrain deviam voltar")
	}
	if service.Has("mg-1") {
		t.Fatalf("download do Mega pertence ao Rust e não podia voltar")
	}
	interrupted := itemByID(t, service, "px-1")
	if interrupted.Status != "pending" || interrupted.BytesDownloaded != 10 {
		t.Fatalf("baixando devia voltar pendente com os bytes: %+v", interrupted)
	}
	if finished := itemByID(t, service, "px-2"); finished.Status != "complete" {
		t.Fatalf("concluído devia continuar concluído: %+v", finished)
	}
}

// Direct HTTP só vale para http/https: um texto solto ou ftp:// não é do motor
// e precisa continuar indo ao Rust, que responde 400 como sempre fez.
func TestOwnsURLDirectHTTPApenasHTTPouHTTPS(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.SetProviders([]string{"Direct HTTP"})
	tests := []struct {
		name string
		url  string
		want bool
	}{
		{name: "http direto é do motor", url: "https://exemplo.com/a.zip", want: true},
		{name: "http sem tls é do motor", url: "http://exemplo.com/a.zip", want: true},
		{name: "ftp não é do motor", url: "ftp://exemplo.com/a.zip", want: false},
		{name: "texto solto não é do motor", url: "não é url", want: false},
		{name: "host do Rust não é do motor", url: "https://mega.nz/file/AbCdEfGh#key", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := service.OwnsURL(tc.url); got != tc.want {
				t.Errorf("OwnsURL(%q) = %v, quer %v", tc.url, got, tc.want)
			}
		})
	}
}

func TestOwnsURLSoParaProviderHabilitado(t *testing.T) {
	service := New(openEngineDB(t), 1)
	if service.OwnsURL("https://pixeldrain.com/u/abc") {
		t.Fatal("com a lista vazia o motor não assume nada")
	}
	service.SetProviders([]string{"PixelDrain"})
	if !service.OwnsURL("https://pixeldrain.com/u/abc") {
		t.Fatal("PixelDrain habilitado devia ser do motor")
	}
	if service.OwnsURL("https://mega.nz/file/abc#key") {
		t.Fatal("Mega não está habilitado")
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
