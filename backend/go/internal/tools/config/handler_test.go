package config

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/db/migrations"
)

// openConfigDB abre um SQLite temporário já migrado, que os testes fecham no
// t.Cleanup, para exercitar os handlers sem tocar no banco real do usuário.
func openConfigDB(t *testing.T) *sql.DB {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "config.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := migrations.Run(database); err != nil {
		t.Fatal(err)
	}
	return database
}

// callHandler executa um handler de config com método, alvo e corpo dados.
func callHandler(
	t *testing.T,
	handler func(http.ResponseWriter, *http.Request, *sql.DB),
	database *sql.DB,
	method, target, body string,
) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	handler(rec, request, database)
	return rec
}

func TestPublicSettingsSalvaELeDeVolta(t *testing.T) {
	database := openConfigDB(t)

	missing := callHandler(t, LoadPublicSettings, database, http.MethodGet, "/config/public", "")
	if missing.Code != http.StatusOK {
		t.Fatalf("sem linha salva veio %d %s, esperava 200 com os padrões", missing.Code, missing.Body.String())
	}
	var defaults map[string]any
	if err := json.Unmarshal(missing.Body.Bytes(), &defaults); err != nil {
		t.Fatalf("padrões não são JSON válido (%s): %v", missing.Body.String(), err)
	}
	if defaults["theme"] != "light" || defaults["maxConcurrentDownloads"] != float64(3) {
		t.Fatalf("padrões vieram %v, esperava theme=light e maxConcurrentDownloads=3", defaults)
	}
	for _, key := range []string{"accentColor", "proxyUsername", "proxyPassword"} {
		if value, exists := defaults[key]; !exists || value != nil {
			t.Fatalf("campo %s devia existir como null, veio exists=%v value=%v", key, exists, value)
		}
	}

	saved := callHandler(t, UpdatePublicSettings, database, http.MethodPost, "/config/public", `{"theme":"dark","campoNovo":true}`)
	if saved.Code != http.StatusNoContent {
		t.Fatalf("POST válido veio %d (%s), esperava 204", saved.Code, saved.Body.String())
	}
	raw, found, err := db.KV(database, "public_settings")
	if err != nil || !found {
		t.Fatalf("linha public_settings não foi gravada: found=%v err=%v", found, err)
	}
	if !strings.Contains(raw, `"campoNovo":true`) {
		t.Fatalf("campo desconhecido devia ser preservado no JSON bruto, veio %s", raw)
	}

	loaded := callHandler(t, LoadPublicSettings, database, http.MethodGet, "/config/public", "")
	if loaded.Code != http.StatusOK {
		t.Fatalf("GET depois do POST veio %d (%s), esperava 200", loaded.Code, loaded.Body.String())
	}
	var settings map[string]any
	if err := json.Unmarshal(loaded.Body.Bytes(), &settings); err != nil {
		t.Fatalf("GET devolveu JSON inválido (%s): %v", loaded.Body.String(), err)
	}
	if settings["theme"] != "dark" {
		t.Fatalf("theme veio %v, esperava dark", settings["theme"])
	}
}

