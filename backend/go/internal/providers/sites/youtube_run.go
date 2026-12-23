package sites

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// YouTubeAuthMessage é o texto mostrado quando o YouTube exige uma sessão válida. Repetir o
// comando não adianta (gasta vaga e nunca recupera), então o motor trata como falha definitiva.
const YouTubeAuthMessage = "O YouTube pediu uma sessão válida. Em Configurações > YouTube, informe um arquivo de cookies Netscape exportado de uma sessão privada recém-autenticada; depois use Repetir. Cookies lidos do navegador aberto podem ser rotacionadas pelo YouTube e deixar de funcionar."

// YouTubeWebmMessage é o texto mostrado quando a mescla em WebM é impossível: o vídeo só existe em
// H.264/AAC, e o WebM só guarda VP9/AV1 e Opus/Vorbis. Repetir não adianta.
const YouTubeWebmMessage = "Este vídeo só existe em H.264/AAC e não cabe em WebM. Escolha MP4 ou MKV como formato de saída."

// Run baixa o vídeo (ou os vídeos marcados) com o yt-dlp e devolve o tamanho final do que foi
// gravado. Cancelar o ctx (pausa ou cancelamento) encerra o yt-dlp e o ffmpeg; os arquivos
// parciais ficam e o próximo Run continua deles (-c). onProgress recebe a fase e o avanço.
func (p YouTubeProvider) Run(ctx context.Context, rawURL, destPath string, selected []string, dctx DownloadContext, options YouTubeRunOptions, onProgress func(YouTubeProgressUpdate)) (uint64, error) {
	job := p.NewJob(rawURL, selected, dctx)
	if err := prepareOutput(destPath, job.OutputIsFolder || options.Playlist); err != nil {
		return 0, err
	}
	if options.FFmpegBin == "" {
		options.FFmpegBin = os.Getenv("GDOWNLOADER_FFMPEG_BIN")
	}
	if options.TempDir != "" {
		if err := os.MkdirAll(options.TempDir, 0o755); err != nil {
			return 0, fmt.Errorf("criar a pasta temporária do yt-dlp: %w", err)
		}
	}
	started := time.Now()
	tracker := newYouTubeTracker(job, options.Playlist, onProgress)
	args := job.Args(destPath, dctx, options)
	for _, link := range job.URLs {
		if err := runYtdlp(ctx, append(append([]string{}, args...), link), link, tracker); err != nil {
			return tracker.grandDownloaded, err
		}
		if err := tracker.finishItem(destPath); err != nil {
			return tracker.grandDownloaded, err
		}
	}
	if size := OutputSize(destPath, started); size > 0 {
		return size, nil
	}
	return tracker.grandDownloaded, nil
}

// prepareOutput cria a pasta do destino (Pack e capítulos) ou a pasta que vai ter o arquivo.
func prepareOutput(destPath string, isFolder bool) error {
	dir := filepath.Dir(destPath)
	if isFolder {
		dir = destPath
	}
	if dir == "." || dir == "" {
		return nil
	}
	return os.MkdirAll(dir, 0o755)
}

// runYtdlp executa uma chamada do yt-dlp e manda cada linha da saída ao tracker. Falha com o
// motivo que o próprio yt-dlp deu.
func runYtdlp(ctx context.Context, args []string, link string, tracker *youtubeTracker) error {
	cmd := exec.CommandContext(ctx, ytdlpBin(), args...)
	killWhenCancelled(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("não consegui iniciar o yt-dlp: %w", err)
	}
	tracker.startItem(link)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		tracker.line(scanner.Text())
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		sweepGroup(cmd)
		return ctx.Err()
	}
	if waitErr != nil {
		return fmt.Errorf("%s", ytdlpFailure(stderr.String(), tracker.job))
	}
	return nil
}

// ytdlpFailure escolhe o motivo da falha na saída de erro do yt-dlp: o aviso de sessão vira a
// mensagem que diz o que fazer; senão, a última linha "ERROR:" (ou o texto todo).
func ytdlpFailure(stderr string, job YouTubeJob) string {
	text := strings.TrimSpace(stderr)
	if IsYouTubeAuthError(text) {
		return YouTubeAuthMessage
	}
	if job.MergeFormat == "webm" && job.HasSplitMedia && strings.Contains(text, "Conversion failed") {
		return YouTubeWebmMessage
	}
	if text == "" {
		return "yt-dlp falhou ao baixar o video"
	}
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "ERROR:") {
			return strings.TrimSpace(lines[i])
		}
	}
	return text
}

// IsYouTubeAuthError reconhece a recusa do YouTube que exige sessão (o aviso de "não sou um robô"
// ou cookies que deixaram de valer).
func IsYouTubeAuthError(message string) bool {
	lower := strings.ToLower(message)
	return strings.Contains(lower, "sign in to confirm you're not a bot") ||
		strings.Contains(lower, "sign in to confirm you’re not a bot") ||
		strings.Contains(lower, "youtube account cookies are no longer valid")
}

// IsYouTubeAuthMessage reconhece a mensagem que Run devolve quando o YouTube exige sessão.
func IsYouTubeAuthMessage(message string) bool {
	return strings.HasPrefix(message, YouTubeAuthMessage[:strings.Index(YouTubeAuthMessage, ".")]) || IsYouTubeAuthError(message)
}

