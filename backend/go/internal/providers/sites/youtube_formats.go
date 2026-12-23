package sites

import (
	"fmt"
	"sort"
	"strings"

	"gdownloader-go/internal/models"
)

// codecKind diz se o formato tem vídeo e/ou áudio (o yt-dlp escreve "none" quando falta).
func codecKind(f YtdlpFormat) (hasVideo, hasAudio bool) {
	hasVideo = f.VCodec != nil && *f.VCodec != "none"
	hasAudio = f.ACodec != nil && *f.ACodec != "none"
	return hasVideo, hasAudio
}

// formatLabel é o texto de um formato na lista: "1080p · 30fps · mp4 · video · #137".
func formatLabel(f YtdlpFormat) string {
	id := "best"
	if f.FormatID != nil && *f.FormatID != "" {
		id = *f.FormatID
	}
	ext, note := "", ""
	if f.Ext != nil {
		ext = *f.Ext
	}
	if f.FormatNote != nil {
		note = *f.FormatNote
	}
	hasVideo, hasAudio := codecKind(f)
	codec := "media"
	switch {
	case hasVideo && hasAudio:
		codec = "video+audio"
	case hasVideo:
		codec = "video"
	case hasAudio:
		codec = "audio"
	}
	parts := []string{shortResolution(f), fpsLabel(f, ""), ext, codec, note, "#" + id}
	var kept []string
	for _, part := range parts {
		if strings.TrimSpace(part) != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " · ")
}

// shortResolution é a resolução curta ("720p"); formato só de áudio vira "Audio".
func shortResolution(f YtdlpFormat) string {
	if f.Resolution != nil && *f.Resolution != "" && *f.Resolution != "audio only" {
		return *f.Resolution
	}
	if f.Height != nil {
		return fmt.Sprintf("%dp", *f.Height)
	}
	return "Audio"
}

// fpsLabel é "30fps" (com o prefixo dado), ou vazio abaixo de 1 quadro por segundo.
func fpsLabel(f YtdlpFormat, prefix string) string {
	if f.FPS == nil || *f.FPS < 1.0 {
		return ""
	}
	return fmt.Sprintf("%s%dfps", prefix, uint64(*f.FPS+0.5))
}

// resolutionLabel é a resolução do rótulo "Melhor qualidade": "1920x1080 30fps".
func resolutionLabel(f YtdlpFormat) string {
	base := shortResolution(f)
	if f.Width != nil && f.Height != nil && *f.Width > 0 && *f.Height > 0 {
		base = fmt.Sprintf("%dx%d", *f.Width, *f.Height)
	}
	return base + fpsLabel(f, " ")
}

// formatSize é o tamanho do formato: o exato, o aproximado ou o calculado pela taxa de bits e
// pela duração. Zero quando nada permite estimar.
func formatSize(f YtdlpFormat, durationSecs uint64) uint64 {
	if f.Filesize != nil {
		return *f.Filesize
	}
	if f.FilesizeApprox != nil {
		return *f.FilesizeApprox
	}
	if f.TBR == nil || durationSecs == 0 {
		return 0
	}
	// tbr vem em kbit/s: bytes = tbr * 1000 / 8 * segundos
	bytes := *f.TBR * 1000.0 / 8.0 * float64(durationSecs)
	if bytes < 0 {
		return 0
	}
	return uint64(bytes + 0.5)
}

