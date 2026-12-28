package applog

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPastaDeLogsFicaAoLadoDoBanco(t *testing.T) {
	cases := []struct{ name, db, want string }{
		{name: "pasta database", db: "/x/backend/database/gdownloader.db", want: "/x/backend/logs"},
		{name: "outra pasta", db: "/x/dados/gdownloader.db", want: "/x/dados/logs"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := LogDir(tc.db); got != tc.want {
				t.Fatalf("veio %q, esperava %q", got, tc.want)
			}
		})
	}
}

// O arquivo do dia recebe a linha; passando para o dia seguinte abre outro arquivo.
func TestArquivoTrocaQuandoODiaMuda(t *testing.T) {
	dir := t.TempDir()
	clock := time.Date(2026, 12, 27, 23, 59, 0, 0, time.UTC)
	writer := &dailyWriter{dir: dir, now: func() time.Time { return clock }}
	defer writer.close()
	_, _ = writer.Write([]byte("primeira\n"))
	clock = clock.Add(2 * time.Minute)
	_, _ = writer.Write([]byte("segunda\n"))
	for name, want := range map[string]string{"app.log.2026-12-27": "primeira\n", "app.log.2026-12-28": "segunda\n"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != want {
			t.Errorf("%s: %q (%v), esperava %q", name, got, err, want)
		}
	}
}

func TestLogsAntigosSaemDoDisco(t *testing.T) {
	dir := t.TempDir()
	old, recent := filepath.Join(dir, "app.log.2026-01-01"), filepath.Join(dir, "app.log.2026-12-20")
	other := filepath.Join(dir, "outro.txt")
	for _, path := range []string{old, recent, other} {
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	_ = os.Chtimes(old, now.Add(-20*24*time.Hour), now.Add(-20*24*time.Hour))
	_ = os.Chtimes(other, now.Add(-30*24*time.Hour), now.Add(-30*24*time.Hour))
	removeOld(dir, now)
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Error("o log de 20 dias deveria ter sido apagado")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Error("o log recente deveria ficar")
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("arquivo que não é log não deve ser mexido")
	}
}
