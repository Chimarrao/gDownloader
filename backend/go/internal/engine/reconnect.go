package engine

import (
	"context"
	"time"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/tools/reconnect"
)

// reconnectTimeout é o máximo que uma tentativa de reconexão pode levar (comando do roteador mais a
// espera da internet voltar).
const reconnectTimeout = 3 * time.Minute

// maybeReconnect pede um IP novo (comando do roteador do usuário) quando um host limitou este IP e a
// opção "reconectar ao atingir o limite" está ligada. Só uma reconexão roda por vez; se ela dá certo,
// todo download parado por limite volta a tentar na hora, porque o IP mudou para todos.
// Roda numa goroutine e termina quando o comando e a espera acabam (no máximo reconnectTimeout).
func (s *Service) maybeReconnect() {
	settings, err := db.LoadPublicSettings(s.db)
	if err != nil || !settings.UseReconnectOnRateLimit {
		return
	}
	if !s.reconnecting.TryLock() {
		return
	}
	defer s.reconnecting.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), reconnectTimeout)
	defer cancel()
	attempt := s.reconnectFunc
	if attempt == nil {
		attempt = reconnect.AttemptLive
	}
	ok, err := attempt(ctx, reconnect.Config{
		Method: settings.ReconnectMethod, Command: settings.ReconnectCommand, RouterIP: settings.RouterIP,
	})
	if err != nil || !ok {
		return
	}
	s.wakeRateLimited()
}

// wakeRateLimited tira da espera os downloads parados por limite do host, para tentarem já.
func (s *Service) wakeRateLimited() {
	s.mu.Lock()
	var snapshots []Item
	for _, item := range s.items {
		if item.Status != "rate_limited" {
			continue
		}
		item.Status, item.RetryAt, item.Error, item.ErrorKind = "pending", nil, nil, nil
		if item.AutoTorOnLimit {
			item.RetryCount++
		}
		snapshots = append(snapshots, *item)
	}
	s.mu.Unlock()
	for _, item := range snapshots {
		_ = Save(context.Background(), s.db, item)
		s.record(item.ID, "reconnect", "Reconexão feita: tentando de novo com o IP novo")
		s.publish(newStatus(item.ID, "pending"))
	}
	s.schedule()
}
