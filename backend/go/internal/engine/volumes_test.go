package engine

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useExternalUnder faz TODO caminho que contém `marker` contar como volume externo `key`.
func useExternalUnder(t *testing.T, marker, key string) {
	t.Helper()
	restore := setVolumeLocator(func(path string) volume {
		if strings.Contains(path, marker) {
			return volume{key: key, external: true}
		}
		return volume{key: "interno"}
	})
	t.Cleanup(restore)
}

func TestVolumeExternoUsaUmaConexaoSoSemPartesAntigas(t *testing.T) {
	useExternalUnder(t, "externo", "usb")
	dir := t.TempDir()
	ext := filepath.Join(dir, "externo")
	if err := os.MkdirAll(ext, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := effectiveParts(filepath.Join(ext, "a.mkv"), 4); got != 1 {
		t.Fatalf("externo: %d conexões, esperado 1", got)
	}
	if got := effectiveParts(filepath.Join(dir, "b.mkv"), 4); got != 4 {
		t.Fatalf("interno: %d conexões, esperado 4", got)
	}
	// parte de uma tentativa anterior: termina do jeito que começou (com as partes)
	dest := filepath.Join(ext, "c.mkv")
	if err := os.WriteFile(partFile(dest, 0), []byte("dados"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := effectiveParts(dest, 4); got != 4 {
		t.Fatalf("com partes antigas: %d, esperado 4", got)
	}
}

func TestAgendadorLimitaGravacoesPorVolumeExterno(t *testing.T) {
	useExternalUnder(t, "externo", "usb")
	service := New(openEngineDB(t), 10)
	service.PauseAll()
	service.mu.Lock()
	for i, name := range []string{"externo/a", "externo/b", "externo/c", "externo/d", "interno/e", "interno/f"} {
		id := string(rune('a' + i))
		service.items[id] = &Item{ID: id, Status: "pending", Provider: "Direct HTTP", DestPath: "/dest/" + name + ".mkv", CreatedAt: uint64(i)}
	}
	chosen := service.selectPendingLocked()
	service.mu.Unlock()

	external, internal := 0, 0
	for _, id := range chosen {
		if id <= "d" {
			external++
		} else {
			internal++
		}
	}
	if external != externalMaxWriters || internal != 2 {
		t.Fatalf("escolhidos %v: %d externos (máx %d) e %d internos (esperado 2)", chosen, external, externalMaxWriters, internal)
	}
}

type failingReader struct {
	data []byte
	sent bool
}

func (r *failingReader) Read(p []byte) (int, error) {
	if r.sent {
		return 0, errors.New("conexão caiu")
	}
	r.sent = true
	return copy(p, r.data), nil
}

// A gravação em buffer não pode perder bytes quando a conexão cai: eles vão ao disco antes de voltar
// o erro, e a retomada continua do tamanho real do arquivo.
func TestCopyFetchBodyDescarregaOBufferNoErro(t *testing.T) {
	path := filepath.Join(t.TempDir(), "arquivo.bin")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	payload := make([]byte, 100_000)
	done, copyErr := copyFetchBody(file, &failingReader{data: payload}, path, 0, 0, nil, nil)
	if copyErr == nil {
		t.Fatal("deveria devolver o erro de leitura")
	}
	info, _ := os.Stat(path)
	if done != uint64(len(payload)) || info.Size() != int64(len(payload)) {
		t.Fatalf("contou %d e gravou %d, esperado %d nos dois", done, info.Size(), len(payload))
	}
}

// Sem esperar o fim do download, os bytes recebidos chegam ao disco em até flushInterval: se o
// processo for morto, só ~1 s se perde.
func TestBufferedFileDescarregaPorTempo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.bin")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	buffered := newBufferedFile(file)
	buffered.last = buffered.last.Add(-2 * flushInterval) // finge que já faz tempo desde a última descarga
	if _, err := buffered.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Size() != 3 {
		t.Fatalf("o buffer deveria ter sido descarregado por tempo; arquivo com %d bytes", info.Size())
	}
}
