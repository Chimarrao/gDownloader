package engine

import (
	"context"
	"net/http"
	"strings"
)

// SubmitCaptcha grava o token resolvido e devolve o download para a fila.
// Limpa o pedido de captcha e o retry_at. Não liga o Tor.
// Se o id não está neste motor, devolve erro: o Rust trata o dele.
func (s *Service) SubmitCaptcha(id, token string) error {
	if id == "" || token == "" {
		return fail(http.StatusBadRequest, "id e token obrigatórios")
	}
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fail(http.StatusNotFound, "Download não encontrado")
	}
	saved := token
	item.CaptchaToken = &saved
	item.Status = "pending"
	item.CaptchaType = nil
	item.CaptchaSiteKey = nil
	item.CaptchaPageURL = nil
	item.Error = nil
	item.ErrorKind = nil
	item.RetryAt = nil
	item.SpeedBps = 0
	item.EtaSecs = 0
	snapshot := *item
	s.mu.Unlock()
	if err := Save(context.Background(), s.db, snapshot); err != nil {
		return err
	}
	s.publish(newStatus(id, "pending"))
	s.schedule()
	return nil
}

// withCaptchaToken coloca o token no fragmento da URL, como o Rust faz
// antes de chamar o provider. Sem token a URL volta inteira: o #chave do
// MediaFire escolhe a subpasta, e a transferência planeja o link de novo.
// Com token, o fragmento antigo sai e entra só #captcha_token=.
func withCaptchaToken(rawURL string, token *string) string {
	if token == nil || *token == "" {
		return rawURL
	}
	page := rawURL
	if cut := strings.Index(page, "#"); cut >= 0 {
		page = page[:cut]
	}
	return page + "#captcha_token=" + *token
}
