package sites

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"gdownloader-go/internal/models"
)

// mediaExtensions são as extensões que contam como o arquivo principal do download: vídeo, ou
// áudio quando o formato escolhido é só de áudio.
var mediaExtensions = map[string]bool{
	"mp4": true, "mkv": true, "webm": true, "mov": true, "avi": true, "m4v": true,
	"m4a": true, "mp3": true, "opus": true, "ogg": true, "flac": true, "aac": true, "wav": true,
}

// isMediaFile diz se o nome do arquivo é de vídeo ou áudio.
func isMediaFile(name string) bool {
	return mediaExtensions[strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))]
}

// OutputSize é o tamanho do que o yt-dlp gravou. Arquivo: o tamanho dele. Pasta (Pack e
// capítulos): a soma dos arquivos dela. Se o caminho não existe (o yt-dlp escolheu outra
// extensão), vale o arquivo mais novo da mesma pasta com o mesmo começo de nome, gravado depois
// de `startedAt`.
func OutputSize(destPath string, startedAt time.Time) uint64 {
	info, err := os.Stat(destPath)
	if err != nil {
		return newestSibling(destPath, startedAt)
	}
	if !info.IsDir() {
		return uint64(info.Size())
	}
	entries, err := os.ReadDir(destPath)
	if err != nil {
		return 0
	}
	var total uint64
	for _, entry := range entries {
		if file, err := entry.Info(); err == nil && !entry.IsDir() {
			total += uint64(file.Size())
		}
	}
	return total
}

// newestSibling procura, ao lado do destino, o arquivo mais novo que começa com o nome dele (sem
// extensão) e foi gravado depois de `startedAt`.
func newestSibling(destPath string, startedAt time.Time) uint64 {
	stem := strings.TrimSuffix(filepath.Base(destPath), filepath.Ext(destPath))
	if stem == "" {
		return 0
	}
	entries, err := os.ReadDir(filepath.Dir(destPath))
	if err != nil {
		return 0
	}
	var size uint64
	newest := startedAt
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), stem) {
			continue
		}
		file, err := entry.Info()
		if err != nil || file.ModTime().Before(newest) {
			continue
		}
		newest = file.ModTime()
		size = uint64(file.Size())
	}
	return size
}

// HasMediaOutput diz se o destino tem o arquivo principal (vídeo ou áudio): o próprio arquivo, ou um dentro da pasta.
func HasMediaOutput(destPath string) bool {
	info, err := os.Stat(destPath)
	if err == nil && !info.IsDir() {
		return isMediaFile(destPath)
	}
	entries, err := os.ReadDir(destPath)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() && isMediaFile(entry.Name()) {
			return true
		}
	}
	return false
}

// strPtr devolve o ponteiro de um texto.
func strPtr(s string) *string { return &s }

// statusPtr devolve o ponteiro de um status de download.
func statusPtr(s models.DownloadStatus) *models.DownloadStatus { return &s }
