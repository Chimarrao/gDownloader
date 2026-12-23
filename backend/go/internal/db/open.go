package db

import (
	"database/sql"
	"time"

	_ "modernc.org/sqlite"
)

// Open abre o SQLite em modo WAL, igual ao Rust (rusqlite bundled), para que
// Rust e Go possam usar o mesmo arquivo ao mesmo tempo. Os PRAGMAs vão no DSN
// (_pragma=...), que o driver aplica a CADA conexão do pool: o PRAGMA rodado
// por db.Exec vale só para uma conexão, e as outras ficavam sem espera por
// banco ocupado e davam "database is locked" na hora (duas gravações juntas).
// Os PRAGMAs repetidos depois cobrem o que é do arquivo (WAL, checkpoint); um
// que falhe é ignorado de propósito, para não impedir a abertura. Faz um Ping para devolver o erro já na conexão, e não só no
// primeiro SELECT. Quem chama deve fechar o *sql.DB no fim do processo.
func Open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)")
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, err
	}
	// Garante WAL mesmo se o driver ignorar o parâmetro de DSN (igual ao Rust)
	for _, pragma := range []string{
		`PRAGMA journal_mode=WAL;`,
		`PRAGMA foreign_keys=ON;`,
		`PRAGMA wal_autocheckpoint=1000;`,
		`PRAGMA journal_size_limit=67108864;`,
		`PRAGMA busy_timeout=5000;`,
	} {
		if _, err := db.Exec(pragma); err != nil {
			// não fatal — continua
			_ = err
		}
	}
	return db, nil
}

// CheckpointWAL força o SQLite a copiar o conteúdo do arquivo -wal de volta
// para o banco principal e a truncar o WAL (PRAGMA wal_checkpoint(TRUNCATE)).
// O main.go chama isto de tempos em tempos para o -wal não crescer sem
// limite; qualquer erro é ignorado porque a operação é só uma limpeza.
func CheckpointWAL(db *sql.DB) {
	_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
}

// nowSecs devolve o horário atual em segundos Unix, o formato usado nas
// colunas de data do banco (que são INTEGER, não texto).
func nowSecs() int64 {
	return time.Now().Unix()
}

// boolToInt converte bool em 0/1 porque o SQLite não tem tipo booleano; as
// colunas como is_folder guardam inteiro.
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
