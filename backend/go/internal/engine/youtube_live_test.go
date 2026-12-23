package engine

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Testes AO VIVO do YouTube: rodam o yt-dlp de verdade contra o YouTube. Ficam desligados; ligue com
//
//	GDL_YT_LIVE=https://www.youtube.com/watch?v=... go test -run YouTubeAoVivo ./internal/engine
//
// Usam GDOWNLOADER_YTDLP_BIN e GDOWNLOADER_FFMPEG_BIN, se definidos. Gravam só em pasta temporária
// do disco interno e apagam tudo no fim.
func liveYouTubeLink(t *testing.T) string {
	t.Helper()
	link := os.Getenv("GDL_YT_LIVE")
	if link == "" {
		t.Skip("GDL_YT_LIVE não definida")
	}
	return link
}

func TestYouTubeAoVivoBaixaPausaERetoma(t *testing.T) {
	link := liveYouTubeLink(t)
	service := New(openEngineDB(t), 1)
	dest := t.TempDir()
	item, err := service.Add(context.Background(), AddRequest{URL: link, DestDir: dest})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	t.Logf("item: nome=%q tamanho=%d filhos=%d canal=%v duração=%v", item.Filename, item.Size, len(item.Children), item.ChannelName, item.DurationSecs)
	if err := service.SetSpeedLimit(item.ID, 60); err != nil { // 60 KiB/s: dá tempo de pausar no meio
		t.Fatal(err)
	}
	waitLiveStatus(t, service, item.ID, "downloading", 60*time.Second)
	partialSize := waitPartialFile(t, dest, 90*time.Second)
	if err := service.Pause(item.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	kept, _ := filepath.Glob(filepath.Join(dest, "*.part"))
	t.Logf("pausou com %d bytes parciais; ficaram no disco: %v", partialSize, kept)
	if len(kept) == 0 {
		t.Fatal("pausar apagou o arquivo parcial: a retomada recomeçaria do zero")
	}
	if err := service.SetSpeedLimit(item.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := service.Resume(item.ID); err != nil {
		t.Fatal(err)
	}
	waitLiveStatus(t, service, item.ID, "complete", 180*time.Second)
	got := mustItem(t, service, item.ID)
	info, err := os.Stat(got.DestPath)
	if err != nil || info.Size() < 50_000 || got.Size != uint64(info.Size()) {
		t.Fatalf("arquivo final: erro=%v tamanho=%v item=%d", err, info, got.Size)
	}
	t.Logf("baixado: %s (%d bytes)", got.DestPath, info.Size())
	if probe, err := exec.Command(ffprobeBin(), "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", got.DestPath).Output(); err == nil {
		t.Logf("ffprobe: duração %s s", strings.TrimSpace(string(probe)))
	} else {
		t.Errorf("ffprobe não leu o arquivo (corrompido?): %v", err)
	}
}

func TestYouTubeAoVivoPackTrazVideoCapaEMetadados(t *testing.T) {
	link := liveYouTubeLink(t)
	service := New(openEngineDB(t), 1)
	dest := t.TempDir()
	chosen := link + "#ytdlp_format=18&ytdlp_download_pack=1&ytdlp_sub_langs=en"
	item, err := service.Add(context.Background(), AddRequest{URL: link, DestDir: dest, SelectedChildren: []string{chosen}})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if !item.IsFolder {
		t.Fatalf("o Pack deveria ser pasta")
	}
	waitLiveStatus(t, service, item.ID, "complete", 180*time.Second)
	entries, _ := os.ReadDir(mustItem(t, service, item.ID).DestPath)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	t.Logf("conteúdo do Pack: %v", names)
	joined := strings.Join(names, "|")
	for _, want := range []string{".mp4", ".info.json", ".description"} {
		if !strings.Contains(joined, want) {
			t.Errorf("o Pack não tem %s: %v", want, names)
		}
	}
}

// waitPartialFile espera o yt-dlp começar a gravar o arquivo parcial (.part) e devolve o tamanho dele.
func waitPartialFile(t *testing.T, dir string, limit time.Duration) int64 {
	t.Helper()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		files, _ := filepath.Glob(filepath.Join(dir, "*.part"))
		for _, file := range files {
			if info, err := os.Stat(file); err == nil && info.Size() > 100_000 {
				return info.Size()
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("o yt-dlp não gravou nenhum arquivo parcial a tempo")
	return 0
}

func ffprobeBin() string {
	if ffmpeg := os.Getenv("GDOWNLOADER_FFMPEG_BIN"); ffmpeg != "" {
		return filepath.Join(filepath.Dir(ffmpeg), "ffprobe")
	}
	return "ffprobe"
}

// waitLiveStatus espera o status com um prazo maior que o dos testes locais (rede de verdade).
func waitLiveStatus(t *testing.T, service *Service, id, status string, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		current := mustItem(t, service, id)
		if current.Status == status {
			return
		}
		if current.Status == "error" || current.Status == "corrupted" {
			msg := ""
			if current.Error != nil {
				msg = *current.Error
			}
			t.Fatalf("falhou antes de %s: status=%s erro=%s", status, current.Status, msg)
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("não chegou em %s em %s (status %s)", status, limit, mustItem(t, service, id).Status)
}
