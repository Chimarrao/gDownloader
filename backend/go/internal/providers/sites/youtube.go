package sites

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// YouTubeProvider baixa vídeos, playlists e canais do YouTube pelo yt-dlp. O app não fala com o
// YouTube: o yt-dlp lê os metadados (youtube_info.go) e baixa (youtube_run.go).
//
// As escolhas do usuário viajam no próprio link, como fragmento: "<link>#ytdlp_format=...&
// ytdlp_merge_format=mp4&ytdlp_write_subs=1". Os arquivos do pacote:
//
//	youtube.go           reconhece o link e lê essas escolhas
//	youtube_types.go     tipos do yt-dlp e configurações
//	youtube_formats.go   a lista de formatos do vídeo
//	youtube_info.go      o /file-info (nome, tamanho, formatos, playlist)
//	youtube_args.go      a linha de comando do download
//	youtube_progress.go  a leitura do progresso do yt-dlp
//	youtube_run.go       a execução do yt-dlp
type YouTubeProvider struct{}

// Matches diz se o endereço é do YouTube (youtube.com e subdomínios, youtu.be, YouTube Music).
func (p YouTubeProvider) Matches(rawURL string) bool {
	u := ParseURL(rawURL)
	if u == nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "youtu.be" || host == "youtube.com" || host == "music.youtube.com" ||
		strings.HasSuffix(host, ".youtube.com")
}

// IsCollection diz se o link é de uma playlist ou de um canal (vários vídeos), e não de um vídeo.
func (p YouTubeProvider) IsCollection(rawURL string) bool {
	clean := cleanURL(rawURL)
	return isPlaylistLink(clean) || isChannelURL(clean)
}

// ytdlpBin é o executável do yt-dlp: o que o Electron gerencia (GDOWNLOADER_YTDLP_BIN) ou o do PATH.
func ytdlpBin() string {
	if v := os.Getenv("GDOWNLOADER_YTDLP_BIN"); v != "" {
		return v
	}
	return "yt-dlp"
}

// cleanURL tira as escolhas (#ytdlp_...) do link, deixando o endereço que o yt-dlp entende.
// Um fragmento comum do YouTube (#t=30) é preservado.
func cleanURL(raw string) string {
	parts := strings.SplitN(raw, "#ytdlp_", 2)
	return strings.TrimSpace(parts[0])
}

// fragmentValue lê um valor do fragmento do link (#chave=valor&outra=...), já decodificado.
func fragmentValue(rawURL, key string) *string {
	_, fragment, found := strings.Cut(rawURL, "#")
	if !found {
		return nil
	}
	for _, part := range strings.Split(fragment, "&") {
		name, value, ok := strings.Cut(part, "=")
		if !ok || name != key {
			continue
		}
		if decoded, err := url.PathUnescape(value); err == nil {
			return &decoded
		}
		if decoded, err := url.QueryUnescape(value); err == nil {
			return &decoded
		}
		return &value
	}
	return nil
}

// YouTubeFragment lê uma escolha do fragmento do link ("" quando não há).
func YouTubeFragment(rawURL, key string) string {
	if v := fragmentValue(rawURL, key); v != nil {
		return *v
	}
	return ""
}

