package engine

import "context"

// Restore recarrega do SQLite a fila dos providers que o motor assumiu.
// Roda uma vez na partida. O Rust ignora esses mesmos providers ao iniciar
// (GDL_ENGINE_PROVIDERS), então sem este passo os downloads deles sumiriam
// da lista a cada reinício.
//
// Um download que estava baixando quando o app fechou volta como pendente,
// para o agendador retomá-lo a partir dos bytes já gravados.
func (s *Service) Restore(ctx context.Context) error {
	names := s.ownedNames()
	if len(names) == 0 {
		return nil
	}
	items, err := loadItems(ctx, s.db, names)
	if err != nil {
		return err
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

// ownedNames copia sob o mutex os nomes dos providers assumidos por este motor
// para filtrar a consulta de restauração sem manter o lock durante o SQLite.
func (s *Service) ownedNames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.owned))
	for name := range s.owned {
		names = append(names, name)
	}
	return names
}
