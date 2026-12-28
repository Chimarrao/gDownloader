package engine

import "context"

// Restore recarrega do SQLite toda a fila na partida e a normaliza para o agendador retomar:
// um download que estava baixando quando o app fechou volta como pendente (os bytes gravados ficam),
// a espera de um limite que já passou é desfeita, a velocidade zera e os temporários de quem terminou
// em falha são apagados. Roda uma vez, antes de atender requisições.
func (s *Service) Restore(ctx context.Context) error {
	items, err := loadItems(ctx, s.db)
	if err != nil {
		return err
	}
	now := nowUnix()
	for index := range items {
		if cleanup := normalizeRestored(&items[index], now); cleanup {
			cleanupTempArtifacts(items[index].DestPath)
		}
	}
	s.mu.Lock()
	for _, item := range items {
		stored := item
		s.items[stored.ID] = &stored
	}
	s.mu.Unlock()
	s.schedule()
	return nil
}

// normalizeRestored acerta um download recém-lido do banco para a fila nova. Devolve true quando os
// temporários dele (.part, .parts, .merging) são órfãos e podem ser apagados: o download terminou em
// falha e não vai retomar.
func normalizeRestored(item *Item, now uint64) bool {
	item.SpeedBps, item.EtaSecs = 0, 0
	if item.Status == "downloading" || item.Status == "verifying" {
		item.Status = "pending"
		item.Error, item.RetryAt = nil, nil
	}
	for index := range item.Children {
		child := &item.Children[index]
		child.SpeedBps, child.EtaSecs = new(uint64), new(uint64)
		if child.Status != nil && *child.Status == "downloading" {
			pending := "pending"
			child.Status = &pending
		}
	}
	if (item.Status == "pending" || item.Status == "rate_limited") && item.RetryAt != nil {
		if *item.RetryAt <= now {
			item.Status, item.RetryAt = "pending", nil
		} else {
			item.EtaSecs = *item.RetryAt - now
		}
	}
	if item.ErrorKind == nil {
		if kind := restoredErrorKind(item); kind != "" {
			item.ErrorKind = &kind
		}
	}
	return item.Status == "error" || item.Status == "corrupted" || item.Status == "cancelled"
}

// restoredErrorKind recalcula o tipo de erro de um item cujo tipo não foi gravado.
func restoredErrorKind(item *Item) string {
	switch item.Status {
	case "rate_limited":
		return "rate_limit"
	case "waiting_captcha":
		return "captcha"
	case "disk_full":
		return "disk_full"
	case "corrupted":
		return "integrity"
	}
	if item.Error == nil {
		return ""
	}
	if item.Status == "error" || item.Status == "pending" {
		return finalErrorKind(*item.Error)
	}
	return ""
}
