package engine

import (
	"context"
	"testing"
)

// Dois itens com a mesma identidade viram um grupo "identity_key"; dois do histórico com o mesmo
// SHA-256 viram um grupo "sha256". Item sozinho não forma grupo.
func TestDuplicadosAgrupamPorIdentidadeEPorHash(t *testing.T) {
	database := openEngineDB(t)
	service := New(database, 1)
	for _, item := range []Item{
		{ID: "a", URL: "https://x/1", Filename: "um.bin", Provider: "Direct HTTP", Status: "complete", IdentityKey: "direct::1", CreatedAt: 10},
		{ID: "b", URL: "https://x/1?b", Filename: "um.bin", Provider: "Direct HTTP", Status: "complete", IdentityKey: "direct::1", CreatedAt: 20},
		{ID: "c", URL: "https://x/2", Filename: "dois.bin", Provider: "Direct HTTP", Status: "complete", IdentityKey: "direct::2", CreatedAt: 30},
	} {
		if err := Save(context.Background(), database, item); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"h1", "h2"} {
		if _, err := database.Exec(`INSERT INTO download_history (id, url, title, date, output_path, updated_at, sha256_hash, host)
			VALUES (?, 'https://h/'||?, 'hist.bin', 5, '/tmp/hist.bin', 5, 'abc123', 'h')`, id, id); err != nil {
			t.Fatal(err)
		}
	}
	groups, err := service.Duplicates()
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 2 {
		t.Fatalf("grupos = %+v", groups)
	}
	if groups[0].Kind != "identity_key" || groups[0].Key != "direct::1" || len(groups[0].Items) != 2 {
		t.Fatalf("grupo da fila: %+v", groups[0])
	}
	if groups[1].Kind != "sha256" || groups[1].Key != "abc123" || len(groups[1].Items) != 2 || groups[1].Items[0].Provider != "history" {
		t.Fatalf("grupo do histórico: %+v", groups[1])
	}
}

// O Capturador pergunta por links: o que está na fila vence o histórico, o fragmento é ignorado e a
// chave da resposta é o link como foi enviado.
func TestLinksConhecidosPelaFilaEPeloHistorico(t *testing.T) {
	database := openEngineDB(t)
	service := New(database, 1)
	service.seed(Item{ID: "q1", URL: "https://x/fila", Filename: "fila.bin", Provider: "Direct HTTP", Status: "rate_limited"})
	if _, err := database.Exec(`INSERT INTO download_history (id, url, title, date, updated_at, host) VALUES ('h1', 'https://x/velho', 'velho.bin', 1, 1, 'x')`); err != nil {
		t.Fatal(err)
	}
	known, err := service.KnownURLs([]string{" https://x/fila#abc ", "https://x/velho", "https://x/novo"})
	if err != nil {
		t.Fatal(err)
	}
	if got := known[" https://x/fila#abc "]; got != (KnownEntry{Location: "queue", Status: "RateLimited", Filename: "fila.bin"}) {
		t.Fatalf("fila: %+v", got)
	}
	if got := known["https://x/velho"]; got != (KnownEntry{Location: "history", Status: "Complete", Filename: "velho.bin"}) {
		t.Fatalf("histórico: %+v", got)
	}
	if _, found := known["https://x/novo"]; found || len(known) != 2 {
		t.Fatalf("link desconhecido não entra: %+v", known)
	}
}
