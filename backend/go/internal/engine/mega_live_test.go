package engine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"gdownloader-go/internal/providers/sites"
)

// Teste AO VIVO contra o Mega de verdade. Só roda quando GDL_MEGA_LIVE aponta para um arquivo com
// links de pasta do Mega (um por linha); sem a variável, é ignorado. Ele lista as pastas e baixa só
// arquivos pequenos para o disco interno, e prova a decifragem com o meta-MAC que o próprio Mega
// grava dentro da chave: se um byte estiver errado, o MAC não bate.
//
//	GDL_MEGA_LIVE=/caminho/links.txt GDL_MEGA_LIVE_MAX_MB=60 go test -run MegaAoVivo -v ./internal/engine
func liveMegaLinks(t *testing.T) []string {
	t.Helper()
	path := os.Getenv("GDL_MEGA_LIVE")
	if path == "" {
		t.Skip("GDL_MEGA_LIVE não definida: teste ao vivo ignorado")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var links []string
	for _, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			links = append(links, line)
		}
	}
	return links
}

func TestMegaAoVivoListaAsPastas(t *testing.T) {
	for index, link := range liveMegaLinks(t) {
		info, err := sites.MegaProvider{}.FileInfo(context.Background(), nil, link, "")
		if err != nil {
			t.Logf("pasta %02d: indisponível (%v)", index+1, err)
			continue
		}
		subdirs := map[string]bool{}
		for _, child := range *info.Children {
			if dir := filepath.Dir(*child.Path); dir != "." {
				subdirs[dir] = true
			}
		}
		t.Logf("pasta %02d: OK, %d arquivos, %d bytes, %d subpastas", index+1, len(*info.Children), info.Size, len(subdirs))
	}
}

func TestMegaAoVivoBaixaArquivoDaPastaEConfereMAC(t *testing.T) {
	maxBytes := uint64(60 << 20)
	folder, child := pickLiveChild(t, liveMegaLinks(t), maxBytes)
	// O mesmo arquivo é baixado em 1 e em 4 partes: os dois têm de dar bytes idênticos.
	hashes := map[uint32][32]byte{}
	var firstPath string
	for _, parts := range []uint32{1, 4} {
		parts := parts
		service := New(openEngineDB(t), 1)
		item, err := service.Add(context.Background(), AddRequest{
			URL: folder, DestDir: t.TempDir(), SelectedChildren: []string{child.source}, ParallelParts: &parts,
		})
		if err != nil {
			t.Fatal(err)
		}
		waitLive(t, service, item.ID)
		path := filepath.Join(mustItem(t, service, item.ID).DestPath, filepath.FromSlash(child.path))
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		hashes[parts] = sha256.Sum256(data)
		if firstPath == "" {
			firstPath = path
			keepSample(t, path, child.source)
		}
		assertMAC(t, path, child.source)
	}
	if hashes[1] != hashes[4] {
		t.Fatalf("1 parte e 4 partes geraram arquivos diferentes: a decifragem por partes está errada")
	}
}

// keepSample guarda uma cópia do arquivo baixado em GDL_MEGA_KEEP (se definida), para conferir por
// fora com outra ferramenta.
func keepSample(t *testing.T, path, source string) {
	t.Helper()
	target := os.Getenv("GDL_MEGA_KEEP")
	if target == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err == nil {
		err = os.WriteFile(target, data, 0o600)
	}
	if err == nil {
		if os.Getenv("GDL_MEGA_KEEP_KEY") != "" {
			key := sites.MegaProvider{}.ParseTarget(source).Key
			err = os.WriteFile(target+".key", []byte(hex.EncodeToString(key)), 0o600)
		}
	}
	if err != nil {
		t.Logf("não consegui guardar a amostra: %v", err)
	}
}

