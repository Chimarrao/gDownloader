package engine

import (
	"net/url"
	"path/filepath"

	"gdownloader-go/internal/tools/ws"
)

// publish entrega o evento ao consumidor interno da fila sem bloquear quando
// o buffer está cheio e espelha no hub global /ws, que pode estar ausente nos
// testes; é o mesmo payload enviado ao Rust.
func (s *Service) publish(event Event) {
	select {
	case s.events <- event:
	default:
	}
	// O hub é global. Sem a fila registrada no main, o processo em execução
	// não emite estes eventos.
	ws.Broadcast(event)
}

// filenameFromRequest usa o nome explícito do pedido; sem ele, pega o último
// segmento do caminho da URL e cai em "arquivo" quando a URL é inválida ou o
// caminho não tem nome útil.
func filenameFromRequest(req AddRequest) string {
	if req.Filename != nil && *req.Filename != "" {
		return *req.Filename
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		return "arquivo"
	}
	base := filepath.Base(parsed.Path)
	if base == "." || base == "/" || base == "" {
		return "arquivo"
	}
	return base
}
