package sites

import (
	"fmt"
	"path/filepath"
	"strings"
)

// YouTubeJob é o download já decidido: o que baixar (links, formato) e como (mescla, legendas,
// capítulos, Pack). Sai do link colado, dos links marcados (selected_children) e das
// configurações; o motor usa o mesmo objeto para o Add (pasta ou arquivo?) e para o download.
type YouTubeJob struct {
	// URLs são os vídeos a baixar: os marcados de uma playlist ou o próprio link, sem as escolhas.
	URLs []string
	// Format é o seletor do yt-dlp (-f), já com "/best" quando junta vídeo e áudio.
	Format string
	// HasSplitMedia é verdade quando o formato junta vídeo e áudio de arquivos separados (há mescla).
	HasSplitMedia bool
	// MergeFormat é o contêiner final (mp4, mkv ou webm).
	MergeFormat string
	// SelectedMergeFormat é o contêiner escolhido na tela; nil quando vale o das configurações.
	SelectedMergeFormat *string
	// SelectedExt é o contêiner do formato escolhido quando ele não passa por mescla (ex.: o webm
	// de uma faixa só de áudio); nil quando há mescla. Vale mais que o contêiner de mescla no nome
	// do arquivo: um áudio webm gravado como .mp4 seria apontado como corrompido.
	SelectedExt   *string
	Pack          bool
	SplitChapters bool
	Thumbnail     bool
	Subs          bool
	MultiAudio    bool
	SubLangs      string
	// OutputIsFolder: Pack e capítulos geram vários arquivos, então o destino é uma pasta.
	OutputIsFolder bool
	// ProgressKey identifica o item nos avisos de progresso: o primeiro link marcado, ou o formato.
	ProgressKey string
}

// YouTubeRunOptions são os ajustes da execução que não vêm do link.
type YouTubeRunOptions struct {
	// SpeedLimitBps limita a velocidade em bytes por segundo (0 = livre).
	SpeedLimitBps uint64
	// FFmpegBin é o ffmpeg gerenciado pelo app, quando houver.
	FFmpegBin string
	// Playlist: o destino é a pasta de uma playlist ou canal, e cada vídeo vira um arquivo
	// "<título>.<ext>" dentro dela.
	Playlist bool
	// TempDir, quando preenchido, guarda os arquivos intermediários (partes baixadas e mescla)
	// nesta pasta, e só o resultado final é movido para o destino. Serve para o destino em disco
	// externo: o yt-dlp baixa vídeo e áudio ao mesmo tempo e o ffmpeg lê os dois enquanto grava a
	// mescla, o que sobrecarrega um HD USB.
	TempDir string
}

// NewJob lê as escolhas do usuário e as configurações e devolve o download decidido.
func (p YouTubeProvider) NewJob(rawURL string, selected []string, ctx DownloadContext) YouTubeJob {
	children := &selected
	job := YouTubeJob{
		Pack:          ctx.YoutubeDownloadPack || optionOn(rawURL, children, "ytdlp_download_pack"),
		SplitChapters: ctx.YoutubeSplitChapters || optionOn(rawURL, children, "ytdlp_split_chapters"),
		Thumbnail:     optionOn(rawURL, children, "ytdlp_write_thumbnail"),
		Subs:          optionOn(rawURL, children, "ytdlp_write_subs"),
		MultiAudio:    optionOn(rawURL, children, "ytdlp_multi_audio"),
	}
	job.OutputIsFolder = job.Pack || job.SplitChapters
	job.URLs = []string{cleanURL(rawURL)}
	if urls := selectedPlaylistURLs(children); urls != nil {
		job.URLs = *urls
	}

	format := "bestvideo+bestaudio/best"
	if chosen := optionValue(rawURL, children, "ytdlp_format"); chosen != nil {
		format = *chosen
	}
	job.Format = resolveFormatSelector(format)
	job.HasSplitMedia = strings.Contains(job.Format, "+") || strings.Contains(job.Format, "bestvideo")

	job.MergeFormat = "mp4"
	if chosen := optionValue(rawURL, children, "ytdlp_merge_format"); chosen != nil {
		job.SelectedMergeFormat = normalizeMergeFormat(*chosen)
	}
	switch {
	case job.SelectedMergeFormat != nil:
		job.MergeFormat = *job.SelectedMergeFormat
	case normalizeMergeFormat(ctx.YoutubeMergeFormat) != nil:
		job.MergeFormat = *normalizeMergeFormat(ctx.YoutubeMergeFormat)
	}

	if chosen := optionValue(rawURL, children, "ytdlp_ext"); chosen != nil && validContainerExt(*chosen) {
		job.SelectedExt = chosen
	}

	job.SubLangs = "pt,en"
	if chosen := optionValue(rawURL, children, "ytdlp_sub_langs"); chosen != nil && !blank(*chosen) {
		job.SubLangs = *chosen
	} else if !blank(ctx.YoutubeSubLangs) {
		job.SubLangs = ctx.YoutubeSubLangs
	}

	job.ProgressKey = job.Format
	if len(selected) > 0 {
		job.ProgressKey = selected[0]
	}
	return job
}