func TestMegaAoVivoBaixaPastaInteiraEConfereMAC(t *testing.T) {
	smallest, files := pickSmallestFolder(t, liveMegaLinks(t), 80<<20)
	service := New(openEngineDB(t), 1)
	item, err := service.Add(context.Background(), AddRequest{URL: smallest, DestDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitLive(t, service, item.ID)
	got := mustItem(t, service, item.ID)
	for _, file := range files {
		assertMAC(t, filepath.Join(got.DestPath, filepath.FromSlash(file.path)), file.source)
	}
	t.Logf("pasta inteira: %d arquivos conferidos pelo MAC", len(files))
}

type liveChild struct {
	path   string
	source string
	size   uint64
}

// pickLiveChild escolhe o MENOR arquivo (maior que zero) entre as pastas disponíveis, até maxBytes.
func pickLiveChild(t *testing.T, links []string, maxBytes uint64) (string, liveChild) {
	t.Helper()
	var bestFolder string
	var best liveChild
	for _, link := range links {
		info, err := sites.MegaProvider{}.FileInfo(context.Background(), nil, link, "")
		if err != nil || info.Children == nil {
			continue
		}
		for _, child := range *info.Children {
			if child.Size > 0 && child.Size <= maxBytes && (best.size == 0 || child.Size < best.size) {
				bestFolder, best = link, liveChild{path: *child.Path, source: *child.SourceURL, size: child.Size}
			}
		}
	}
	if best.size == 0 {
		t.Skip("nenhuma pasta viva com arquivo pequeno o bastante")
	}
	t.Logf("arquivo escolhido: %d bytes (%s)", best.size, filepath.Ext(best.path))
	return bestFolder, best
}

// pickSmallestFolder escolhe a pasta viva de menor tamanho total (até maxBytes) e devolve seus arquivos.
func pickSmallestFolder(t *testing.T, links []string, maxBytes uint64) (string, []liveChild) {
	t.Helper()
	var bestLink string
	var bestFiles []liveChild
	var bestTotal uint64
	for _, link := range links {
		info, err := sites.MegaProvider{}.FileInfo(context.Background(), nil, link, "")
		if err != nil || info.Children == nil || info.Size == 0 || info.Size > maxBytes {
			continue
		}
		if bestLink == "" || info.Size < bestTotal {
			bestLink, bestTotal, bestFiles = link, info.Size, nil
			for _, child := range *info.Children {
				bestFiles = append(bestFiles, liveChild{path: *child.Path, source: *child.SourceURL, size: child.Size})
			}
		}
	}
	if bestLink == "" {
		t.Skip("nenhuma pasta viva pequena o bastante para baixar inteira")
	}
	sort.Slice(bestFiles, func(i, j int) bool { return bestFiles[i].path < bestFiles[j].path })
	t.Logf("pasta escolhida: %d arquivos, %d bytes", len(bestFiles), bestTotal)
	return bestLink, bestFiles
}

// assertMAC confere o arquivo gravado com o meta-MAC embutido na chave do link do arquivo.
func assertMAC(t *testing.T, path, source string) {
	t.Helper()
	target := sites.MegaProvider{}.ParseTarget(source)
	if target == nil {
		t.Fatalf("link do arquivo ilegível")
	}
	got, err := megaMetaMAC(path, target.Key)
	if err != nil {
		t.Fatalf("ler o arquivo baixado: %v", err)
	}
	if !bytes.Equal(got[:], target.Key[24:32]) {
		t.Fatalf("MAC não confere (%x ≠ %x): a decifragem do arquivo está errada", got, target.Key[24:32])
	}
}

// waitLive espera o download ao vivo terminar (mais tempo que nos testes locais) e mostra o motivo se falhar.
func waitLive(t *testing.T, service *Service, id string) {
	t.Helper()
	liveWait(t, service, id)
}

// liveWait espera até 10 minutos pelo status "complete".
func liveWait(t *testing.T, service *Service, id string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Minute)
	for time.Now().Before(deadline) {
		item := mustItem(t, service, id)
		switch item.Status {
		case "complete":
			return
		case "error", "corrupted", "disk_full":
			msg := ""
			if item.Error != nil {
				msg = *item.Error
			}
			t.Fatalf("download terminou com %s: %s", item.Status, msg)
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("o download ao vivo não terminou em 10 minutos")
}

// O começo de um arquivo grande, decifrado, tem de ser reconhecível (cabeçalho de Matroska ou MP4):
// com a chave errada sairia lixo. Baixa só 1 MiB, com Range, de cada uma das pastas vivas. Muitos são partes de RAR (assinatura Rar!).
func TestMegaAoVivoCabecalhoDosArquivosGrandes(t *testing.T) {
	checked := 0
	for index, link := range liveMegaLinks(t) {
		target := sites.MegaProvider{}.ParseTarget(link)
		info, err := sites.MegaProvider{}.FileInfo(context.Background(), nil, link, "")
		if err != nil || info.Children == nil {
			continue
		}
		for _, child := range *info.Children {
			if child.Size < 10<<20 {
				continue
			}
			header := liveHeader(t, target.Handle, *child.SourceURL)
			if !looksLikeKnownFormat(header) {
				t.Errorf("pasta %02d: o início decifrado não é um formato conhecido (%x)", index+1, header[:12])
			}
			checked++
			break
		}
	}
	t.Logf("%d arquivos grandes com cabeçalho de vídeo válido depois de decifrar", checked)
	if checked == 0 {
		t.Skip("nenhuma pasta viva com arquivo grande")
	}
}

// liveHeader pede 1 MiB do começo do arquivo pelo endereço temporário da pasta e decifra.
func liveHeader(t *testing.T, folderHandle, source string) []byte {
	t.Helper()
	mega := sites.MegaProvider{}
	target := mega.ParseTarget(source)
	url, err := mega.ChildDownload(context.Background(), nil, folderHandle, target.Handle, "")
	if err != nil {
		t.Fatalf("pedir o endereço do arquivo: %v", err)
	}
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Range", "bytes=0-1048575")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	plain, err := io.ReadAll(sites.MegaDecryptReader(target.Key)(resp.Body, 0))
	if err != nil || len(plain) < 16 {
		t.Fatalf("ler o começo do arquivo: %v (%d bytes)", err, len(plain))
	}
	return plain
}

// looksLikeKnownFormat reconhece o cabeçalho de Matroska/WebM, MP4/MOV, RAR (v4 e v5), 7z e ZIP.
func looksLikeKnownFormat(header []byte) bool {
	signatures := [][]byte{
		{0x1A, 0x45, 0xDF, 0xA3},     // Matroska/WebM
		[]byte("Rar!\x1a\x07"),       // RAR 4 e 5
		{'7', 'z', 0xBC, 0xAF, 0x27}, // 7z
		[]byte("PK\x03\x04"),         // ZIP
	}
	for _, signature := range signatures {
		if bytes.HasPrefix(header, signature) {
			return true
		}
	}
	return bytes.Equal(header[4:8], []byte("ftyp"))
}
