package engine

import (
	"context"
	"net/http"
)

// httpError carrega o status que a rota devolve. A mensagem é a mesma
// que o Rust manda em {"error": "..."}.
type httpError struct {
	status int
	msg    string
}

// Error devolve a mensagem original sem alterações para o handler HTTP e o
// JSON de erro; o status HTTP fica no campo status.
func (e *httpError) Error() string { return e.msg }

func fail(status int, msg string) error {
	return &httpError{status: status, msg: msg}
}

// isOpenStatus reconhece os estados ainda em aberto na fila (pendente, baixando,
// verificando, aguardando limite ou captcha); remove e limpeza os preservam.
func isOpenStatus(status string) bool {
	switch status {
	case "pending", "downloading", "verifying", "rate_limited", "waiting_captcha":
		return true
	default:
		return false
	}
}

func keepInQueue(item Item) bool {
	if isOpenStatus(item.Status) || item.Status == "paused" {
		return true
	}
	return item.Status != "complete" && item.BytesDownloaded > 0 &&
		(item.Size == 0 || item.BytesDownloaded < item.Size)
}

// Cancel marca o item como cancelado e corta a transferência em curso.
func (s *Service) Cancel(id string) error {
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fail(http.StatusNotFound, "Download não encontrado")
	}
	cancel := s.cancels[id]
	message := "Cancelado pelo usuário"
	now := nowUnix()
	item.Status = "cancelled"
	item.SpeedBps = 0
	item.EtaSecs = 0
	item.Error = &message
	item.CompletedAt = &now
	snapshot := *item
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return s.persist(id, snapshot, "cancelled", "cancelled", message)
}

// copyOf devolve uma cópia do item (vazia se não existe).
func (s *Service) copyOf(id string) Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	if item := s.items[id]; item != nil {
		return *item
	}
	return Item{}
}

// Remove tira um item encerrado da lista e apaga temporários. O arquivo final fica.
func (s *Service) Remove(id string) error {
	removed := s.copyOf(id)
	dest, err := s.take(id, func(item *Item) error {
		if isOpenStatus(item.Status) {
			return fail(http.StatusConflict, "Só é possível remover downloads encerrados da lista")
		}
		return nil
	})
	if err != nil {
		return err
	}
	cleanupTempArtifacts(dest)
	removeYouTubeLeftovers(removed)
	s.record(id, "removed", "Removido da lista")
	return DeleteItem(context.Background(), s.db, id)
}

// RemoveWithFiles apaga o arquivo final de um item que não está baixando.
func (s *Service) RemoveWithFiles(id string) error {
	var dest string
	var folder bool
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fail(http.StatusNotFound, "Download não encontrado")
	}
	if item.Status == "downloading" || item.Status == "verifying" {
		s.mu.Unlock()
		return fail(http.StatusConflict, "Não é possível apagar arquivos físicos de um download ativo")
	}
	dest = item.DestPath
	folder = item.IsFolder
	removed := *item
	preserve := false
	for otherID, other := range s.items {
		if otherID != id && other.DestPath == dest {
			preserve = true
		}
	}
	delete(s.items, id)
	s.mu.Unlock()
	if err := deleteArtifacts(dest, folder, preserve); err != nil {
		return fail(http.StatusInternalServerError, "Falha ao apagar os arquivos físicos: "+err.Error())
	}
	cleanupTempArtifacts(dest)
	removeYouTubeLeftovers(removed)
	s.record(id, "removed_files", "Removido com arquivos físicos")
	return DeleteItem(context.Background(), s.db, id)
}

// ClearFinished tira concluídos e falhas sem progresso retomável.
func (s *Service) ClearFinished() error {
	s.mu.Lock()
	var cleared []Item
	for id, item := range s.items {
		if keepInQueue(*item) {
			continue
		}
		cleared = append(cleared, *item)
		delete(s.items, id)
	}
	s.mu.Unlock()
	for _, item := range cleared {
		cleanupTempArtifacts(item.DestPath)
		removeYouTubeLeftovers(item)
	}
	return deleteFinished(context.Background(), s.db)
}

// PauseAll trava a fila inteira de uma vez. Não liga nem desliga o Tor.
func (s *Service) PauseAll() int {
	s.mu.Lock()
	s.pausedAll = true
	var snapshots []Item
	var cancels []context.CancelFunc
	for id, item := range s.items {
		if !isOpenStatus(item.Status) {
			continue
		}
		item.Status = "paused"
		item.SpeedBps = 0
		item.EtaSecs = 0
		item.Error = nil
		snapshots = append(snapshots, *item)
		if cancel := s.cancels[id]; cancel != nil {
			cancels = append(cancels, cancel)
		}
	}
	s.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	for _, item := range snapshots {
		_ = Save(context.Background(), s.db, item)
		s.publish(newStatus(item.ID, "paused"))
	}
	return len(snapshots)
}

// ResumeAll solta a pausa global e devolve os pausados para a fila.
// O limite de ativos continua valendo: o resto fica pendente.
func (s *Service) ResumeAll() int {
	s.mu.Lock()
	s.pausedAll = false
	var snapshots []Item
	for _, item := range s.items {
		if item.Status != "paused" {
			continue
		}
		item.Status = "pending"
		item.Error = nil
		item.ErrorKind = nil
		snapshots = append(snapshots, *item)
	}
	s.mu.Unlock()
	for _, item := range snapshots {
		_ = Save(context.Background(), s.db, item)
		s.record(item.ID, "resumed", "Retomado (retomar todos)")
	}
	s.schedule()
	return len(snapshots)
}
