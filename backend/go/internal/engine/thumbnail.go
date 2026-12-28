package engine

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"time"
)

// maxThumbnailBytes é o maior tamanho de miniatura que vale guardar no banco.
const maxThumbnailBytes = 3_000_000

// cacheThumbnail baixa a miniatura do download e a guarda no próprio item como data URL (base64),
// para a lista mostrá-la mesmo sem rede e depois de reabrir o app. Falha é silenciosa: miniatura é
// enfeite, e o item continua baixando. Roda numa goroutine por download; termina em até 20 s.
func (s *Service) cacheThumbnail(id, thumbnailURL string) {
	if strings.TrimSpace(thumbnailURL) == "" {
		return
	}
	if current, found := s.Item(id); !found || current.ThumbnailData != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, thumbnailURL, nil)
	if err != nil {
		return
	}
	request.Header.Set("User-Agent", "gDownloader")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 {
		return
	}
	kind := response.Header.Get("Content-Type")
	if !strings.HasPrefix(kind, "image/") {
		kind = "image/jpeg"
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxThumbnailBytes+1))
	if err != nil || len(body) == 0 || len(body) > maxThumbnailBytes {
		return
	}
	data := "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(body)
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return
	}
	item.ThumbnailData = &data
	snapshot := *item
	s.mu.Unlock()
	_ = Save(context.Background(), s.db, snapshot)
}
