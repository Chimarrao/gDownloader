package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/proxy"
)

// SetTorPort guarda a porta SOCKS que o usuário já abriu. Zero apaga a porta.
// Este método não inicia o processo do Tor.
func (s *Service) SetTorPort(port uint16) {
	s.mu.Lock()
	s.torPort = port
	s.mu.Unlock()
	if port == 0 {
		s.stopTorlessDownloads()
	}
	s.schedule()
}

// prepareClient escolhe a conexão do download. Sem rota, o retorno nil
// significa conexão direta. Tor obrigatório sem porta devolve erro e não baixa.
func (s *Service) prepareClient(item *Item) (*http.Client, error) {
	s.mu.Lock()
	current := s.items[item.ID]
	if current == nil {
		current = item
	}
	route := s.routeForLocked(current)
	fresh := route != nil && (current.NetworkRoute == nil || current.NetworkRoute.ProxyUsername == nil ||
		*current.NetworkRoute.ProxyUsername != *route.ProxyUsername)
	stale := route == nil && current.NetworkRoute != nil
	if route != nil {
		current.NetworkRoute = route
	} else {
		current.NetworkRoute = nil
	}
	snapshot := *current
	up := s.torUpLocked()
	s.mu.Unlock()
	if snapshot.TorRequired && !up {
		return nil, fmt.Errorf("Aguardando Tor (kill switch ativo para este download)")
	}
	if route == nil {
		if stale {
			// A rota Tor antiga sobrou de quando o Tor estava ligado: limpa, senão a lista continua
			// mostrando "Tor isolado" com um IP velho embora a conexão já seja direta.
			_ = Save(context.Background(), s.db, snapshot)
		}
		return nil, nil
	}
	if err := Save(context.Background(), s.db, snapshot); err != nil {
		return nil, err
	}
	if fresh {
		s.record(snapshot.ID, "network", "Circuito Tor novo aberto para este download")
	}
	if route.ExitIP == nil {
		go s.refreshTorExit(snapshot.ID, *route)
	}
	return socksClient(route)
}

// SetGlobalTor liga ou desliga o modo "tudo via Tor" (o botão Tor do app). host e porta são os do
// Tor que o app abriu; vazios/zero valem 127.0.0.1:9150, como no Rust. Não inicia o Tor. Só os
// downloads que começam depois passam a usar a rota; os que já baixam seguem como estavam.
func (s *Service) SetGlobalTor(enabled bool, host string, port uint16) {
	s.mu.Lock()
	s.globalTor, s.globalTorHost, s.globalTorPort = enabled, host, port
	s.mu.Unlock()
	if !enabled {
		s.stopTorlessDownloads()
	}
	s.schedule()
}

// torUpLocked diz se há Tor para usar: a porta isolada que o app informou ou o modo global ligado.
// Roda com s.mu preso.
func (s *Service) torUpLocked() bool {
	return s.torPort != 0 || s.globalTor
}

// torAddressLocked devolve onde está o SOCKS do Tor: a porta isolada informada pelo app (em
// 127.0.0.1) ou, no modo global, o host e a porta das configurações (padrão 127.0.0.1:9150). Porta 0
// quando não há Tor. Roda com s.mu preso.
func (s *Service) torAddressLocked() (string, uint16) {
	host := strings.TrimSpace(s.globalTorHost)
	if host == "" {
		host = "127.0.0.1"
	}
	if s.torPort != 0 {
		return host, s.torPort
	}
	if !s.globalTor {
		return host, 0
	}
	if s.globalTorPort != 0 {
		return host, s.globalTorPort
	}
	return host, 9150
}

// routeForLocked devolve a rota Tor deste download, ou nil para ir direto. O download que já tem
// circuito o mantém (é assim que a troca de circuito de tor_retry.go vale); sem circuito, reaproveita
// o de outro download ativo do mesmo provider que não esteja limitado (mesma credencial = mesmo
// circuito) ou abre um novo, com usuário e senha SOCKS próprios (IsolateSOCKSAuth).
// auto_tor_on_limit só usa Tor depois de um rate limit, e só se há Tor. Roda com s.mu preso.
func (s *Service) routeForLocked(item *Item) *NetworkRoute {
	host, port := s.torAddressLocked()
	if port == 0 || item == nil {
		return nil
	}
	own := item.NetworkRoute
	hasOwn := own != nil && own.Mode == "tor" && own.ProxyUsername != nil
	want := s.globalTor || item.TorRequired || (item.AutoTorOnLimit && item.Status == "rate_limited")
	if hasOwn && (item.TorRequired || item.AutoTorOnLimit) {
		want = true
	}
	if !want {
		return nil
	}
	if hasOwn {
		kept := *own
		kept.ProxyHost, kept.ProxyPort = host, port
		return &kept
	}
	for _, other := range s.items {
		if other.ID == item.ID || other.Provider != item.Provider || other.Status == "rate_limited" {
			continue
		}
		if other.NetworkRoute != nil && other.NetworkRoute.Mode == "tor" && other.NetworkRoute.ProxyUsername != nil {
			shared := *other.NetworkRoute
			shared.ProxyHost, shared.ProxyPort = host, port
			return &shared
		}
	}
	return newTorRoute(item.ID, host, port, 0)
}