// validContainerExt aceita só extensões simples (letras e números, até 5): o valor vem de um link
// e vira parte do nome do arquivo.
func validContainerExt(ext string) bool {
	if len(ext) < 2 || len(ext) > 5 {
		return false
	}
	for _, r := range ext {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// BuildDownloadArgs devolve os argumentos do yt-dlp (sem o link do vídeo), os vídeos a baixar e o
// que o motor precisa saber do formato. Existe separado do Run para os testes.
func (p YouTubeProvider) BuildDownloadArgs(rawURL, destPath string, selectedChildren *[]string, ctx DownloadContext, speedLimitBps uint64, ffmpegBin string) (args []string, urls []string, format string, hasSplitMedia bool, outputIsFolder bool) {
	var selected []string
	if selectedChildren != nil {
		selected = *selectedChildren
	}
	job := p.NewJob(rawURL, selected, ctx)
	options := YouTubeRunOptions{SpeedLimitBps: speedLimitBps, FFmpegBin: ffmpegBin}
	return job.Args(destPath, ctx, options), job.URLs, job.Format, job.HasSplitMedia, job.OutputIsFolder
}

// Args monta a linha de comando do yt-dlp para este download, sem o link do vídeo no fim.
func (j YouTubeJob) Args(destPath string, ctx DownloadContext, options YouTubeRunOptions) []string {
	var args []string
	args = append(args, cookiesArgs(ctx)...)
	args = append(args, proxyArgs(ctx)...)
	args = append(args,
		"-f", j.Format,
		"--no-playlist",
		"--merge-output-format", j.MergeFormat,
		"--newline",
		"--progress-template", "download:GDLPROG %(progress._percent_str)s %(progress._speed_str)s %(progress._eta_str)s",
		"--retries", "3",
		"--fragment-retries", "3",
		"-c",
	)
	args = append(args, j.codecPreferenceArgs()...)
	args = append(args, j.outputArgs(destPath, options)...)
	if options.SpeedLimitBps > 0 {
		args = append(args, "--limit-rate", fmt.Sprintf("%d", options.SpeedLimitBps))
	}
	args = append(args, j.extraFilesArgs()...)
	if j.Pack || ctx.YoutubeDownloadSubs || j.Subs {
		args = append(args, "--write-subs", "--write-auto-sub", "--sub-lang", j.SubLangs)
		if ctx.YoutubeEmbedSubs {
			args = append(args, "--embed-subs")
		}
	}
	if !blank(options.FFmpegBin) {
		args = append(args, "--ffmpeg-location", options.FFmpegBin)
	}
	return args
}

// codecPreferenceArgs, ao mesclar em webm, prefere vídeo VP9 e áudio Opus entre os de mesma
// resolução: o webm não guarda H.264, e a mescla falharia ("Conversion failed"). Só vale para os
// seletores genéricos (melhor vídeo + melhor áudio); um formato escolhido pelo número fica como está.
func (j YouTubeJob) codecPreferenceArgs() []string {
	if j.MergeFormat != "webm" || !j.HasSplitMedia {
		return nil
	}
	return []string{"-S", "res,vcodec:vp9,acodec:opus"}
}

// outputArgs diz onde o yt-dlp grava. Sem pasta temporária, o caminho final vai direto no -o. Com
// ela, o yt-dlp precisa do destino como "home" e de nomes relativos: com -o absoluto ele ignora a
// pasta temporária e grava tudo no destino.
func (j YouTubeJob) outputArgs(destPath string, options YouTubeRunOptions) []string {
	home, name := filepath.Dir(destPath), filepath.Base(destPath)
	chapters := chapterOutputTemplate(destPath)
	switch {
	case options.Playlist:
		home, name = destPath, "%(title)s.%(ext)s"
	case j.OutputIsFolder:
		home, name = destPath, filepath.Base(outputTemplate(destPath, true))
	}
	if options.TempDir == "" {
		template := outputTemplate(destPath, j.OutputIsFolder)
		if options.Playlist {
			template = filepath.Join(destPath, name)
		}
		args := []string{"-o", template}
		if j.SplitChapters {
			args = append(args, "-o", "chapter:"+chapters)
		}
		return args
	}
	args := []string{"-P", "home:" + home, "-P", "temp:" + options.TempDir, "-o", name}
	if j.SplitChapters {
		args = append(args, "-o", "chapter:"+filepath.Base(chapters))
	}
	return args
}

// extraFilesArgs são os arquivos além do vídeo: capa, descrição e metadados (Pack), áudios extras.
func (j YouTubeJob) extraFilesArgs() []string {
	var args []string
	if j.Thumbnail || j.Pack {
		args = append(args, "--write-thumbnail")
	}
	if j.Pack {
		// Legenda, capa e metadados são anexos: se o YouTube limitar um deles, o vídeo não pode
		// ser descartado. Depois do yt-dlp, o motor confere se o vídeo existe.
		args = append(args, "--write-description", "--write-info-json", "--ignore-errors")
	}
	if j.MultiAudio {
		args = append(args, "--audio-multistreams")
	}
	if j.SplitChapters {
		args = append(args, "--split-chapters")
	}
	return args
}

// cookiesArgs manda o yt-dlp usar a sessão do YouTube: o arquivo de cookies, ou os cookies do navegador.
func cookiesArgs(ctx DownloadContext) []string {
	if !ctx.YoutubeUseCookies {
		return nil
	}
	if !blank(ctx.YoutubeCookiesFile) {
		return []string{"--cookies", ctx.YoutubeCookiesFile}
	}
	browser := ctx.YoutubeCookieBrowser
	if blank(browser) {
		browser = "chrome"
	}
	return []string{"--cookies-from-browser", browser}
}

// proxyArgs manda o yt-dlp usar o proxy das configurações (Tor, SOCKS5 ou HTTP).
func proxyArgs(ctx DownloadContext) []string {
	proxy := proxyAddress(ctx)
	if proxy == "" {
		return nil
	}
	return []string{"--proxy", proxy}
}

// proxyAddress monta o endereço do proxy; vazio quando não há proxy.
func proxyAddress(ctx DownloadContext) string {
	switch ctx.ProxyMode {
	case "tor":
		host, port := ctx.ProxyHost, ctx.ProxyPort
		if blank(host) {
			host = "127.0.0.1"
		}
		if port == 0 {
			port = 9050
		}
		if ctx.ProxyUsername != nil && *ctx.ProxyUsername != "" {
			password := ""
			if ctx.ProxyPassword != nil {
				password = *ctx.ProxyPassword
			}
			return fmt.Sprintf("socks5://%s:%s@%s:%d", *ctx.ProxyUsername, password, host, port)
		}
		return fmt.Sprintf("socks5://%s:%d", host, port)
	case "socks5":
		return fmt.Sprintf("socks5://%s:%d", ctx.ProxyHost, ctx.ProxyPort)
	case "http", "https":
		return fmt.Sprintf("http://%s:%d", ctx.ProxyHost, ctx.ProxyPort)
	}
	return ""
}
