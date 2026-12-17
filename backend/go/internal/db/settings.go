package db

import (
	"database/sql"
	"encoding/json"

	"gdownloader-go/internal/models"
)

// loadPublicSettings lê a linha 'public_settings' da tabela app_kv e faz o
// unmarshal do JSON gravado. Devolve erro se a chave não existir (a interface
// recebe 404/500 e o chamador decide) ou se o JSON estiver inválido.
func loadPublicSettings(db *sql.DB) (models.PublicSettings, error) {
	var raw string
	err := db.QueryRow(`SELECT value FROM app_kv WHERE key='public_settings'`).Scan(&raw)
	if err != nil {
		return models.PublicSettings{}, err
	}
	var s models.PublicSettings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return models.PublicSettings{}, err
	}
	return s, nil
}

// savePublicSettings serializa as configurações públicas em JSON e grava em
// app_kv na chave 'public_settings', criando a linha ou sobrescrevendo o
// valor e o updated_at (segundos Unix calculados pelo próprio SQLite).
func savePublicSettings(db *sql.DB, s models.PublicSettings) error {
	b, _ := json.Marshal(s)
	_, err := db.Exec(`INSERT INTO app_kv(key,value,updated_at) VALUES('public_settings',?,strftime('%s','now')) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, string(b))
	return err
}

// loadSecureSettings lê a chave 'secure_settings' de app_kv e devolve o
// struct já decodificado. As credenciais ficam no mesmo banco do resto da
// configuração, só separadas por chave; erro acontece quando a chave ainda não
// foi gravada ou o JSON está corrompido.
func loadSecureSettings(db *sql.DB) (models.SecureSettings, error) {
	var raw string
	err := db.QueryRow(`SELECT value FROM app_kv WHERE key='secure_settings'`).Scan(&raw)
	if err != nil {
		return models.SecureSettings{}, err
	}
	var s models.SecureSettings
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return models.SecureSettings{}, err
	}
	return s, nil
}

// saveSecureSettings grava as credenciais (tokens, senhas de sites etc.) como
// JSON na chave 'secure_settings' de app_kv, substituindo o valor anterior e
// atualizando updated_at. É o par de loadSecureSettings.
func saveSecureSettings(db *sql.DB, s models.SecureSettings) error {
	b, _ := json.Marshal(s)
	_, err := db.Exec(`INSERT INTO app_kv(key,value,updated_at) VALUES('secure_settings',?,strftime('%s','now')) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, string(b))
	return err
}

// LoadPublicSettings é a porta de entrada exportada para GET /config/public:
// só delega a loadPublicSettings e existe para os handlers de fora do pacote
// não precisarem conhecer a chave usada em app_kv.
func LoadPublicSettings(db *sql.DB) (models.PublicSettings, error) { return loadPublicSettings(db) }

// SavePublicSettings grava o struct de configurações públicas (o mesmo que
// loadPublicSettings lê) e propaga o erro de escrita para o handler.
func SavePublicSettings(db *sql.DB, s models.PublicSettings) error { return savePublicSettings(db, s) }

// LoadSecureSettings entrega o struct seguro ao GET /config/secure e a quem
// precisa de credenciais (ex.: providers/handler.go lê tokens de sites).
func LoadSecureSettings(db *sql.DB) (models.SecureSettings, error) { return loadSecureSettings(db) }

// SaveSecureSettings persiste credenciais atualizadas vindas da interface ou
// do acesso remoto, sobrescrevendo o JSON anterior da chave 'secure_settings'.
func SaveSecureSettings(db *sql.DB, s models.SecureSettings) error { return saveSecureSettings(db, s) }

// DBPath sempre devolve nil. É uma sobra do contrato do Rust: o struct do
// /file-info tinha um campo DBPath e o Go manteve a função por compatibilidade,
// mas nada no código atual a chama nem lê o caminho do banco daqui.
func DBPath(db *sql.DB) *string { return nil }

// SaveRawSettings grava um JSON bruto em app_kv com a chave recebida, sem
// decodificar: é o caminho usado por POST /config/public e /config/secure,
// que repassam o corpo da requisição como RawMessage. Faz upsert e atualiza
// updated_at com o horário do SQLite.
func SaveRawSettings(db *sql.DB, key string, raw json.RawMessage) error {
	_, err := db.Exec(`INSERT INTO app_kv(key,value,updated_at) VALUES(?,?,strftime('%s','now')) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, key, string(raw))
	return err
}

// KV busca uma chave qualquer de app_kv (estado simples que não precisa de
// tabela própria, como o texto do Capturador de Links). Devolve (valor, true,
// nil) quando existe; ("", false, nil) quando a chave não existe (sql.ErrNoRows
// não é erro); e o erro do banco em qualquer outra falha.
func KV(db *sql.DB, key string) (string, bool, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM app_kv WHERE key=?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

// SetKV cria ou substitui o valor de uma chave em app_kv (upsert) e atualiza
// updated_at; é o par de escrita de KV.
func SetKV(db *sql.DB, key, value string) error {
	_, err := db.Exec(`INSERT INTO app_kv(key,value,updated_at) VALUES(?,?,strftime('%s','now')) ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`, key, value)
	return err
}
