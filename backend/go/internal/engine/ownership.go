package engine

import (
	"net/http"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/providers/sites"
)

// SetProviders define quais providers o motor Go assume. Os nomes são os da
// coluna `provider` do banco (ex.: "PixelDrain"). A lista começa vazia: com
// ela vazia o motor não recebe nenhum download e o Rust continua dono de
// tudo. Um host só entra aqui depois de baixar tão bem quanto o Rust.
func (s *Service) SetProviders(names []string) {
	owned := make(map[string]bool, len(names))
	for _, name := range names {
		owned[name] = true
	}
	s.mu.Lock()
	s.owned = owned
	s.mu.Unlock()
}

// OwnsURL diz se um link novo deve ser baixado por este motor.
// O nome vem de DetectProviderName, que só devolve "Direct HTTP" para URLs
// http/https sem host conhecido. Texto solto ou ftp:// (que o /detect também
// recusa) NÃO são do motor: vão ao Rust, que responde HTTP 400.
func (s *Service) OwnsURL(rawURL string) bool {
	name := sites.DetectProviderName(rawURL)
	if name == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.owned[name]
}

// Has diz se o download com este id está na fila do motor.
func (s *Service) Has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, found := s.items[id]
	return found
}

// Handler devolve as rotas /downloads do motor prontas para uso.
// A porta de entrada chama este handler só para downloads que são do motor.
func (s *Service) Handler() http.Handler {
	router := mux.NewRouter()
	Register(router, s)
	return router
}
