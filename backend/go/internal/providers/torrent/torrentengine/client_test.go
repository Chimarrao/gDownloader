package torrentengine

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

// writeTestTorrent grava um .torrent v1 mínimo e válido em um diretório
// temporário, para exercitar leitura de arquivo e checagens de client sem rede.
func writeTestTorrent(t *testing.T) string {
	t.Helper()
	info := metainfo.Info{
		PieceLength: 16384,
		Name:        "arquivo.txt",
		Length:      5,
		Pieces:      make([]byte, 20),
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatalf("falha ao codificar info do torrent de teste: %v", err)
	}
	mi := metainfo.MetaInfo{InfoBytes: infoBytes}
	var buf bytes.Buffer
	if err := mi.Write(&buf); err != nil {
		t.Fatalf("falha ao serializar .torrent de teste: %v", err)
	}
	path := filepath.Join(t.TempDir(), "teste.torrent")
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("falha ao gravar .torrent de teste: %v", err)
	}
	return path
}

func TestSourceKindOfClassificaMagnetEArquivo(t *testing.T) {
	cases := []struct {
		source string
		want   string
	}{
		{source: "magnet:?xt=urn:btih:abc", want: "magnet"},
		{source: "MAGNET:?xt=urn:btih:abc", want: "magnet"},
		{source: "/tmp/arquivo.torrent", want: "file"},
		{source: "", want: "file"},
	}
	for _, tc := range cases {
		if got := sourceKindOf(tc.source); got != tc.want {
			t.Errorf("sourceKindOf(%q) = %q, esperava %q", tc.source, got, tc.want)
		}
	}
}

func TestSpecFromSourceArquivo(t *testing.T) {
	path := writeTestTorrent(t)
	spec, err := specFromSource(path, "file")
	if err != nil {
		t.Fatalf("specFromSource devolveu erro para torrent válido: %v", err)
	}
	if spec == nil || len(spec.InfoBytes) == 0 || spec.InfoHash.HexString() == "" {
		t.Fatalf("spec veio incompleto: %+v", spec)
	}

	ausente := filepath.Join(t.TempDir(), "nao-existe.torrent")
	_, err = specFromSource(ausente, "file")
	if err == nil {
		t.Fatal("esperava erro para arquivo .torrent ausente")
	}
	if !strings.HasPrefix(err.Error(), "falha ao ler arquivo .torrent: ") {
		t.Fatalf("mensagem veio %q, esperava prefixo de erro de leitura", err.Error())
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("erro %v deveria embrulhar os.ErrNotExist", err)
	}
}

func TestSpecFromSourceMagnet(t *testing.T) {
	uri := "magnet:?xt=urn:btih:" + strings.Repeat("ab", 20)
	spec, err := specFromSource(uri, "magnet")
	if err != nil {
		t.Fatalf("specFromSource(magnet) devolveu erro: %v", err)
	}
	if spec == nil || spec.InfoHash.HexString() != strings.Repeat("ab", 20) {
		t.Fatalf("spec veio %+v, esperava info hash de %s", spec, strings.Repeat("ab", 20))
	}
}

func TestSetTorSocksPortEtorPort(t *testing.T) {
	e := &Engine{}
	if got := e.torPort(); got != 0 {
		t.Fatalf("porta inicial veio %d, esperava 0", got)
	}
	e.SetTorSocksPort(9050)
	if got := e.torPort(); got != 9050 {
		t.Fatalf("porta veio %d, esperava 9050", got)
	}
	e.SetTorSocksPort(9050)
	e.SetTorSocksPort(-1)
	if got := e.torPort(); got != -1 {
		t.Fatalf("porta veio %d, esperava -1", got)
	}
}

func TestClientForTorSemTorAtivoNaoCriaClientDireto(t *testing.T) {
	e := &Engine{}
	cl, err := e.clientFor(true)
	if cl != nil {
		t.Fatalf("client veio %v, esperava nil", cl)
	}
	if err == nil || err.Error() != "tor_required: Tor não está ativo (ligue o Tor na barra superior)" {
		t.Fatalf("erro veio %v, esperava mensagem de Tor inativo", err)
	}
	if e.direct != nil || e.tor != nil {
		t.Fatalf("clients não deveriam existir: direct=%v tor=%v", e.direct, e.tor)
	}
}

func TestDestStorageCriaPasta(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "destino", "torrent")
	st, err := (&Engine{}).destStorage(dir)
	if err != nil {
		t.Fatalf("destStorage devolveu erro: %v", err)
	}
	if st == nil {
		t.Fatal("destStorage devolveu storage nil")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("pasta de destino não foi criada: info=%v err=%v", info, err)
	}
}

func TestStartTorrentComTorExigidoSemTorAtivo(t *testing.T) {
	path := writeTestTorrent(t)
	destDir := filepath.Join(t.TempDir(), "destino")
	e := &Engine{managed: map[string]*record{}}
	_, err := e.startTorrent("id-tor", path, destDir, true, false, nil)
	if err == nil || err.Error() != "tor_required: Tor não está ativo (ligue o Tor na barra superior)" {
		t.Fatalf("erro veio %v, esperava kill switch do Tor", err)
	}
	if e.direct != nil || e.tor != nil {
		t.Fatalf("startTorrent não pode abrir client direto nem Tor sem porta: direct=%v tor=%v", e.direct, e.tor)
	}
}

func TestStartTorrentFonteInvalidaFalhaAntesDoDestino(t *testing.T) {
	destDir := filepath.Join(t.TempDir(), "nao-criar")
	e := &Engine{managed: map[string]*record{}}
	_, err := e.startTorrent("id", filepath.Join(t.TempDir(), "sumiu.torrent"), destDir, false, false, nil)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("erro veio %v, esperava os.ErrNotExist", err)
	}
	if _, statErr := os.Stat(destDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("destino não deveria ser criado antes da leitura do torrent: %v", statErr)
	}
}

// Com a pasta de controle configurada, o banco .torrent.db nasce ali e a pasta de
// downloads do usuário fica limpa.
func TestDestStorageNaoSujaAPastaDeDownloads(t *testing.T) {
	base := t.TempDir()
	e := &Engine{}
	e.SetPieceCompletionDir(filepath.Join(base, "dados", "torrent"))
	downloads := filepath.Join(base, "downloads")

	if _, err := e.destStorage(downloads); err != nil {
		t.Fatalf("destStorage devolveu erro: %v", err)
	}

	if _, err := os.Stat(filepath.Join(downloads, ".torrent.db")); err == nil {
		t.Fatal(".torrent.db apareceu na pasta de downloads; devia ficar na pasta de dados")
	}
	if _, err := os.Stat(filepath.Join(base, "dados", "torrent", ".torrent.db")); err != nil {
		t.Fatalf(".torrent.db devia existir na pasta de dados: %v", err)
	}
}

// Dois torrents em pastas diferentes compartilham o MESMO banco de controle.
func TestDestStorageCompartilhaOControleEntreTorrents(t *testing.T) {
	base := t.TempDir()
	e := &Engine{}
	e.SetPieceCompletionDir(filepath.Join(base, "dados"))
	for _, name := range []string{"a", "b"} {
		if _, err := e.destStorage(filepath.Join(base, name)); err != nil {
			t.Fatalf("destStorage %s: %v", name, err)
		}
	}
	if e.completion == nil {
		t.Fatal("o controle compartilhado devia ter sido aberto")
	}
}
