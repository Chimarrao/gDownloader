package torrentengine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/anacrolix/torrent"
	"github.com/anacrolix/torrent/metainfo"
	"github.com/anacrolix/torrent/storage"
	"golang.org/x/net/proxy"
)

// SetTorSocksPort espelha /config/tor-runtime do Rust — chamado pelo main do Electron
// sempre que o daemon Tor gerenciado sobe/desce. 0/negativo = Tor desligado.
func (e *Engine) SetTorSocksPort(port int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if port == e.torSocksPort {
		return
	}
	e.torSocksPort = port
	// Não recriamos o client Tor já em uso: torrents em andamento continuam com
	// o dialer antigo até serem re-adicionados, só os próximos Add() mudam.
}

func (e *Engine) torPort() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.torSocksPort
}

// clientFor roteia torrents comuns para o client direto compartilhado e os
// marcados com tor_required para o client isolado, criado sob e.mu e sujeito ao
// kill switch quando o Tor não está ativo.
func (e *Engine) clientFor(torRequired bool) (*torrent.Client, error) {
	if !torRequired {
		return e.directClient()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.torClientLocked()
}

// directClient devolve, criando na primeira chamada, o client BitTorrent
// compartilhado dos torrents sem exigência de Tor. O client semeia o que foi
// baixado e fica vivo até o fim do processo.
func (e *Engine) directClient() (*torrent.Client, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.direct != nil {
		return e.direct, nil
	}
	cfg := torrent.NewDefaultClientConfig()
	cfg.Seed = true
	cl, err := torrent.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("falha ao iniciar client de torrent: %w", err)
	}
	e.direct = cl
	return cl, nil
}

// torClientLocked devolve (criando se preciso) o client BitTorrent isolado por Tor.
// O chamador precisa segurar e.mu. Sem Tor ativo devolve erro em vez de cair para
// o client direto — esse é o kill switch que impede vazamento do IP real.
func (e *Engine) torClientLocked() (*torrent.Client, error) {
	if e.tor != nil {
		return e.tor, nil
	}
	if e.torSocksPort <= 0 {
		return nil, errors.New("tor_required: Tor não está ativo (ligue o Tor na barra superior)")
	}
	socksAddr := fmt.Sprintf("127.0.0.1:%d", e.torSocksPort)
	dialer, err := proxy.SOCKS5("tcp", socksAddr, nil, proxy.Direct)
	if err != nil {
		return nil, fmt.Errorf("falha ao configurar SOCKS5 do Tor: %w", err)
	}

	cfg := torrent.NewDefaultClientConfig()
	cfg.Seed = true
	// BitTorrent-sobre-Tor: Tor só roteia TCP. DHT e uTP (UDP) vazariam o IP real,
	// então ficam desligados neste client — só peers TCP e trackers HTTP(S), ambos
	// forçados a passar pelo dialer SOCKS5 abaixo.
	cfg.NoDHT = true
	cfg.DisableUTP = true
	cfg.DisablePEX = false
	cfg.DialForPeerConns = false // sem isso o client tentaria discar direto também
	cfg.TrackerDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return dialer.Dial("tcp", addr)
	}
	cl, err := torrent.NewClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("falha ao iniciar client de torrent (Tor): %w", err)
	}
	cl.AddDialer(torDialer{dialer})
	e.tor = cl
	return cl, nil
}

// torDialer adapta proxy.Dialer (sem contexto) ao dialer.Dialer da biblioteca,
// fazendo todo tráfego de peers do client Tor sair pelo SOCKS5 configurado.
type torDialer struct {
	d proxy.Dialer
}

// DialerNetwork informa à biblioteca que este adaptador só abre conexões TCP;
// UDP e uTP continuam desligados no client Tor.
func (td torDialer) DialerNetwork() string { return "tcp" }

// Dial abre uma conexão TCP via SOCKS5 do Tor; o contexto é ignorado porque a
// interface proxy.Dialer não o aceita, e o client da biblioteca cuida do timeout.
func (td torDialer) Dial(_ context.Context, addr string) (net.Conn, error) {
	return td.d.Dial("tcp", addr)
}

// destStorage cria destDir e devolve o storage de arquivos com PieceCompletion
// próprio, permitindo à biblioteca reconferir e retomar dados parciais já no
// disco sem baixar tudo de novo.
func destStorage(destDir string) (storage.ClientImpl, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	completion, err := storage.NewDefaultPieceCompletionForDir(destDir)
	if err != nil {
		return nil, err
	}
	return storage.NewFileWithCompletion(destDir, completion), nil
}

// sourceKindOf classifica a fonte pelo esquema magnet; qualquer outro valor é
// tratado como caminho de arquivo .torrent, que validará a leitura depois.
func sourceKindOf(source string) string {
	if strings.HasPrefix(strings.ToLower(source), "magnet:") {
		return "magnet"
	}
	return "file"
}

// specFromSource converte magnet ou .torrent em TorrentSpec; para arquivo, a
// leitura usa LoadFromFile e o erro é embrulhado com a mensagem exibida na UI.
func specFromSource(source, kind string) (*torrent.TorrentSpec, error) {
	if kind == "magnet" {
		return torrent.TorrentSpecFromMagnetUri(source)
	}
	mi, err := metainfo.LoadFromFile(source)
	if err != nil {
		return nil, fmt.Errorf("falha ao ler arquivo .torrent: %w", err)
	}
	return torrent.TorrentSpecFromMetaInfoErr(mi)
}
