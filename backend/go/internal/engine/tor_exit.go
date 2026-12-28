package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// refreshTorExit descobre o IP de saída do circuito Tor deste download (e o país) para a lista
// mostrar "Tor isolado" com o IP real. É enfeite: qualquer falha é ignorada. Roda numa goroutine
// por rota nova e termina em até ~25 s.
func (s *Service) refreshTorExit(id string, route NetworkRoute) {
	client, err := socksClient(&route)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var check struct {
		IP    string `json:"IP"`
		IsTor bool   `json:"IsTor"`
	}
	if fetchJSON(ctx, client, "https://check.torproject.org/api/ip", &check) != nil || !check.IsTor || check.IP == "" {
		return
	}
	var geo struct {
		CountryCode string `json:"country_code"`
	}
	geoCtx, geoCancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer geoCancel()
	_ = fetchJSON(geoCtx, &http.Client{Timeout: 6 * time.Second}, "https://ipapi.co/"+check.IP+"/json/", &geo)

	s.mu.Lock()
	item := s.items[id]
	if item == nil || item.NetworkRoute == nil || item.NetworkRoute.ProxyUsername == nil || route.ProxyUsername == nil ||
		*item.NetworkRoute.ProxyUsername != *route.ProxyUsername {
		s.mu.Unlock()
		return
	}
	ip, code, checked := check.IP, geo.CountryCode, nowUnix()
	item.NetworkRoute.ExitIP, item.NetworkRoute.LastCheckedAt = &ip, &checked
	if code != "" {
		item.NetworkRoute.ExitCountryCode = &code
	}
	snapshot := *item
	s.mu.Unlock()
	_ = Save(context.Background(), s.db, snapshot)
	s.record(id, "network", fmt.Sprintf("Saída Tor validada: %s", ip))
}

// fetchJSON lê uma resposta JSON pequena.
func fetchJSON(ctx context.Context, client *http.Client, url string, into any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<16))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, into)
}
