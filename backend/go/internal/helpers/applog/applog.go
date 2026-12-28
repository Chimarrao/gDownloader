// Package applog grava o log do backend em arquivo, um por dia (app.log.AAAA-MM-DD), na pasta
// logs ao lado do banco, e apaga os de mais de 14 dias. A tela de diagnóstico do app lê esses
// arquivos. O mesmo texto continua indo para a saída de erro, que o Electron também registra.
package applog

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// retention é por quanto tempo os arquivos de log ficam no disco.
const retention = 14 * 24 * time.Hour

// Setup liga o log em arquivo e devolve a função que fecha o arquivo atual. dbPath é o caminho do
// banco: os logs ficam em <pasta pai>/logs quando o banco está numa pasta "database", e em
// <pasta do banco>/logs nos outros casos. Se a pasta não puder ser criada, o log segue só na saída de
// erro (um log que não grava nunca derruba o backend).
func Setup(dbPath string) func() {
	dir := LogDir(dbPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Printf("log em arquivo indisponível (%v); seguindo só com a saída de erro", err)
		return func() {}
	}
	removeOld(dir, time.Now())
	writer := &dailyWriter{dir: dir, now: time.Now}
	log.SetOutput(io.MultiWriter(os.Stderr, writer))
	return writer.close
}

// LogDir diz onde ficam os logs de um banco.
func LogDir(dbPath string) string {
	dbDir := filepath.Dir(dbPath)
	if strings.EqualFold(filepath.Base(dbDir), "database") {
		return filepath.Join(filepath.Dir(dbDir), "logs")
	}
	return filepath.Join(dbDir, "logs")
}

// removeOld apaga os app.log.* mais antigos que a retenção.
func removeOld(dir string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), "app.log.") {
			continue
		}
		info, err := entry.Info()
		if err == nil && now.Sub(info.ModTime()) > retention {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
}

// dailyWriter escreve no arquivo do dia e troca de arquivo quando o dia muda. É chamado pelo pacote
// log de várias goroutines, por isso o mutex.
type dailyWriter struct {
	mu   sync.Mutex
	dir  string
	now  func() time.Time
	day  string
	file *os.File
}

// Write grava no arquivo do dia, abrindo o novo se a data mudou. Erros de gravação são ignorados de
// propósito: não há onde registrá-los sem entrar em laço.
func (w *dailyWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	day := w.now().Format("2006-01-02")
	if w.file == nil || day != w.day {
		if w.file != nil {
			_ = w.file.Close()
		}
		file, err := os.OpenFile(filepath.Join(w.dir, fmt.Sprintf("app.log.%s", day)), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			w.file = nil
			return len(data), nil
		}
		w.file, w.day = file, day
	}
	_, _ = w.file.Write(data)
	return len(data), nil
}

// close fecha o arquivo atual.
func (w *dailyWriter) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
}