// floatOr devolve o valor apontado ou zero.
func floatOr(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

// heightOr devolve a altura do formato ou zero.
func heightOr(f YtdlpFormat) uint64 {
	if f.Height == nil {
		return 0
	}
	return *f.Height
}

// bestAudioFormat escolhe o melhor formato só de áudio: maior taxa de bits e, no empate, o maior.
func bestAudioFormat(formats []YtdlpFormat, durationSecs uint64) *YtdlpFormat {
	var best *YtdlpFormat
	for i := range formats {
		f := &formats[i]
		if hasVideo, hasAudio := codecKind(*f); hasVideo || !hasAudio {
			continue
		}
		if best == nil {
			best = f
			continue
		}
		if left, right := floatOr(f.TBR), floatOr(best.TBR); left != right {
			if left > right {
				best = f
			}
			continue
		}
		if formatSize(*f, durationSecs) > formatSize(*best, durationSecs) {
			best = f
		}
	}
	return best
}

// bestVideoFormat escolhe o melhor formato com vídeo: maior altura, depois mais quadros por
// segundo, depois o maior.
func bestVideoFormat(formats []YtdlpFormat, durationSecs uint64) *YtdlpFormat {
	var best *YtdlpFormat
	for i := range formats {
		f := &formats[i]
		if hasVideo, _ := codecKind(*f); !hasVideo {
			continue
		}
		if best == nil {
			best = f
			continue
		}
		if left, right := heightOr(*f), heightOr(*best); left != right {
			if left > right {
				best = f
			}
			continue
		}
		if left, right := floatOr(f.FPS), floatOr(best.FPS); left != right {
			if left > right {
				best = f
			}
			continue
		}
		if formatSize(*f, durationSecs) > formatSize(*best, durationSecs) {
			best = f
		}
	}
	return best
}

// formatChild monta uma linha da lista de formatos. O link da linha leva o formato escolhido no
// fragmento: é com ele que a interface marca o formato e o motor sabe o que baixar.
func formatChild(name string, size uint64, mime, id, clean, selector, ext string) models.FileChildInfo {
	link := clean + "#ytdlp_format=" + encodeFragment(selector)
	if ext != "" && !strings.Contains(selector, "+") {
		// Formato que não passa por mescla: o arquivo sai no contêiner do próprio formato (um .webm
		// de áudio gravado como .mp4 seria apontado como corrompido).
		link += "&ytdlp_ext=" + encodeFragment(ext)
	}
	return models.FileChildInfo{
		Filename:        name,
		Size:            size,
		MimeType:        strPtr(mime),
		Path:            strPtr(id),
		SourceURL:       strPtr(link),
		BytesDownloaded: u64Ptr(0),
		SpeedBps:        u64Ptr(0),
		EtaSecs:         u64Ptr(0),
		Status:          statusPtr(models.StatusPending),
	}
}

// buildFormatChildren monta a lista de formatos do vídeo: primeiro "Melhor qualidade" (melhor
// vídeo + melhor áudio) e depois até 80 formatos, do mais alto para o mais baixo.
func buildFormatChildren(rawURL string, formats []YtdlpFormat, durationSecs uint64) []models.FileChildInfo {
	clean := cleanURL(rawURL)
	bestVideo := bestVideoFormat(formats, durationSecs)
	bestAudio := bestAudioFormat(formats, durationSecs)
	bestResolution := "Melhor disponivel"
	var bestSize uint64
	if bestVideo != nil {
		bestResolution = resolutionLabel(*bestVideo)
		bestSize += formatSize(*bestVideo, durationSecs)
	}
	if bestAudio != nil {
		bestSize += formatSize(*bestAudio, durationSecs)
	}
	children := []models.FileChildInfo{
		formatChild("Melhor qualidade - "+bestResolution, bestSize, "video/*", "bestvideo+bestaudio", clean, "bestvideo+bestaudio/best", ""),
	}
	for _, f := range usableFormats(formats, durationSecs) {
		id := "best"
		if f.FormatID != nil && *f.FormatID != "" {
			id = *f.FormatID
		}
		hasVideo, hasAudio := codecKind(f)
		selector, mime := id, "video/*"
		if hasVideo && !hasAudio {
			selector = id + "+bestaudio/best"
		}
		if hasAudio && !hasVideo {
			mime = "audio/*"
		}
		ext := ""
		if f.Ext != nil {
			ext = *f.Ext
		}
		children = append(children, formatChild(formatLabel(f), formatSize(f, durationSecs), mime, id, clean, selector, ext))
	}
	return children
}

// usableFormats filtra os formatos que têm id e alguma mídia, ordena do mais alto (e maior) para
// o mais baixo e fica com os 80 primeiros.
func usableFormats(formats []YtdlpFormat, durationSecs uint64) []YtdlpFormat {
	var usable []YtdlpFormat
	for _, f := range formats {
		hasVideo, hasAudio := codecKind(f)
		if f.FormatID != nil && *f.FormatID != "" && (hasVideo || hasAudio) {
			usable = append(usable, f)
		}
	}
	sort.Slice(usable, func(i, j int) bool {
		if left, right := heightOr(usable[i]), heightOr(usable[j]); left != right {
			return left > right
		}
		return formatSize(usable[i], durationSecs) > formatSize(usable[j], durationSecs)
	})
	if len(usable) > 80 {
		usable = usable[:80]
	}
	return usable
}
