package engine

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers/sites"
)

// saveCache guarda a leitura de um link como o /file-info do Capturador faz.
func saveCache(database *sql.DB, link string, info models.FileInfo) error {
	return db.SaveCachedFileInfo(database, link, sites.ProviderID("YouTube"), info.Filename, info.Size, info.DurationSecs,
		info.MimeType, info.IsFolder, info.Children, info.ThumbnailURL, info.ChannelName, info.ChannelThumbnailURL)
}

// fakeYtdlp é um yt-dlp de mentira (um script sh): responde ao -J com metadados fixos e, no
// download, escreve um MP4 mínimo no lugar certo e imprime as linhas de progresso de verdade.
// Cada chamada anota seus argumentos em args.log. SLOW=1 faz o download demorar (para pausar).
const fakeYtdlp = `#!/bin/sh
echo "$*" >> "$FAKE_DIR/args.log"
case " $* " in
*" -J "*)
  case " $* " in
  *" --flat-playlist "*)
    echo '{"title":"Lista Teste","entries":[{"id":"v1","title":"Um","url":"https://www.youtube.com/watch?v=v1"},{"id":"v1","title":"Um","url":"https://www.youtube.com/watch?v=v1"},{"id":"v2","title":"Dois","url":"https://www.youtube.com/watch?v=v2"}]}' ;;
  *)
    echo '{"id":"abc","title":"Video Teste","duration":10,"thumbnail":"https://i.ytimg.com/x.jpg","uploader":"Canal","formats":[{"format_id":"18","ext":"mp4","vcodec":"avc1","acodec":"mp4a","height":360,"filesize":1000},{"format_id":"137","ext":"mp4","vcodec":"avc1","acodec":"none","height":1080,"filesize":5000},{"format_id":"140","ext":"m4a","vcodec":"none","acodec":"mp4a","filesize":2000,"tbr":128}]}' ;;
  esac
  exit 0 ;;
esac
if [ -n "$FAKE_WEBMFAIL" ]; then echo "ERROR: Postprocessing: Conversion failed!" >&2; exit 1; fi
if [ -n "$FAKE_AUTH" ]; then echo "ERROR: [youtube] abc: Sign in to confirm you're not a bot" >&2; exit 1; fi
out=""; home=""; link=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) case "$2" in chapter:*) ;; *) out="$2" ;; esac; shift ;;
    -P) case "$2" in home:*) home="${2#home:}" ;; esac; shift ;;
    http*) link="$1" ;;
  esac
  shift
done
id="${link##*v=}"
out=$(printf '%s' "$out" | sed "s/%(title)s/t_$id/; s/%(ext)s/mp4/")
if [ -n "$home" ]; then out="$home/$out"; fi
mkdir -p "$(dirname "$out")"
echo "[download] Destination: $out.f137.mp4"
echo "GDLPROG  50.0% 1.0MiB/s 00:05"
if [ -n "$FAKE_SLOW" ]; then sleep 29.71; fi
echo "[download] Destination: $out.f140.m4a"
echo "GDLPROG 100.0% 2.0MiB/s 00:00"
echo "[Merger] Merging formats into \"$out\""
printf '\000\000\000\030ftypisom\000\000\000\000isomiso2' > "$out"
exit 0
`

