package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Prazos da leitura de metadados pelo yt-dlp.
const (
	infoTimeout    = 45 * time.Second
	channelTimeout = 10 * time.Second
)

// isSessionRequiredError reconhece a falha de quem o YouTube pede para entrar na conta (o aviso
// de "não sou um robô") ou cookies inválidos.
func isSessionRequiredError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"sessão válida", "session", "sign in", "confirm you", "cookies", "bot"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// infoWithCookiesRetry lê o link e, se o YouTube pedir sessão, tenta de novo sem cookies (vídeo
// público) e depois com os cookies do Chrome.
func infoWithCookiesRetry(clean string, isPlaylist bool, limit *uint32, dctx *DownloadContext) (*YtdlpInfo, error) {
	info, err := readInfo(clean, isPlaylist, limit, dctx)
	if err == nil || !isSessionRequiredError(err) {
		return info, err
	}
	base := DefaultDownloadContext()
	if dctx != nil {
		base = *dctx
	}
	withoutCookies := base
	withoutCookies.YoutubeUseCookies = false
	withoutCookies.YoutubeCookiesFile = ""
	withoutCookies.YoutubeCookieBrowser = ""
	if retried, retryErr := readInfo(clean, isPlaylist, limit, &withoutCookies); retryErr == nil {
		return retried, nil
	}
	withChrome := base
	withChrome.YoutubeUseCookies = true
	withChrome.YoutubeCookiesFile = ""
	if blank(withChrome.YoutubeCookieBrowser) {
		withChrome.YoutubeCookieBrowser = "chrome"
	}
	if retried, retryErr := readInfo(clean, isPlaylist, limit, &withChrome); retryErr == nil {
		return retried, nil
	}
	return info, err
}

// readInfo roda o yt-dlp -J no link. Playlist e canal usam a leitura rápida (--flat-playlist),
// limitada a `playlistEnd` vídeos.
func readInfo(rawURL string, flatPlaylist bool, playlistEnd *uint32, dctx *DownloadContext) (*YtdlpInfo, error) {
	var args []string
	if dctx != nil {
		args = append(args, cookiesArgs(*dctx)...)
		args = append(args, proxyArgs(*dctx)...)
	}
	args = append(args, "-J", "--no-warnings")
	if flatPlaylist {
		args = append(args, "--flat-playlist")
		if playlistEnd != nil {
			args = append(args, "--playlist-end", fmt.Sprintf("%d", *playlistEnd))
		}
	} else {
		args = append(args, "--no-playlist")
	}
	args = append(args, rawURL)
	ctx, cancel := context.WithTimeout(context.Background(), infoTimeout)
	defer cancel()
	stdout, err := exec.CommandContext(ctx, ytdlpBin(), args...).Output()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("yt-dlp demorou demais para ler metadados do YouTube")
		}
		if exit, ok := err.(*exec.ExitError); ok {
			if stderr := strings.TrimSpace(string(exit.Stderr)); stderr != "" {
				return nil, fmt.Errorf("%s", stderr)
			}
			return nil, fmt.Errorf("yt-dlp falhou ao ler o link do YouTube")
		}
		return nil, fmt.Errorf("yt-dlp falhou ao ler o link do YouTube: %w", err)
	}
	var info YtdlpInfo
	if err := json.Unmarshal(stdout, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

// readChannelInfo lê o avatar do canal (uma chamada curta). Nil se não conseguir.
func readChannelInfo(channelID string) *YtdlpChannelInfo {
	ctx, cancel := context.WithTimeout(context.Background(), channelTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, ytdlpBin(), "-J", "--flat-playlist", "--playlist-items", "0",
		"--no-warnings", "https://www.youtube.com/channel/"+channelID).Output()
	if err != nil {
		return nil
	}
	var info YtdlpChannelInfo
	if json.Unmarshal(out, &info) != nil {
		return nil
	}
	return &info
}