func TestPublicSettingsRecusaCorpoQueNaoEhObjeto(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "corpo vazio", body: ""},
		{name: "json truncado", body: "{"},
		{name: "array", body: "[]"},
		{name: "número", body: "42"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			database := openConfigDB(t)
			rec := callHandler(t, UpdatePublicSettings, database, http.MethodPost, "/config/public", tc.body)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "JSON inválido") {
				t.Fatalf("corpo %q veio %d %s, esperava 400 JSON inválido", tc.body, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestSecureSettingsSalvaELeDeVolta(t *testing.T) {
	database := openConfigDB(t)

	invalid := callHandler(t, UpdateSecureSettings, database, http.MethodPost, "/config/secure", "{")
	if invalid.Code != http.StatusBadRequest || !strings.Contains(invalid.Body.String(), "JSON inválido") {
		t.Fatalf("JSON inválido veio %d %s, esperava 400", invalid.Code, invalid.Body.String())
	}

	saved := callHandler(t, UpdateSecureSettings, database, http.MethodPost, "/config/secure", `{"nopechaApiKey":"segredo"}`)
	if saved.Code != http.StatusNoContent {
		t.Fatalf("POST válido veio %d (%s), esperava 204", saved.Code, saved.Body.String())
	}

	loaded := callHandler(t, LoadSecureSettings, database, http.MethodGet, "/config/secure", "")
	if loaded.Code != http.StatusOK || !strings.Contains(loaded.Body.String(), `"nopechaApiKey":"segredo"`) {
		t.Fatalf("GET devia devolver a credencial salva: %d %s", loaded.Code, loaded.Body.String())
	}
}

func TestLegacyMigrationsSemTabelaDevolveListaVazia(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "sem_migracoes.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })

	rec := callHandler(t, LoadLegacyMigrations, database, http.MethodGet, "/config/legacy-migrations", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("sem a tabela veio %d %q, esperava 200 []", rec.Code, rec.Body.String())
	}
}

func TestLegacyMigrationsListaERegistroIdempotente(t *testing.T) {
	database := openConfigDB(t)

	initial := callHandler(t, LoadLegacyMigrations, database, http.MethodGet, "/config/legacy-migrations", "")
	if initial.Code != http.StatusOK {
		t.Fatalf("listagem inicial veio %d %s, esperava 200", initial.Code, initial.Body.String())
	}
	var before []struct {
		Version int64 `json:"version"`
	}
	if err := json.Unmarshal(initial.Body.Bytes(), &before); err != nil {
		t.Fatalf("listagem inicial inválida (%s): %v", initial.Body.String(), err)
	}
	if len(before) != 0 {
		t.Fatalf("banco novo devia ter 0 migrações de configuração, veio %d", len(before))
	}

	invalid := callHandler(t, RecordLegacyMigration, database, http.MethodPost, "/config/legacy-migrations", "{")
	if invalid.Code != http.StatusBadRequest || !strings.Contains(invalid.Body.String(), "JSON inválido") {
		t.Fatalf("JSON inválido veio %d %s, esperava 400", invalid.Code, invalid.Body.String())
	}

	for _, body := range []string{
		`{"version":999,"name":"primeira"}`,
		`{"version":999,"name":"primeira"}`,
		`{"version":1000,"name":"segunda"}`,
	} {
		rec := callHandler(t, RecordLegacyMigration, database, http.MethodPost, "/config/legacy-migrations", body)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("registro %s veio %d (%s), esperava 204", body, rec.Code, rec.Body.String())
		}
	}

	listed := callHandler(t, LoadLegacyMigrations, database, http.MethodGet, "/config/legacy-migrations", "")
	if listed.Code != http.StatusOK {
		t.Fatalf("listagem veio %d %s, esperava 200", listed.Code, listed.Body.String())
	}
	var items []struct {
		Version   int64  `json:"version"`
		Name      string `json:"name"`
		AppliedAt uint64 `json:"appliedAt"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &items); err != nil {
		t.Fatalf("listagem inválida (%s): %v", listed.Body.String(), err)
	}
	if len(items) != 2 {
		t.Fatalf("esperava 2 migrações de configuração (sem duplicar), veio %d", len(items))
	}
	previousVersion := int64(0)
	for _, item := range items {
		if item.Version <= previousVersion {
			t.Fatalf("versões deviam vir em ordem crescente, veio %d depois de %d", item.Version, previousVersion)
		}
		previousVersion = item.Version
		if item.Version == 999 && (item.Name != "primeira" || item.AppliedAt == 0) {
			t.Fatalf("migração 999 devia manter nome e horário: %+v", item)
		}
	}
}

func TestLegacyMigrationsBancoAntigoComTabelaDeEsquema(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "antigo.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })

	// Simula um banco criado pela versão antiga do Go, que gravava as
	// migrações de esquema na tabela legacy_config_migrations.
	if _, err := database.Exec(`CREATE TABLE legacy_config_migrations(version INTEGER PRIMARY KEY, name TEXT, applied_at INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO legacy_config_migrations(version,name,applied_at) VALUES(1,'create_core_tables',100)`); err != nil {
		t.Fatal(err)
	}

	if err := migrations.Run(database); err != nil {
		t.Fatalf("migrations.Run falhou em banco antigo: %v", err)
	}

	var schemaCount int
	if err := database.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&schemaCount); err != nil {
		t.Fatalf("schema_migrations não foi preenchida: %v", err)
	}
	if schemaCount == 0 {
		t.Fatal("schema_migrations devia ter as migrações aplicadas")
	}

	var oldCount int
	if err := database.QueryRow(`SELECT COUNT(*) FROM legacy_config_migrations`).Scan(&oldCount); err != nil {
		t.Fatal(err)
	}
	if oldCount != 1 {
		t.Fatalf("linha antiga do usuário foi alterada: veio %d, esperava 1", oldCount)
	}

	rec := callHandler(t, LoadLegacyMigrations, database, http.MethodGet, "/config/legacy-migrations", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("endpoint devia ignorar a tabela antiga e devolver [], veio %d %q", rec.Code, rec.Body.String())
	}
}

func TestTorRuntimeEDownloadConfigSempreRespondem204(t *testing.T) {
	oldEngine := torrentEngine
	torrentEngine = nil
	t.Cleanup(func() { torrentEngine = oldEngine })

	cases := []struct {
		name    string
		body    string
		handler func(http.ResponseWriter, *http.Request, *sql.DB)
	}{
		{name: "tor com porta", body: `{"socks_port":9050}`, handler: UpdateTorRuntime},
		{name: "tor desligado com null", body: `{"socks_port":null}`, handler: UpdateTorRuntime},
		{name: "tor com json inválido", body: "{", handler: UpdateTorRuntime},
		{name: "download config", body: `{"max_concurrent_downloads":3}`, handler: UpdateDownloadConfig},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			database := openConfigDB(t)
			rec := callHandler(t, tc.handler, database, http.MethodPost, "/config", tc.body)
			if rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
				t.Fatalf("veio %d %q, esperava 204 sem corpo", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestTestProxyDevolveStubFixado(t *testing.T) {
	database := openConfigDB(t)
	rec := callHandler(t, TestProxy, database, http.MethodGet, "/config/test-proxy", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status veio %d, esperava 200", rec.Code)
	}
	var body struct {
		IP    string `json:"ip"`
		IsTor bool   `json:"isTor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("corpo inválido (%s): %v", rec.Body.String(), err)
	}
	if body.IP != "127.0.0.1" || body.IsTor {
		t.Fatalf("stub veio %+v, esperava ip 127.0.0.1 e isTor false", body)
	}
}