// newTorRoute abre um circuito Tor novo: o usuário gdl-<id>-<n> e uma senha aleatória fazem o Tor
// isolar a conexão (n sobe a cada troca de circuito).
func newTorRoute(id, host string, port uint16, circuitChanges uint32) *NetworkRoute {
	user := "gdl-" + shortID(id) + "-" + strconv.FormatUint(uint64(circuitChanges), 10)
	pass := randomSecret()
	checked := nowUnix()
	return &NetworkRoute{
		Mode: "tor", Isolated: true, ProxyHost: host, ProxyPort: port,
		ProxyUsername: &user, ProxyPassword: &pass, CircuitChanges: circuitChanges, LastCheckedAt: &checked,
	}
}

// clientForChild devolve o cliente de um arquivo de pasta. Com o Tor, cada arquivo usa credenciais
// SOCKS próprias (<usuário do download>-f<índice>), e o Tor abre um circuito, e um IP de saída, para
// cada um: uma pasta grande não bate o limite do host sempre pelo mesmo IP. Sem Tor, é o mesmo cliente.
func (s *Service) clientForChild(id string, base *http.Client, index int) *http.Client {
	s.mu.Lock()
	item := s.items[id]
	var route NetworkRoute
	isTor := item != nil && item.NetworkRoute != nil && item.NetworkRoute.Mode == "tor" && item.NetworkRoute.ProxyUsername != nil
	if isTor {
		route = *item.NetworkRoute
	}
	s.mu.Unlock()
	if !isTor {
		return base
	}
	user := perFileSocksUser(*route.ProxyUsername, index)
	pass := randomSecret()
	route.ProxyUsername, route.ProxyPassword = &user, &pass
	if client, err := socksClient(&route); err == nil {
		return client
	}
	return base
}

// perFileSocksUser acrescenta o índice do arquivo ao usuário SOCKS do download ("gdl-ab12-0-f3").
func perFileSocksUser(base string, index int) string {
	return base + "-f" + strconv.Itoa(index)
}

// socksClient monta um cliente HTTP que disca pelo SOCKS5 da rota usando
// usuário e senha quando presentes; exige suporte a contexto para que pausas e
// cancelamentos derrubem a conexão em andamento.
func socksClient(route *NetworkRoute) (*http.Client, error) {
	auth := &proxy.Auth{}
	if route.ProxyUsername != nil {
		auth.User = *route.ProxyUsername
	}
	if route.ProxyPassword != nil {
		auth.Password = *route.ProxyPassword
	}
	dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("%s:%d", route.ProxyHost, route.ProxyPort), auth, proxy.Direct)
	if err != nil {
		return nil, fmt.Errorf("montar SOCKS: %w", err)
	}
	contextDialer, ok := dialer.(proxy.ContextDialer)
	if !ok {
		return nil, fmt.Errorf("o SOCKS não aceita cancelamento")
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return contextDialer.DialContext(ctx, network, addr)
		},
	}
	return &http.Client{Transport: transport}, nil
}

// proxyURLFor devolve o proxy SOCKS (socks5://usuario:senha@host:porta) da rota Tor do download, ou
// "" se ele vai direto. É o que os helpers de navegador recebem para navegar pelo mesmo circuito.
func (s *Service) proxyURLFor(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.items[id]
	if item == nil || item.NetworkRoute == nil || item.NetworkRoute.Mode != "tor" {
		return ""
	}
	route := item.NetworkRoute
	address := net.JoinHostPort(route.ProxyHost, strconv.Itoa(int(route.ProxyPort)))
	if route.ProxyUsername == nil || *route.ProxyUsername == "" {
		return "socks5://" + address
	}
	password := ""
	if route.ProxyPassword != nil {
		password = *route.ProxyPassword
	}
	return "socks5://" + url.UserPassword(*route.ProxyUsername, password).String() + "@" + address
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func randomSecret() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return "gdl"
	}
	return hex.EncodeToString(buf)
}

// GlobalTor diz se o modo "tudo via Tor" está ligado.
func (s *Service) GlobalTor() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.globalTor
}
