package db

import (
	"database/sql"
	"path/filepath"
	"testing"

	"gdownloader-go/internal/db/migrations"
)

func TestSearchHistoryFiltraHostEDia(t *testing.T) {
	database := openHistoryDB(t)
	_, err := database.Exec(`
		INSERT INTO download_history (id, url, title, host, thumbnail, date, format_id, updated_at)
		VALUES
		('1', 'https://www.Mega.nz/file/a', 'Alpha', 'mega.nz', '', '2026-01-02T10:00:00Z', '', 1),
		('2', 'https://example.com/b', 'Beta', 'example.com', '', '2026-01-03T10:00:00Z', '', 2)`)
	if err != nil {
		t.Fatal(err)
	}
	host := "MEGA.NZ"
	day := "2026-01-02"
	items, err := SearchHistory(database, nil, &host, &day, &day, 0, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "1" {
		t.Fatalf("filtro: %+v", items)
	}
}

func TestFTSMatchQueryIgualAoRust(t *testing.T) {
	if got := FTSMatchQuery("  olá mundo! "); got != `"olá"* "mundo"*` {
		t.Fatalf("fts: %q", got)
	}
	if got := FTSMatchQuery("!!!"); got != "" {
		t.Fatalf("fts vazio: %q", got)
	}
}

func TestHistoryHostTiraWWW(t *testing.T) {
	if got := HistoryHost("https://user:pw@www.Mega.nz:443/file"); got != "mega.nz" {
		t.Fatalf("host: %q", got)
	}
}

func openHistoryDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := Open(filepath.Join(t.TempDir(), "hist.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := migrations.Run(database); err != nil {
		t.Fatal(err)
	}
	return database
}
