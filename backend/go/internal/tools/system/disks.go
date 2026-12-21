package system

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// DiskEntry é um volume na resposta de GET /system/disks: nome visível, ponto
// de montagem, bytes total/disponível/usado, se é removível, o tipo (Kind,
// ex.: "SSD" ou "Desconhecido") e as taxas de leitura/escrita (hoje zeradas,
// mantidas para o contrato do JSON). Os nomes seguem camelCase da interface.
type DiskEntry struct {
	Name      string `json:"name"`
	Mount     string `json:"mount"`
	Total     uint64 `json:"total"`
	Available uint64 `json:"available"`
	Used      uint64 `json:"used"`
	Removable bool   `json:"removable"`
	Kind      string `json:"kind"`
	ReadBps   uint64 `json:"readBps"`
	WriteBps  uint64 `json:"writeBps"`
}

// ListDisksHandler atende GET /system/disks e devolve a lista de volumes em
// JSON ordenada pelo total decrescente. Monta o volume raiz, adiciona os
// volumes de /Volumes no macOS e os de /proc/mounts no Linux (quando só há o
// raiz), remove duplicados e ordena. Quem chama nunca recebe erro HTTP: uma
// máquina sem disco legível recebe lista vazia.
func ListDisksHandler(w http.ResponseWriter, r *http.Request) {
	entries := []DiskEntry{}
	if root, ok := rootDiskEntry(); ok {
		entries = append(entries, root)
	}
	if runtime.GOOS == "darwin" {
		entries = append(entries, macVolumeEntries(entries)...)
	}
	if runtime.GOOS == "linux" && len(entries) == 1 {
		entries = append(entries, linuxMountEntries()...)
	}
	sortDisksByTotal(entries)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(entries)
}

// rootDiskEntry monta o DiskEntry do volume raiz "/" com Kind "SSD" e
// Removable false (ReadBps/WriteBps ficam zero). Devolve false quando
// statvfsUsage("/") falha, para o volume raiz não entrar com zeros.
func rootDiskEntry() (DiskEntry, bool) {
	total, avail, ok := statvfsUsage("/")
	if !ok {
		return DiskEntry{}, false
	}
	return DiskEntry{
		Name:      "/",
		Mount:     "/",
		Total:     total,
		Available: avail,
		Used:      total - min(total, avail),
		Removable: false,
		Kind:      "SSD",
	}, true
}

// macVolumeEntries lê /Volumes no macOS e devolve um DiskEntry removível para
// cada volume legível com total > 0. Pula volumes que repetem o mesmo total e
// disponível de um já listado (o mesmo dispositivo pode aparecer em dois
// pontos) ou o mesmo ponto de montagem. Erro ao ler /Volumes vira lista vazia.
func macVolumeEntries(entries []DiskEntry) []DiskEntry {
	var added []DiskEntry
	infos, err := os.ReadDir("/Volumes")
	if err != nil {
		return nil
	}
	for _, info := range infos {
		mount := filepath.Join("/Volumes", info.Name())
		// "/Volumes/Macintosh HD" é só um atalho para o disco do sistema (a raiz): não é outro volume.
		if resolved, err := filepath.EvalSymlinks(mount); err == nil && resolved == "/" {
			continue
		}
		total, avail, ok := statvfsUsage(mount)
		if !ok || total == 0 {
			continue
		}
		if hasDuplicateDisk(entries, added, mount, total, avail) {
			continue
		}
		added = append(added, DiskEntry{
			Name:      info.Name(),
			Mount:     mount,
			Total:     total,
			Available: avail,
			Used:      total - min(total, avail),
			// Só é removível se NÃO estiver no mesmo dispositivo do disco do sistema/da pasta do usuário
			// (antes todo volume de /Volumes era marcado como removível).
			Removable: !isInternalDevice(mount),
			Kind:      "Desconhecido",
		})
	}
	return added
}

// isInternalDevice diz se o caminho está no mesmo dispositivo da raiz ou da pasta do usuário.
func isInternalDevice(path string) bool {
	device := func(p string) (uint64, bool) {
		info, err := os.Stat(p)
		if err != nil {
			return 0, false
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return 0, false
		}
		return uint64(stat.Dev), true
	}
	target, ok := device(path)
	if !ok {
		return false
	}
	references := []string{"/"}
	if home, err := os.UserHomeDir(); err == nil {
		references = append(references, home)
	}
	for _, reference := range references {
		if dev, ok := device(reference); ok && dev == target {
			return true
		}
	}
	return false
}

// hasDuplicateDisk diz se já existe volume listado com o mesmo ponto de
// montagem ou com o mesmo par total/disponível (mesmo dispositivo montado
// duas vezes). Olha tanto a lista que veio de fora quanto os já adicionados
// nesta rodada.
func hasDuplicateDisk(entries, added []DiskEntry, mount string, total, avail uint64) bool {
	for _, e := range append(append([]DiskEntry{}, entries...), added...) {
		if e.Total == total && e.Available == avail {
			return true
		}
		if e.Mount == mount {
			return true
		}
	}
	return false
}

// linuxMountEntries lê /proc/mounts no Linux e devolve um DiskEntry não
// removível para cada ponto de montagem legível ainda não visto, ignorando
// /proc, /sys, /dev, /run (sistemas de arquivos virtuais) e o raiz "/" (que já
// está na lista). Name é o último segmento do caminho; erro de leitura vira
// lista vazia.
func linuxMountEntries() []DiskEntry {
	data, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return nil
	}
	var added []DiskEntry
	seen := map[string]bool{"/": true}
	for _, line := range splitLines(string(data)) {
		fields := splitFields(line)
		if len(fields) < 2 {
			continue
		}
		mount := fields[1]
		if seen[mount] {
			continue
		}
		if mount == "/proc" || mount == "/sys" || mount == "/dev" || mount == "/run" {
			continue
		}
		total, avail, ok := statvfsUsage(mount)
		if !ok || total == 0 {
			continue
		}
		seen[mount] = true
		added = append(added, DiskEntry{
			Name:      filepath.Base(mount),
			Mount:     mount,
			Total:     total,
			Available: avail,
			Used:      total - min(total, avail),
			Removable: false,
			Kind:      "Desconhecido",
		})
	}
	return added
}

// sortDisksByTotal ordena a fatia no lugar pelo Total decrescente (o maior
// volume primeiro), com a mesma ordenação simples do Rust. Lista curta, então
// a troca direta basta.
func sortDisksByTotal(entries []DiskEntry) {
	for i := 0; i < len(entries); i++ {
		for j := i + 1; j < len(entries); j++ {
			if entries[j].Total > entries[i].Total {
				entries[i], entries[j] = entries[j], entries[i]
			}
		}
	}
}

// splitLines quebra o texto nas quebras de linha \n, sem usar regex e sem
// criar uma linha vazia no fim quando o texto termina com \n (comportamento
// do port original, desenhado para ler /proc/mounts).
func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// splitFields separa uma linha em campos por espaço ou tab, ignorando
// separadores repetidos e no começo/fim. É usado para pegar as colunas de
// /proc/mounts (o ponto de montagem é o segundo campo).
func splitFields(s string) []string {
	var fields []string
	start := -1
	for i, c := range s {
		if c == ' ' || c == '\t' {
			if start != -1 {
				fields = append(fields, s[start:i])
				start = -1
			}
		} else if start == -1 {
			start = i
		}
	}
	if start != -1 {
		fields = append(fields, s[start:])
	}
	return fields
}
