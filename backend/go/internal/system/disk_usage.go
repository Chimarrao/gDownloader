package system

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// DiskUsage é a resposta de GET /system/disk: espaço total, disponível e
// usado (em bytes), mais o ponto de montagem onde o caminho está. Os nomes
// dos campos JSON são os que a interface lê.
type DiskUsage struct {
	Total     uint64 `json:"total"`
	Available uint64 `json:"available"`
	Used      uint64 `json:"used"`
	Mount     string `json:"mount"`
}

// statvfsUsage consulta o espaço do sistema de arquivos que contém path com
// syscall.Statfs e devolve (total, disponível, ok), tudo em bytes. O
// disponível usa Bavail (o que um usuário comum pode gravar), não Bfree. Se o
// tamanho de bloco vier zero (não deveria), assume 4096; erro na chamada
// devolve ok = false para quem chama tentar o volume raiz.
func statvfsUsage(path string) (uint64, uint64, bool) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, 0, false
	}
	var blockSize uint64 = uint64(stat.Bsize)
	if blockSize == 0 {
		blockSize = 4096
	}
	total := uint64(stat.Blocks) * blockSize
	available := uint64(stat.Bavail) * blockSize
	return total, available, true
}

// mountPointFor devolve o ponto de montagem que deve aparecer junto com o uso
// de um caminho. No macOS, se o caminho estiver sob /Volumes/<nome>, devolve
// "/Volumes/<nome>" (o primeiro segmento depois de /Volumes/); em qualquer
// outro caso (inclusive Linux) devolve "/", porque o pacote não tenta
// descobrir o ponto exato comparando números de dispositivo.
func mountPointFor(path string) string {
	if path == "" {
		return "/"
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "/"
	}
	if runtime.GOOS == "darwin" && len(abs) > 9 && abs[:9] == "/Volumes/" {
		sep := len("/Volumes/")
		rest := abs[sep:]
		if idx := indexByte(rest, '/'); idx >= 0 {
			return abs[:sep+idx]
		}
		return abs
	}
	return "/"
}

// indexByte devolve a posição da primeira ocorrência do byte c em s, ou -1
// se não houver. É um strings.IndexByte escrito à mão, mantido do port.
func indexByte(s string, c byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			return i
		}
	}
	return -1
}

// DiskUsageHandler atende GET /system/disk. Usa o caminho da query ?path=
// (sem path tenta HOME e depois "/"), lê o espaço com statvfsUsage e monta o
// DiskUsage com usado = total - min(total, disponível). Se a leitura falhar,
// tenta o volume raiz "/" e responde mesmo assim (sem erro HTTP), como o Rust.
func DiskUsageHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	target := q.Get("path")
	if target == "" {
		if home := os.Getenv("HOME"); home != "" {
			target = home
		} else {
			target = "/"
		}
	}
	total, available, ok := statvfsUsage(target)
	var mount string
	var used uint64
	if ok {
		mount = mountPointFor(target)
		used = total - min(total, available)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(DiskUsage{
			Total:     total,
			Available: available,
			Used:      used,
			Mount:     mount,
		})
		return
	}
	// Fallback: try "/"
	total, available, _ = statvfsUsage("/")
	mount = "/"
	used = total - min(total, available)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(DiskUsage{
		Total:     total,
		Available: available,
		Used:      used,
		Mount:     mount,
	})
}

// min devolve o menor dos dois números (uint64); serve para não deixar o
// "usado" ficar negativo quando o disponível vem maior que o total.
func min(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}