// truthy diz se o valor de uma opção liga o recurso ("1", "true", "yes" ou "on").
func truthy(value *string) bool {
	if value == nil {
		return false
	}
	switch *value {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// selectedValue procura a opção nos links marcados (selected_children), o primeiro que a tiver.
func selectedValue(selectedChildren *[]string, key string) *string {
	if selectedChildren == nil {
		return nil
	}
	for _, child := range *selectedChildren {
		if v := fragmentValue(child, key); v != nil {
			return v
		}
	}
	return nil
}

// selectedFlag diz se uma opção liga/desliga está ligada nos links marcados.
func selectedFlag(selectedChildren *[]string, key string) bool {
	return truthy(selectedValue(selectedChildren, key))
}

// selectedFormat é o formato escolhido (ytdlp_format) nos links marcados.
func selectedFormat(selectedChildren *[]string) *string {
	return selectedValue(selectedChildren, "ytdlp_format")
}

// optionOn diz se uma opção está ligada nos links marcados ou no próprio link colado.
func optionOn(rawURL string, selectedChildren *[]string, key string) bool {
	return selectedFlag(selectedChildren, key) || truthy(fragmentValue(rawURL, key))
}

// optionValue lê uma opção com valor: os links marcados vencem o link colado.
func optionValue(rawURL string, selectedChildren *[]string, key string) *string {
	if v := selectedValue(selectedChildren, key); v != nil {
		return v
	}
	return fragmentValue(rawURL, key)
}

// resolveFormatSelector acrescenta "/best" a um formato que junta vídeo e áudio, para o yt-dlp
// cair num formato único quando a combinação não existe. Vazio vira o melhor vídeo + melhor áudio.
func resolveFormatSelector(format string) string {
	trimmed := strings.TrimSpace(format)
	switch {
	case trimmed == "":
		return "bestvideo+bestaudio/best"
	case strings.Contains(trimmed, "/"):
		return trimmed
	case strings.Contains(trimmed, "+") || strings.Contains(trimmed, "bestvideo"):
		return trimmed + "/best"
	}
	return trimmed
}

// normalizeMergeFormat aceita o contêiner da mescla (mp4, mkv ou webm, com ou sem ponto).
func normalizeMergeFormat(value string) *string {
	normalized := strings.ToLower(strings.TrimLeft(strings.TrimSpace(value), "."))
	switch normalized {
	case "mp4", "mkv", "webm":
		return &normalized
	}
	return nil
}

// selectedPlaylistURLs devolve os vídeos marcados de uma playlist: os links marcados que não
// são escolha de formato. Nil quando o que foi marcado é só um formato do próprio vídeo.
func selectedPlaylistURLs(selectedChildren *[]string) *[]string {
	if selectedChildren == nil {
		return nil
	}
	var urls []string
	for _, child := range *selectedChildren {
		if !strings.Contains(child, "#ytdlp_format=") {
			urls = append(urls, cleanURL(child))
		}
	}
	if len(urls) == 0 {
		return nil
	}
	return &urls
}

// outputTemplate é o -o do yt-dlp. Arquivo único usa o caminho final; pasta (Pack e capítulos)
// grava "<pasta>/<nome da pasta>.<ext>" lá dentro.
func outputTemplate(destPath string, outputIsFolder bool) string {
	if !outputIsFolder {
		return destPath
	}
	base := filepath.Base(destPath)
	if strings.TrimSpace(base) == "" || base == "." || base == "/" {
		base = "YouTube"
	}
	return filepath.Join(destPath, base+".%(ext)s")
}

// chapterOutputTemplate é o nome de cada capítulo quando o vídeo é dividido.
func chapterOutputTemplate(destPath string) string {
	return filepath.Join(destPath, "%(title)s - %(section_number)03d %(section_title)s.%(ext)s")
}

// encodeFragment codifica o texto para o fragmento do link: tudo é escapado, menos letras,
// números e "-_.~" (o mesmo que o urlencoding do Rust fazia, "+" vira %2B e "/" vira %2F).
func encodeFragment(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		unreserved := (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') ||
			ch == '-' || ch == '_' || ch == '.' || ch == '~'
		if unreserved {
			b.WriteByte(ch)
		} else {
			fmt.Fprintf(&b, "%%%02X", ch)
		}
	}
	return b.String()
}

// playlistEntryURL é o endereço de um vídeo de playlist: a página do vídeo, ou o endereço
// montado pelo id quando o yt-dlp só devolveu o id.
func playlistEntryURL(entry YtdlpEntry) *string {
	if entry.WebpageURL != nil && *entry.WebpageURL != "" {
		return entry.WebpageURL
	}
	if entry.URL == nil {
		return nil
	}
	raw := *entry.URL
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return &raw
	}
	id := raw
	if entry.ID != nil && *entry.ID != "" {
		id = *entry.ID
	}
	built := "https://www.youtube.com/watch?v=" + id
	return &built
}

// isChannelURL reconhece o endereço de um canal (@nome, /channel/, /c/, /user/, /videos, /streams).
func isChannelURL(rawURL string) bool {
	parsed := ParseURL(rawURL)
	if parsed == nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host != "youtube.com" && !strings.HasSuffix(host, ".youtube.com") {
		return false
	}
	path := strings.ToLower(strings.Trim(strings.TrimSpace(parsed.Path), "/"))
	return strings.HasPrefix(path, "@") || strings.HasPrefix(path, "channel/") ||
		strings.HasPrefix(path, "c/") || strings.HasPrefix(path, "user/") ||
		strings.HasSuffix(path, "/videos") || strings.HasSuffix(path, "/streams")
}

// channelLimit é quantos vídeos ler de um canal (de 1 a 1000): vem do link
// (#ytdlp_channel_limit ou #ytdlp_limit) ou da variável GDOWNLOADER_YOUTUBE_CHANNEL_LIMIT.
func channelLimit(rawURL string) *uint32 {
	sources := []string{"", "", os.Getenv("GDOWNLOADER_YOUTUBE_CHANNEL_LIMIT")}
	if v := fragmentValue(rawURL, "ytdlp_channel_limit"); v != nil {
		sources[0] = *v
	}
	if v := fragmentValue(rawURL, "ytdlp_limit"); v != nil {
		sources[1] = *v
	}
	for _, source := range sources {
		n, err := strconv.ParseUint(source, 10, 32)
		if err != nil {
			continue
		}
		limit := uint32(min(max(n, 1), 1000))
		return &limit
	}
	return nil
}
