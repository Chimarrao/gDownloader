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

	"golang.org/x/net/proxy"
)

// SetTorPort guarda a porta SOCKS que o usuário já abriu. Zero apaga a porta.
// Este método não inicia o processo do Tor.
func (s *Service) SetTorPort(port uint16) {
	s.mu.Lock()
	s.torPort = port
	s.mu.Unlock()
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
	if route != nil {
		current.NetworkRoute = route
	}
	snapshot := *current
	port := s.torPort
	s.mu.Unlock()
	if snapshot.TorRequired && port == 0 {
		return nil, fmt.Errorf("Aguardando Tor (kill switch ativo para este download)")
	}
	if route == nil {
		return nil, nil
	}
	if err := Save(context.Background(), s.db, snapshot); err != nil {
		return nil, err
	}
	return socksClient(route)
}

// routeForLocked devolve a rota Tor isolada, ou nil para ir direto.
// auto_tor_on_limit só usa Tor depois de um rate limit, e só se a porta existe.
func (s *Service) routeForLocked(item *Item) *NetworkRoute {
	port := s.torPort
	if port == 0 || item == nil {
		return nil
	}
	want := item.TorRequired || (item.AutoTorOnLimit && item.Status == "rate_limited")
	if item.NetworkRoute != nil && item.NetworkRoute.Mode == "tor" && (item.TorRequired || item.AutoTorOnLimit) {
		want = true
	}
	if !want {
		return nil
	}
	for _, other := range s.items {
		if other.ID == item.ID || other.Provider != item.Provider || other.Status == "rate_limited" {
			continue
		}
		if other.NetworkRoute != nil && other.NetworkRoute.Mode == "tor" && other.NetworkRoute.ProxyUsername != nil {
			shared := *other.NetworkRoute
			return &shared
		}
	}
	if item.NetworkRoute != nil && item.NetworkRoute.Mode == "tor" && item.NetworkRoute.ProxyUsername != nil {
		return item.NetworkRoute
	}
	user := "gdl-" + shortID(item.ID) + "-0"
	pass := randomSecret()
	return &NetworkRoute{
		Mode: "tor", Isolated: true, ProxyHost: "127.0.0.1", ProxyPort: port,
		ProxyUsername: &user, ProxyPassword: &pass,
	}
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
