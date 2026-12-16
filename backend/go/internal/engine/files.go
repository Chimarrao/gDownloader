package engine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Move leva o arquivo (e as partes .part) para outra pasta e atualiza o caminho.
// Pasta inteira fica de fora, como no Rust. Não mexe em .merging: o Rust também não move.
func (s *Service) Move(id, destDir string) error {
	destDir = strings.TrimSpace(destDir)
	if destDir == "" {
		return fail(400, "Pasta de destino inválida")
	}
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fail(404, "Download não encontrado")
	}
	if item.IsFolder {
		s.mu.Unlock()
		return fail(400, "Mover downloads de pasta ainda não é suportado")
	}
	oldPath := item.DestPath
	name := filepath.Base(oldPath)
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = item.Filename
	}
	newPath := filepath.Join(destDir, name)
	active := item.Status == "downloading" || item.Status == "verifying"
	s.mu.Unlock()
	if newPath == oldPath {
		return nil
	}
	if active {
		if err := s.Pause(id); err != nil {
			return err
		}
		s.waitIdle(id)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return fail(500, "Falha ao criar a pasta de destino: "+err.Error())
	}
	if err := moveDownloadFiles(oldPath, newPath); err != nil {
		return fail(500, "Falha ao mover o arquivo: "+err.Error())
	}
	s.mu.Lock()
	current := s.items[id]
	if current == nil {
		s.mu.Unlock()
		return fail(404, "Download não encontrado")
	}
	current.DestPath = newPath
	if active {
		current.Status = "pending"
		current.SpeedBps = 0
		current.EtaSecs = 0
	}
	snapshot := *current
	s.mu.Unlock()
	if err := Save(context.Background(), s.db, snapshot); err != nil {
		return err
	}
	s.record(id, "moved", "Arquivo movido para "+destDir)
	if active {
		s.schedule()
	}
	return nil
}

// cleanupTempArtifacts (19 linhas) implementa cleanupTempArtifacts (19 linhas) no pacote engine, conforme o contrato de files.go.
func cleanupTempArtifacts(dest string) {
	_ = os.Remove(dest + ".merging")
	_ = os.RemoveAll(dest + ".parts")
	base := filepath.Base(dest)
	parent := filepath.Dir(dest)
	entries, err := os.ReadDir(parent)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if len(name) > len(base) && strings.HasPrefix(name, base) && strings.HasPrefix(name[len(base):], ".part") {
			_ = os.Remove(filepath.Join(parent, name))
		}
	}
}

// removeFinalFile (11 linhas) implementa removeFinalFile (11 linhas) no pacote engine, conforme o contrato de files.go.
func removeFinalFile(dest string) {
	info, err := os.Stat(dest)
	if err != nil {
		return
	}
	if info.IsDir() {
		_ = os.RemoveAll(dest)
		return
	}
	_ = os.Remove(dest)
}

// deleteArtifacts (16 linhas) implementa deleteArtifacts (16 linhas) no pacote engine, conforme o contrato de files.go.
func deleteArtifacts(dest string, _ bool, preserve bool) error {
	if preserve {
		return nil
	}
	info, err := os.Stat(dest)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.IsDir() {
		return os.RemoveAll(dest)
	}
	return os.Remove(dest)
}

// moveDownloadFiles (26 linhas) implementa moveDownloadFiles (26 linhas) no pacote engine, conforme o contrato de files.go.
func moveDownloadFiles(oldPath, newPath string) error {
	base := filepath.Base(oldPath)
	parent := filepath.Dir(oldPath)
	newBase := filepath.Base(newPath)
	newParent := filepath.Dir(newPath)
	entries, err := os.ReadDir(parent)
	if err != nil {
		return nil
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		main := name == base
		part := len(name) > len(base) && strings.HasPrefix(name, base) && strings.HasPrefix(name[len(base):], ".part")
		if !main && !part {
			continue
		}
		suffix := name[len(base):]
		if err := moveOneFile(filepath.Join(parent, name), filepath.Join(newParent, newBase+suffix)); err != nil {
			return err
		}
	}
	return nil
}

// moveOneFile (22 linhas) implementa moveOneFile (22 linhas) no pacote engine, conforme o contrato de files.go.
func moveOneFile(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	input, err := os.Open(from)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	return os.Remove(from)
}