// useFakeYtdlp instala o yt-dlp falso e devolve a pasta onde ele anota os argumentos.
func useFakeYtdlp(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("o yt-dlp falso é um script sh")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(script, []byte(fakeYtdlp), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GDOWNLOADER_YTDLP_BIN", script)
	t.Setenv("FAKE_DIR", dir)
	t.Setenv("GDOWNLOADER_FFMPEG_BIN", "")
	return dir
}

// fakeSleepAlive diz se o "sleep" do yt-dlp falso ainda existe. O padrão é uma regex que não
// casa com o próprio texto: assim nem este teste nem o comando que o iniciou aparecem no resultado.
func fakeSleepAlive() bool {
	return exec.Command("pgrep", "-f", `sleep 2[9]\.71`).Run() == nil
}

// calls devolve as linhas que o yt-dlp falso anotou (uma por chamada).
func calls(t *testing.T, dir string) []string {
	t.Helper()
	raw, _ := os.ReadFile(filepath.Join(dir, "args.log"))
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

const videoLink = "https://www.youtube.com/watch?v=abc"

// Vídeo avulso: o Add lê os metadados, o item ganha nome com a extensão da mescla, tamanho do
// formato escolhido, miniatura e canal; baixa pelo yt-dlp e termina com o tamanho real.
func TestYouTubeVideoBaixaPeloYtdlp(t *testing.T) {
	dir := useFakeYtdlp(t)
	service := New(openEngineDB(t), 1)
	dest := t.TempDir()
	chosen := videoLink + "#ytdlp_format=137%2Bbestaudio%2Fbest&ytdlp_merge_format=mp4"
	item, err := service.Add(context.Background(), AddRequest{URL: videoLink, DestDir: dest, SelectedChildren: []string{chosen}})
	if err != nil {
		t.Fatal(err)
	}
	if item.Provider != "YouTube" || item.Filename != "Video Teste.mp4" || item.Size != 5000 || item.IsFolder {
		t.Fatalf("item: provider=%s nome=%s tamanho=%d pasta=%v", item.Provider, item.Filename, item.Size, item.IsFolder)
	}
	if item.ChannelName == nil || *item.ChannelName != "Canal" || item.ThumbnailURL == nil || item.DurationSecs == nil || *item.DurationSecs != 10 {
		t.Fatalf("metadados: canal=%v miniatura=%v duração=%v", item.ChannelName, item.ThumbnailURL, item.DurationSecs)
	}
	if !strings.HasPrefix(item.IdentityKey, "youtube::") || len(item.Children) != 1 {
		t.Fatalf("identidade=%s filhos=%d", item.IdentityKey, len(item.Children))
	}
	waitStatus(t, service, item.ID, "complete")
	got := mustItem(t, service, item.ID)
	info, err := os.Stat(filepath.Join(dest, "Video Teste.mp4"))
	if err != nil || got.Size != uint64(info.Size()) || got.BytesDownloaded != got.Size {
		t.Fatalf("arquivo: erro=%v tamanho do item=%d bytes=%d", err, got.Size, got.BytesDownloaded)
	}
	last := calls(t, dir)[len(calls(t, dir))-1]
	for _, want := range []string{"-f 137+bestaudio/best", "--merge-output-format mp4", "--no-playlist", "-c", filepath.Join(dest, "Video Teste.mp4")} {
		if !strings.Contains(last, want) {
			t.Errorf("faltou %q nos argumentos: %s", want, last)
		}
	}
	if got.Children[0].Status == nil || *got.Children[0].Status != "complete" {
		t.Errorf("o formato escolhido deveria constar como concluído: %+v", got.Children[0].Status)
	}
}

// Pack e capítulos geram vários arquivos: o destino é uma pasta com o nome do vídeo.
func TestYouTubePackViraPasta(t *testing.T) {
	useFakeYtdlp(t)
	service := New(openEngineDB(t), 1)
	dest := t.TempDir()
	chosen := videoLink + "#ytdlp_format=18&ytdlp_download_pack=1"
	item, err := service.Add(context.Background(), AddRequest{URL: videoLink, DestDir: dest, SelectedChildren: []string{chosen}})
	if err != nil {
		t.Fatal(err)
	}
	if !item.IsFolder || item.Filename != "Video Teste" {
		t.Fatalf("o Pack deveria ser pasta 'Video Teste': pasta=%v nome=%s", item.IsFolder, item.Filename)
	}
	waitStatus(t, service, item.ID, "complete")
	if _, err := os.Stat(filepath.Join(dest, "Video Teste", "Video Teste.mp4")); err != nil {
		t.Fatalf("o vídeo do Pack não está dentro da pasta: %v", err)
	}
}

// O YouTube pede sessão: não adianta tentar de novo. O item vira erro definitivo do tipo
// autenticação, com a mensagem que diz o que fazer, e nenhuma tentativa extra é gasta.
func TestYouTubeSessaoExigidaEErroDefinitivo(t *testing.T) {
	useFakeYtdlp(t)
	t.Setenv("FAKE_AUTH", "1")
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: videoLink, DestDir: t.TempDir(), SelectedChildren: []string{videoLink + "#ytdlp_format=18"}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "error")
	got := mustItem(t, service, item.ID)
	if got.Error == nil || !strings.HasPrefix(*got.Error, "O YouTube pediu uma sessão válida") || got.RetryCount != 0 {
		t.Fatalf("erro=%v tentativas=%d", got.Error, got.RetryCount)
	}
	if got.ErrorKind == nil || *got.ErrorKind != "authentication" {
		t.Fatalf("tipo do erro = %v", got.ErrorKind)
	}
}

// Pausar mata o yt-dlp e o que ele abriu (nada fica gravando); retomar continua e conclui.
func TestYouTubePausarMataOYtdlpERetomaConcluindo(t *testing.T) {
	useFakeYtdlp(t)
	t.Setenv("FAKE_SLOW", "1")
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: videoLink, DestDir: t.TempDir(), SelectedChildren: []string{videoLink + "#ytdlp_format=18"}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "downloading")
	time.Sleep(400 * time.Millisecond)
	if err := service.Pause(item.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && fakeSleepAlive() {
		time.Sleep(50 * time.Millisecond)
	}
	if fakeSleepAlive() {
		t.Fatal("o processo do yt-dlp (ou o que ele abriu) continuou vivo depois de pausar")
	}
	t.Setenv("FAKE_SLOW", "")
	if err := service.Resume(item.ID); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
}

// Playlist: cada vídeo vira um arquivo dentro da pasta da playlist, e cada filho mostra o seu avanço.
func TestYouTubePlaylistBaixaUmArquivoPorVideo(t *testing.T) {
	useFakeYtdlp(t)
	service := New(openEngineDB(t), 1)
	dest := t.TempDir()
	list := "https://www.youtube.com/playlist?list=PLx"
	item, err := service.Add(context.Background(), AddRequest{URL: list, DestDir: dest})
	if err != nil {
		t.Fatal(err)
	}
	if !item.IsFolder || item.Filename != "Lista Teste" || len(item.Children) != 2 {
		t.Fatalf("item: pasta=%v nome=%s filhos=%d", item.IsFolder, item.Filename, len(item.Children))
	}
	waitStatus(t, service, item.ID, "complete")
	for _, name := range []string{"t_v1.mp4", "t_v2.mp4"} {
		if _, err := os.Stat(filepath.Join(dest, "Lista Teste", name)); err != nil {
			t.Errorf("faltou %s: %v", name, err)
		}
	}
	for _, child := range mustItem(t, service, item.ID).Children {
		if child.Status == nil || *child.Status != "complete" {
			t.Errorf("filho %s: %v", child.Filename, child.Status)
		}
	}
}

// Marcar só um vídeo da playlist baixa só ele.
func TestYouTubePlaylistBaixaSoOMarcado(t *testing.T) {
	useFakeYtdlp(t)
	service := New(openEngineDB(t), 1)
	dest := t.TempDir()
	item, err := service.Add(context.Background(), AddRequest{
		URL: "https://www.youtube.com/playlist?list=PLx", DestDir: dest,
		SelectedChildren: []string{"https://www.youtube.com/watch?v=v2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	if _, err := os.Stat(filepath.Join(dest, "Lista Teste", "t_v1.mp4")); !os.IsNotExist(err) {
		t.Fatalf("o v1 não foi marcado e não devia existir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "Lista Teste", "t_v2.mp4")); err != nil {
		t.Fatalf("o v2 foi marcado: %v", err)
	}
}

func TestYouTubePlaylistSelecaoQueNaoCasaFalha(t *testing.T) {
	useFakeYtdlp(t)
	_, err := New(openEngineDB(t), 1).Add(context.Background(), AddRequest{
		URL: "https://www.youtube.com/playlist?list=PLx", DestDir: t.TempDir(),
		SelectedChildren: []string{"https://www.youtube.com/watch?v=naoexiste"},
	})
	if err == nil || !strings.Contains(err.Error(), "Nenhum arquivo selecionado da pasta pôde ser resolvido") {
		t.Fatalf("erro = %v", err)
	}
}

// Destino em disco externo: os arquivos intermediários vão para uma pasta no disco interno e só
// o resultado final é movido (o yt-dlp recebe o destino como "home" e nomes relativos).
func TestYouTubeDiscoExternoUsaPastaTemporariaInterna(t *testing.T) {
	dir := useFakeYtdlp(t)
	useExternalUnder(t, "externo", "usb")
	service := New(openEngineDB(t), 1)
	dest := filepath.Join(t.TempDir(), "externo")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	item, err := service.Add(context.Background(), AddRequest{URL: videoLink, DestDir: dest, SelectedChildren: []string{videoLink + "#ytdlp_format=18"}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "complete")
	last := calls(t, dir)[len(calls(t, dir))-1]
	if !strings.Contains(last, "-P home:"+dest) || !strings.Contains(last, "-P temp:") || strings.Contains(last, "temp:"+dest) {
		t.Fatalf("o yt-dlp devia usar pasta temporária interna: %s", last)
	}
	if _, err := os.Stat(filepath.Join(dest, "Video Teste.mp4")); err != nil {
		t.Fatalf("o arquivo final não chegou ao destino: %v", err)
	}
}

// O Capturador já leu o link: o Add usa o que ele guardou e não chama o yt-dlp para ler de novo.
func TestYouTubeAddUsaALeituraDoCapturador(t *testing.T) {
	dir := useFakeYtdlp(t)
	database := openEngineDB(t)
	info, err := sites.YouTubeProvider{}.InfoFor(videoLink, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveCache(database, videoLink, info); err != nil {
		t.Fatal(err)
	}
	before := len(calls(t, dir))
	if _, err := New(database, 1).plan(context.Background(), videoLink); err != nil {
		t.Fatal(err)
	}
	if after := len(calls(t, dir)); after != before {
		t.Fatalf("o plano chamou o yt-dlp de novo (%d → %d chamadas)", before, after)
	}
}

// Tirar da lista um download do YouTube parado apaga os parciais do yt-dlp dele, mas não mexe nos
// de outro download da mesma pasta nem no arquivo final.
func TestYouTubeRemoverApagaSoOsParciaisDoItem(t *testing.T) {
	useFakeYtdlp(t)
	t.Setenv("FAKE_SLOW", "1")
	service := New(openEngineDB(t), 1)
	dest := t.TempDir()
	item, err := service.Add(context.Background(), AddRequest{URL: videoLink, DestDir: dest, SelectedChildren: []string{videoLink + "#ytdlp_format=18"}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "downloading")
	if err := service.Pause(item.ID); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "paused")
	mine := filepath.Join(dest, "Video Teste.f137.mp4.part")
	others := filepath.Join(dest, "Outro Video.f137.mp4.part")
	for _, path := range []string{mine, others} {
		if err := os.WriteFile(path, []byte("parcial"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Remove(item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Errorf("o parcial do item deveria ter sido apagado: %v", err)
	}
	if _, err := os.Stat(others); err != nil {
		t.Errorf("o parcial de outro download não pode ser apagado: %v", err)
	}
}

// Faixa só de áudio: o arquivo leva a extensão do próprio formato (.m4a), não a da mescla (.mp4);
// senão o conteúdo não bateria com a extensão e o item seria apontado como corrompido.
func TestYouTubeSoAudioUsaAExtensaoDoFormato(t *testing.T) {
	useFakeYtdlp(t)
	info, err := sites.YouTubeProvider{}.InfoFor(videoLink, nil)
	if err != nil {
		t.Fatal(err)
	}
	var audio string
	for _, child := range *info.Children {
		if strings.Contains(*child.SourceURL, "ytdlp_format=140") {
			audio = *child.SourceURL
		}
	}
	item, err := New(openEngineDB(t), 1).Add(context.Background(), AddRequest{URL: videoLink, DestDir: t.TempDir(), SelectedChildren: []string{audio + "&ytdlp_merge_format=mp4"}})
	if err != nil {
		t.Fatal(err)
	}
	if item.Filename != "Video Teste.m4a" {
		t.Fatalf("o áudio deveria sair como .m4a, saiu %q", item.Filename)
	}
}

// Vídeo que só existe em H.264/AAC não cabe em WebM: erro definitivo (sem tentativas à toa) com a
// mensagem que diz o que fazer.
func TestYouTubeWebmImpossivelEErroDefinitivo(t *testing.T) {
	useFakeYtdlp(t)
	t.Setenv("FAKE_WEBMFAIL", "1")
	service := New(openEngineDB(t), 1)
	chosen := videoLink + "#ytdlp_format=bestvideo%2Bbestaudio%2Fbest&ytdlp_merge_format=webm"
	item, err := service.Add(context.Background(), AddRequest{URL: videoLink, DestDir: t.TempDir(), SelectedChildren: []string{chosen}})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, item.ID, "error")
	got := mustItem(t, service, item.ID)
	if got.Error == nil || *got.Error != sites.YouTubeWebmMessage || got.RetryCount != 0 {
		t.Fatalf("erro=%v tentativas=%d", got.Error, got.RetryCount)
	}
}