// IsYouTubePermanentMessage reconhece as falhas do YouTube que repetir não resolve: sessão exigida
// e mescla impossível em WebM.
func IsYouTubePermanentMessage(message string) bool {
	return IsYouTubeAuthMessage(message) || message == YouTubeWebmMessage
}

// youtubeTracker acompanha a saída do yt-dlp e converte em avisos de progresso na escala
// sintética (ver SyntheticProgressTotal). A barra geral soma 10.000 por vídeo; o filho (o
// formato escolhido, ou o vídeo da playlist) tem a sua própria escala de 0 a 10.000.
type youtubeTracker struct {
	job      YouTubeJob
	playlist bool
	emit     func(YouTubeProgressUpdate)

	mu              sync.Mutex
	key             string
	itemName        string
	grandTotal      uint64
	grandDownloaded uint64
	itemDownloaded  uint64
	itemTotal       uint64
	phaseCount      uint32
	stage           string
	synthetic       uint64
}

// newYouTubeTracker prepara o acompanhamento: o total geral já conta todos os vídeos.
func newYouTubeTracker(job YouTubeJob, playlist bool, emit func(YouTubeProgressUpdate)) *youtubeTracker {
	return &youtubeTracker{
		job: job, playlist: playlist, emit: emit,
		grandTotal: SyntheticProgressTotal * uint64(len(job.URLs)),
	}
}

// startItem zera o estado de um vídeo novo. Em playlist, o filho é identificado pelo link dele.
func (t *youtubeTracker) startItem(link string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.key = t.job.ProgressKey
	if t.playlist {
		t.key = link
	}
	t.itemName = filepath.Base(link)
	if t.itemName == "" {
		t.itemName = "YouTube"
	}
	t.itemDownloaded, t.itemTotal, t.phaseCount, t.stage, t.synthetic = 0, 0, 0, "", 0
}

// line interpreta uma linha do yt-dlp: mudança de fase (vídeo, áudio, mescla) ou avanço.
func (t *youtubeTracker) line(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := strings.TrimSpace(line)
	switch {
	case strings.HasPrefix(text, "[download] Destination:"):
		t.phaseCount++
		t.stage = "Baixando vídeo"
		if t.phaseCount > 1 {
			t.stage = "Baixando áudio"
		}
		t.synthetic = max(t.synthetic, phaseProgress(t.itemDownloaded, t.phaseCount, t.job.HasSplitMedia))
		t.sendStage()
	case strings.HasPrefix(text, "[download] Resuming download at byte") && t.stage == "":
		t.stage = "Baixando vídeo"
		t.sendStage()
	case strings.HasPrefix(text, "[Merger]") || strings.HasPrefix(text, "[ffmpeg]") || strings.Contains(text, "Merging formats"):
		t.stage = "Mesclando arquivos"
		t.synthetic = max(t.synthetic, mergeProgress(t.job.HasSplitMedia))
		t.sendStage()
	}
	if update := parseProgress(line); update != nil {
		t.progress(update)
	}
}

// progress registra o avanço da fase atual e avisa a interface.
func (t *youtubeTracker) progress(update *YouTubeProgressUpdate) {
	if update.TotalBytes > 0 {
		t.itemTotal = update.TotalBytes
	}
	t.itemDownloaded = update.BytesDownloaded
	t.synthetic = max(t.synthetic, phaseProgress(update.BytesDownloaded, t.phaseCount, t.job.HasSplitMedia))
	name := t.stage
	if name == "" {
		name = t.itemName
	}
	t.send(name, update.ChildSpeedBps, update.ChildEtaSecs)
}

// sendStage avisa só a mudança de fase, sem velocidade.
func (t *youtubeTracker) sendStage() {
	zero := uint64(0)
	t.send(t.stage, &zero, &zero)
}

// send monta o aviso: geral = vídeos já concluídos + avanço do atual; filho = avanço do atual.
func (t *youtubeTracker) send(stage string, speed, eta *uint64) {
	if t.emit == nil {
		return
	}
	key, synthetic, childTotal := t.key, t.synthetic, max(t.itemTotal, SyntheticProgressTotal)
	t.emit(YouTubeProgressUpdate{
		BytesDownloaded:      t.grandDownloaded + synthetic,
		TotalBytes:           t.grandTotal,
		ChildPath:            &key,
		ChildFilename:        &stage,
		ChildBytesDownloaded: &synthetic,
		ChildTotalBytes:      &childTotal,
		ChildSpeedBps:        speed,
		ChildEtaSecs:         eta,
	})
}

// finishItem fecha o vídeo: soma o avanço dele ao geral, confere o Pack (precisa ter o arquivo principal) e
// avisa "Concluído".
func (t *youtubeTracker) finishItem(destPath string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.job.Pack && !HasMediaOutput(destPath) {
		return fmt.Errorf("yt-dlp concluiu o Pack sem produzir o arquivo de vídeo ou áudio")
	}
	t.synthetic = SyntheticProgressTotal
	t.grandDownloaded += SyntheticProgressTotal
	t.stage = "Concluído"
	zero := uint64(0)
	if t.emit != nil {
		key, stage, done, total := t.key, t.stage, SyntheticProgressTotal, SyntheticProgressTotal
		t.emit(YouTubeProgressUpdate{
			BytesDownloaded: t.grandDownloaded, TotalBytes: t.grandTotal,
			ChildPath: &key, ChildFilename: &stage, ChildBytesDownloaded: &done, ChildTotalBytes: &total,
			ChildSpeedBps: &zero, ChildEtaSecs: &zero,
		})
	}
	return nil
}
