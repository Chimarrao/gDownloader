package engine

import (
	"net/url"
	"path/filepath"

	"gdownloader-go/internal/ws"
)

func (s *Service) publish(event Event) {
	select {
	case s.events <- event:
	default:
	}
	// O hub é global. Sem a fila registrada no main, o processo em execução
	// não emite estes eventos.
	ws.Broadcast(event)
}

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
