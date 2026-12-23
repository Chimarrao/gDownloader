package sites

import (
	"regexp"
	"strconv"
	"strings"
)

// progressLine lê a linha de progresso que pedimos ao yt-dlp (--progress-template):
// "GDLPROG  42.5% 1.5MiB/s 00:09". Os grupos são a porcentagem, a velocidade e o tempo restante.
var progressLine = regexp.MustCompile(`GDLPROG\s*([0-9.]+)%\s+(.+?)\s+(\S+)\s*$`)

// speedText lê a velocidade do yt-dlp ("1.5MiB/s", "500KiB/s", "2MB/s").
var speedText = regexp.MustCompile(`([0-9.]+)\s*([KMGT]?)(?:i?B)?/s`)

// parseSpeedBps converte a velocidade do yt-dlp em bytes por segundo; "N/A" e vazio dão zero.
func parseSpeedBps(value string) uint64 {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || trimmed == "N/A" || trimmed == "--" {
		return 0
	}
	match := speedText.FindStringSubmatch(trimmed)
	if len(match) < 3 {
		return 0
	}
	number, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return 0
	}
	multiplier := map[string]float64{"": 1, "K": 1 << 10, "M": 1 << 20, "G": 1 << 30, "T": 1 << 40}[strings.ToUpper(match[2])]
	return uint64(number*multiplier + 0.5)
}

// parseEtaSecs converte o tempo restante ("01:02:03", "02:05" ou "45") em segundos.
func parseEtaSecs(value string) uint64 {
	text := strings.TrimSpace(value)
	if text == "" || text == "N/A" || text == "--" {
		return 0
	}
	var total uint64
	for _, part := range strings.Split(text, ":") {
		number, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return 0
		}
		total = total*60 + number
	}
	return total
}

// parseProgress lê uma linha do yt-dlp. Devolve nil se ela não é de progresso. O avanço sai na
// escala sintética (de 0 a SyntheticProgressTotal) e vale só para a fase atual.
func parseProgress(line string) *YouTubeProgressUpdate {
	match := progressLine.FindStringSubmatch(line)
	if len(match) < 4 {
		return nil
	}
	percent, _ := strconv.ParseFloat(match[1], 64)
	percent = min(max(percent, 0), 100)
	speed := parseSpeedBps(match[2])
	eta := parseEtaSecs(match[3])
	total := SyntheticProgressTotal
	return &YouTubeProgressUpdate{
		BytesDownloaded: uint64(float64(total)*percent/100.0 + 0.5),
		TotalBytes:      total,
		ChildSpeedBps:   &speed,
		ChildEtaSecs:    &eta,
	}
}

// phaseBounds divide a barra de 0 a 10.000 entre as fases. Com vídeo e áudio separados: o vídeo
// ocupa até 8.500, o áudio até 9.500 e a mescla o resto. Sem mescla, o download ocupa até 9.500.
// Devolve onde a fase começa e quanto ela ocupa.
func phaseBounds(phaseCount uint32, hasSplitMedia bool) (uint64, uint64) {
	if !hasSplitMedia {
		return 0, 9500
	}
	switch phaseCount {
	case 0, 1:
		return 0, 8500
	case 2:
		return 8500, 1000
	default:
		return 9500, 0
	}
}

// phaseProgress converte o avanço da fase atual (0 a 10.000) em avanço da barra inteira.
func phaseProgress(downloaded uint64, phaseCount uint32, hasSplitMedia bool) uint64 {
	base, span := phaseBounds(phaseCount, hasSplitMedia)
	if span == 0 {
		return base
	}
	downloaded = min(downloaded, SyntheticProgressTotal)
	return base + downloaded*span/SyntheticProgressTotal
}

// mergeProgress é onde a barra fica enquanto o ffmpeg mescla vídeo e áudio.
func mergeProgress(hasSplitMedia bool) uint64 {
	if hasSplitMedia {
		return 9600
	}
	return 9750
}
