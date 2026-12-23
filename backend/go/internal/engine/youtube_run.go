package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"gdownloader-go/internal/providers/sites"
)

// transferYouTube baixa o item com o yt-dlp (a fila não abre conexão nenhuma: o yt-dlp baixa e
// mescla). Pausar ou cancelar encerra o yt-dlp; os arquivos parciais ficam e a retomada continua.
func (s *Service) transferYouTube(ctx context.Context, snapshot Item) (uint64, error) {
	settings := s.youtubeSettings()
	provider := sites.YouTubeProvider{}
	options := sites.YouTubeRunOptions{
		SpeedLimitBps: s.effectiveBytesPerSec(snapshot.ID),
		Playlist:      snapshot.IsFolder && provider.IsCollection(snapshot.URL),
		TempDir:       youtubeTempDir(snapshot),
	}
	selected := snapshot.SelectedChildren
	if options.Playlist && len(selected) == 0 {
		selected = childLinks(snapshot.Children)
	}
	size, err := provider.Run(ctx, snapshot.URL, snapshot.DestPath, selected, settings, options, func(update sites.YouTubeProgressUpdate) {
		s.reportYouTube(snapshot.ID, update)
	})
	if err != nil {
		// Os bytes do yt-dlp são sintéticos: o item guarda o que o progresso já mostrou.
		return s.itemBytes(snapshot.ID), err
	}
	if options.TempDir != "" {
		_ = os.RemoveAll(options.TempDir)
	}
	s.settleYouTubeSize(snapshot.ID, size)
	return size, nil
}

// itemBytes são os bytes que o item mostra agora.
func (s *Service) itemBytes(id string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.items[id]; current != nil {
		return current.BytesDownloaded
	}
	return 0
}

// childLinks são os links dos filhos (os vídeos de uma playlist).
func childLinks(children []FileChild) []string {
	var links []string
	for _, child := range children {
		if child.SourceURL != nil {
			links = append(links, *child.SourceURL)
		}
	}
	return links
}

// youtubeTempDir é a pasta dos arquivos intermediários quando o destino é um disco externo (o
// yt-dlp baixa vídeo e áudio juntos e o ffmpeg lê os dois enquanto grava a mescla: demais para um
// HD USB). Vazio quando o destino é o disco interno. A pasta é por download, para a retomada
// achar as partes.
func youtubeTempDir(item Item) string {
	if !volumeFor(item.DestPath).external {
		return ""
	}
	return youtubeTempPath(item.ID)
}

// youtubeTempPath é a pasta de intermediários de um download (existe só se o destino é externo).
func youtubeTempPath(id string) string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "gDownloader", "yt-dlp", id)
}

// removeYouTubeLeftovers apaga o que um download do YouTube deixa para trás ao sair da lista: a
// pasta de intermediários do disco interno e os parciais do yt-dlp (.part e .ytdl) ao lado do
// destino. O arquivo final não é tocado.
func removeYouTubeLeftovers(item Item) {
	if item.Provider != "YouTube" {
		return
	}
	_ = os.RemoveAll(youtubeTempPath(item.ID))
	var patterns []string
	if item.IsFolder {
		patterns = []string{filepath.Join(item.DestPath, "*.part"), filepath.Join(item.DestPath, "*.ytdl")}
	} else {
		stem := strings.TrimSuffix(item.DestPath, filepath.Ext(item.DestPath))
		patterns = []string{stem + ".f*.part", stem + ".f*.ytdl", stem + ".part", stem + ".ytdl"}
	}
	for _, pattern := range patterns {
		matches, _ := filepath.Glob(pattern)
		for _, match := range matches {
			_ = os.Remove(match)
		}
	}
}

// reportYouTube aplica um aviso do yt-dlp ao item. A barra geral usa a escala sintética do
// YouTube (a interface a reconhece); o item guarda os bytes proporcionais ao tamanho estimado.
func (s *Service) reportYouTube(id string, update sites.YouTubeProgressUpdate) {
	s.mu.Lock()
	current := s.items[id]
	if current == nil {
		s.mu.Unlock()
		return
	}
	if update.TotalBytes > 0 && current.Size > 0 {
		current.BytesDownloaded = max(current.BytesDownloaded, update.BytesDownloaded*current.Size/update.TotalBytes)
	}
	stamp := nowUnix()
	current.LastProgressAt = &stamp
	speed, eta := ptrOr(update.ChildSpeedBps), ptrOr(update.ChildEtaSecs)
	current.SpeedBps, current.EtaSecs = speed, eta
	applyYouTubeChild(current, update)
	packageID := current.PackageID
	s.mu.Unlock()
	s.publish(newFolderProgress(id, update.BytesDownloaded, update.TotalBytes, speed, eta, "downloading", packageID,
		ptrOrText(update.ChildFilename), update.ChildPath, ptrOr(update.ChildBytesDownloaded), ptrOr(update.ChildTotalBytes), speed, eta))
}

// applyYouTubeChild atualiza o filho do item que o aviso cita (o formato escolhido, ou o vídeo da
// playlist) com o avanço dele.
func applyYouTubeChild(item *Item, update sites.YouTubeProgressUpdate) {
	if update.ChildPath == nil {
		return
	}
	for i := range item.Children {
		child := &item.Children[i]
		if child.SourceURL == nil || !youtubeSameChild(*child.SourceURL, *update.ChildPath) {
			continue
		}
		got, total := ptrOr(update.ChildBytesDownloaded), ptrOr(update.ChildTotalBytes)
		status := "downloading"
		if total > 0 && got >= total {
			status = "complete"
		}
		child.BytesDownloaded = &got
		speed, eta := ptrOr(update.ChildSpeedBps), ptrOr(update.ChildEtaSecs)
		child.SpeedBps, child.EtaSecs, child.Status = &speed, &eta, &status
		return
	}
}

// youtubeSameChild diz se o link do filho é o do aviso: o mesmo link, ou o mesmo formato.
func youtubeSameChild(childURL, key string) bool {
	if childURL == key {
		return true
	}
	format := sites.YouTubeFragment(key, "ytdlp_format")
	return format != "" && format == sites.YouTubeFragment(childURL, "ytdlp_format")
}

// settleYouTubeSize grava o tamanho real do que foi baixado (o tamanho do item era uma estimativa
// pelo formato) e põe a barra em 100%.
func (s *Service) settleYouTubeSize(id string, size uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.items[id]
	if current == nil || size == 0 {
		return
	}
	current.Size = size
	current.BytesDownloaded = size
}

// ptrOr devolve o valor apontado ou zero.
func ptrOr(value *uint64) uint64 {
	if value == nil {
		return 0
	}
	return *value
}

// ptrOrText devolve o texto apontado ou vazio.
func ptrOrText(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
