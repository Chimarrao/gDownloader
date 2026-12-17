// Package torrentengine implementa o suporte a torrents do gDownloader inteiramente em
// Go, usando github.com/anacrolix/torrent (client BitTorrent puro-Go, sem depender de
// nenhum cliente de torrent externo instalado na máquina do usuário).
//
// Kill switch por-torrent: quando TorRequired=true, o torrent SÓ roda em um
// *torrent.Client dedicado cujo único dialer de peers é um SOCKS5 (Tor) — não há
// dialer direto configurado nesse client, então uma conexão de peer nunca escapa
// do circuito Tor. Limitação conhecida (documentada para o usuário): DHT e trackers
// UDP não passam por SOCKS5 (Tor é TCP-only), então no modo Tor o DHT fica
// desligado e só trackers HTTP(S) são usados — trackers UDP eventualmente
// presentes na lista do torrent simplesmente falham em vez de vazar IP by-design,
// mas o dialer de UDP tracker desta lib não é roteável por SOCKS5 nesta versão.
package torrentengine
