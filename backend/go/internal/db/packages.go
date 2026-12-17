package db

import (
	"database/sql"
	"strings"

	"gdownloader-go/internal/models"
)

// ListPackages devolve todos os pacotes (grupos) ordenados por prioridade
// decrescente e depois pela data de criação (mais novo primeiro). As colunas
// comment e dest_dir_override viram ponteiro só quando não são NULL. Se a
// tabela packages ainda não existir (banco antigo), devolve lista vazia sem
// erro; o resultado nunca é nil, para serializar como [] e não null no JSON.
func ListPackages(db *sql.DB) ([]models.Package, error) {
	rows, err := db.Query(`SELECT id, name, color, comment, dest_dir_override, priority, created_at FROM packages ORDER BY priority DESC, created_at DESC`)
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return []models.Package{}, nil
		}
		return nil, err
	}
	defer rows.Close()
	var out []models.Package
	for rows.Next() {
		var p models.Package
		var comment sql.NullString
		var dest sql.NullString
		var created int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Color, &comment, &dest, &p.Priority, &created); err != nil {
			return nil, err
		}
		if comment.Valid {
			p.Comment = &comment.String
		}
		if dest.Valid {
			p.DestDirOverride = &dest.String
		}
		p.CreatedAt = uint64(created)
		out = append(out, p)
	}
	if out == nil {
		out = []models.Package{}
	}
	return out, nil
}

// InsertPackage insere um pacote novo na tabela packages. Ponteiros nil em
// Comment e DestDirOverride viram NULL; CreatedAt (uint64 no modelo) é
// convertido para int64 porque o SQLite guarda inteiro com sinal. O ID é
// fornecido por quem chama, e um ID repetido devolve erro de restrição.
func InsertPackage(db *sql.DB, p models.Package) error {
	_, err := db.Exec(`INSERT INTO packages (id, name, color, comment, dest_dir_override, priority, created_at) VALUES (?,?,?,?,?,?,?)`, p.ID, p.Name, p.Color, p.Comment, p.DestDirOverride, p.Priority, int64(p.CreatedAt))
	return err
}

// DeletePackage remove um pacote SEM apagar os downloads dele: primeiro solta
// cada download (package_id vira NULL) e só depois apaga a linha do pacote.
// Os downloads continuam na fila, apenas sem grupo. Se o UPDATE falhar, o
// pacote não é apagado e o erro é devolvido.
func DeletePackage(db *sql.DB, id string) error {
	if _, err := db.Exec(`UPDATE downloads SET package_id = NULL WHERE package_id = ?`, id); err != nil {
		return err
	}
	_, err := db.Exec(`DELETE FROM packages WHERE id = ?`, id)
	return err
}

// AssignDownloadToPackage coloca o download no pacote indicado gravando o
// package_id na linha de downloads. Não verifica se o download ou o pacote
// existem: um UPDATE que não casa com nenhuma linha não devolve erro.
func AssignDownloadToPackage(db *sql.DB, packageID, downloadID string) error {
	_, err := db.Exec(`UPDATE downloads SET package_id = ? WHERE id = ?`, packageID, downloadID)
	return err
}

// UnassignDownloadFromPackage tira o download do pacote atual colocando
// package_id = NULL; o download permanece na fila sem grupo.
func UnassignDownloadFromPackage(db *sql.DB, downloadID string) error {
	_, err := db.Exec(`UPDATE downloads SET package_id = NULL WHERE id = ?`, downloadID)
	return err
}
