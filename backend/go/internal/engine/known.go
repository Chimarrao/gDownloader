package engine

import (
	"fmt"
	"strings"
)

// KnownEntry diz onde o Capturador já viu um link: na fila ("queue") ou no histórico de concluídos.
type KnownEntry struct {
	Location string `json:"location"`
	Status   string `json:"status"`
	Filename string `json:"filename"`
}

// KnownURLs responde quais dos links pedidos já estão na fila (qualquer status) ou no histórico, para
// o Capturador marcar "já baixado". Compara pela URL sem espaços e sem o fragmento (#...), mas
// devolve a chave original. A fila tem prioridade sobre o histórico.
func (s *Service) KnownURLs(urls []string) (map[string]KnownEntry, error) {
	queue := s.queueByURL()
	var pending []string
	for _, original := range urls {
		if normalized := normalizeCaptureURL(original); normalized != "" && queue[normalized] == (KnownEntry{}) {
			pending = append(pending, normalized)
		}
	}
	titles, err := s.historyTitles(pending)
	if err != nil {
		return nil, fmt.Errorf("buscar links conhecidos: %w", err)
	}
	known := map[string]KnownEntry{}
	for _, original := range urls {
		normalized := normalizeCaptureURL(original)
		if entry, found := queue[normalized]; found {
			known[original] = entry
		} else if title, found := titles[normalized]; found {
			known[original] = KnownEntry{Location: "history", Status: "Complete", Filename: title}
		}
	}
	return known, nil
}

// queueByURL indexa a fila pela URL normalizada; com URLs repetidas vale o item de menor id, para o
// resultado não variar com a ordem do mapa.
func (s *Service) queueByURL() map[string]KnownEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	chosen := map[string]string{}
	queue := map[string]KnownEntry{}
	for id, item := range s.items {
		normalized := normalizeCaptureURL(item.URL)
		if normalized == "" {
			continue
		}
		if current, exists := chosen[normalized]; exists && current < id {
			continue
		}
		chosen[normalized] = id
		queue[normalized] = KnownEntry{Location: "queue", Status: knownStatusName(item.Status), Filename: item.Filename}
	}
	return queue
}

// historyTitles busca no histórico o título de cada URL pedida (as que a fila não conhece).
func (s *Service) historyTitles(urls []string) (map[string]string, error) {
	titles := map[string]string{}
	if len(urls) == 0 {
		return titles, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(urls)), ",")
	args := make([]any, len(urls))
	for i, url := range urls {
		args[i] = url
	}
	rows, err := s.db.Query("SELECT url, title FROM download_history WHERE url IN ("+marks+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var url, title string
		if err := rows.Scan(&url, &title); err != nil {
			return nil, err
		}
		titles[normalizeCaptureURL(url)] = title
	}
	return titles, rows.Err()
}

// normalizeCaptureURL tira os espaços das pontas e o fragmento "#...": alguns sites usam o
// fragmento só para embutir um hash, e ele não muda o arquivo.
func normalizeCaptureURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if cut := strings.Index(trimmed, "#"); cut >= 0 {
		trimmed = trimmed[:cut]
	}
	return strings.TrimSpace(trimmed)
}

// knownStatusName é o nome do status como o Capturador o espera (PascalCase, o Debug do enum do
// Rust): "rate_limited" vira "RateLimited".
func knownStatusName(status string) string {
	var name strings.Builder
	for _, part := range strings.Split(status, "_") {
		if part != "" {
			name.WriteString(strings.ToUpper(part[:1]) + part[1:])
		}
	}
	return name.String()
}
