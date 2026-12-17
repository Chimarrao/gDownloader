package engine

import (
	"context"
	"math"
	"net/http"
	"time"
)

// Retry retoma o parcial. Item corrompido recomeça do zero, porque os bytes não servem.
func (s *Service) Retry(id string) error {
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fail(http.StatusNotFound, "Download não encontrado")
	}
	corrupted := item.Status == "corrupted"
	s.mu.Unlock()
	if corrupted {
		return s.restart(id, true, true)
	}
	return s.restart(id, false, false)
}

// Restart apaga o arquivo parcial e baixa de novo.
func (s *Service) Restart(id string) error {
	return s.restart(id, true, true)
}

// Force pede para este item começar agora, na frente da fila.
// Continua recusando quando o Tor é obrigatório e ninguém ligou o Tor.
func (s *Service) Force(id string) error {
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fail(http.StatusNotFound, "Download não encontrado")
	}
	if item.Status == "downloading" || item.Status == "verifying" {
		s.mu.Unlock()
		return fail(http.StatusConflict, "O download já está em andamento")
	}
	message := "Forçado pelo usuário"
	item.Status = "pending"
	item.Priority = math.MaxInt32
	item.Error = &message
	item.SpeedBps = 0
	item.EtaSecs = 0
	s.bypass[id] = true
	snapshot := *item
	s.mu.Unlock()
	if err := Save(context.Background(), s.db, snapshot); err != nil {
		return err
	}
	s.record(id, "forced", message)
	s.publish(newStatus(id, "pending"))
	go s.run(id)
	return nil
}

// SetPriority grava a prioridade e pede para a fila reescolher quem começa.
func (s *Service) SetPriority(id string, priority int32) error {
	if err := s.update(id, func(item *Item) {
		item.Priority = priority
	}, "priority", "Prioridade alterada"); err != nil {
		return err
	}
	s.schedule()
	return nil
}

// SetSpeedLimit grava o teto em KiB/s. O valor 0 tira o teto individual.
// A transferência HTTP desta fila ainda não aplica o número ao vivo.
func (s *Service) SetSpeedLimit(id string, kib uint64) error {
	return s.update(id, func(item *Item) {
		item.SpeedLimitKib = kib
	}, "speed_limit", "Limite individual alterado")
}

// SetParallelParts grava a contagem. Se o item está baixando, pausa e
// retoma para a próxima tentativa ler o valor novo.
func (s *Service) SetParallelParts(id string, parts uint32) error {
	if parts < 1 {
		parts = 1
	}
	var active bool
	err := s.update(id, func(item *Item) {
		item.ParallelParts = parts
		active = item.Status == "downloading" || item.Status == "verifying"
	}, "parallel_parts", "Partes paralelas alteradas")
	if err != nil || !active {
		return err
	}
	if err := s.Pause(id); err != nil {
		return err
	}
	s.waitIdle(id)
	return s.Resume(id)
}

// TogglePin inverte o alfinete. O texto de "não encontrado" fica em inglês
// porque a rota Rust responde "Download not found".
func (s *Service) TogglePin(id string) error {
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fail(http.StatusNotFound, "Download not found")
	}
	item.Pinned = !item.Pinned
	snapshot := *item
	s.mu.Unlock()
	return Save(context.Background(), s.db, snapshot)
}

// SetAutoTor grava a intenção de usar Tor quando o host limitar.
// Não abre circuito e não inicia o processo do Tor.
func (s *Service) SetAutoTor(id string, enabled bool) error {
	message := "Tor ao atingir limite: desativado para este download"
	if enabled {
		message = "Tor ao atingir limite: ativado para este download"
	}
	return s.update(id, func(item *Item) {
		item.AutoTorOnLimit = enabled
	}, "network", message)
}

// SetTorRequired liga ou desliga o kill switch de um item que já existe.
// Ligado, sem Tor no ar, o download não sai. Desligado, a fila pode seguir.
func (s *Service) SetTorRequired(id string, enabled bool) error {
	var downloading bool
	err := s.update(id, func(item *Item) {
		item.TorRequired = enabled
		downloading = item.Status == "downloading"
	}, "network", torRequiredMessage(enabled))
	if err != nil {
		return err
	}
	if enabled && downloading {
		if err := s.Pause(id); err != nil {
			return err
		}
		s.waitIdle(id)
		return s.Resume(id)
	}
	s.schedule()
	return nil
}

func torRequiredMessage(enabled bool) string {
	if enabled {
		return "Tor obrigatório: ativado para este download (kill switch)"
	}
	return "Tor obrigatório: desativado para este download"
}

// restart reabre um download encerrado ou pausado para a fila. Recusa item em
// andamento com 409; quando pedido, apaga o final e artefatos temporários e
// zera os bytes, senão mantém o parcial para retomar. Limpa erro, contagem de
// tentativas e conclusão antes de gravar e acordar o agendador.
func (s *Service) restart(id string, deleteExisting, resetProgress bool) error {
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fail(http.StatusNotFound, "Download não encontrado")
	}
	if item.Status == "downloading" || item.Status == "verifying" {
		s.mu.Unlock()
		return fail(http.StatusConflict, "O download já está em andamento")
	}
	dest := item.DestPath
	item.Status = "pending"
	item.SpeedBps = 0
	item.EtaSecs = 0
	item.Error = nil
	item.ErrorKind = nil
	item.RetryCount = 0
	item.CompletedAt = nil
	if resetProgress {
		item.BytesDownloaded = 0
		item.StartedAt = nil
		item.LastProgressAt = nil
	}
	snapshot := *item
	s.mu.Unlock()
	if deleteExisting {
		removeFinalFile(dest)
		cleanupTempArtifacts(dest)
	}
	kind := "resumed"
	message := "Retomado/reagendado pelo usuário"
	if deleteExisting {
		kind = "restarted"
		message = "Reiniciado do zero"
	}
	if err := s.persist(id, snapshot, "pending", kind, message); err != nil {
		return err
	}
	s.schedule()
	return nil
}

// update aplica uma alteração no item sob o mutex, tira um snapshot e grava
// com persist, que registra o evento, publica o estado e mantém a linha em dia.
func (s *Service) update(id string, change func(*Item), kind, message string) error {
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fail(http.StatusNotFound, "Download não encontrado")
	}
	change(item)
	snapshot := *item
	s.mu.Unlock()
	return s.persist(id, snapshot, snapshot.Status, kind, message)
}

// take valida com allow e só então remove o item da memória, devolvendo o
// destino para quem chama limpar arquivos depois de soltar o mutex.
func (s *Service) take(id string, allow func(*Item) error) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.items[id]
	if item == nil {
		return "", fail(http.StatusNotFound, "Download não encontrado")
	}
	if err := allow(item); err != nil {
		return "", err
	}
	dest := item.DestPath
	delete(s.items, id)
	return dest, nil
}

// persist salva o snapshot no SQLite e, na sequência, registra o evento e
// publica o status; falha na gravação interrompe antes dos efeitos colaterais.
func (s *Service) persist(id string, item Item, status, kind, message string) error {
	if err := Save(context.Background(), s.db, item); err != nil {
		return err
	}
	s.record(id, kind, message)
	s.publish(newStatus(id, status))
	return nil
}

func (s *Service) record(id, kind, message string) {
	_ = insertEvent(context.Background(), s.db, id, kind, message)
}

// waitIdle espera até 3s a goroutine de run soltar a marca de running depois
// de uma pausa, para retomar sem sobrepor duas tentativas do mesmo item.
func (s *Service) waitIdle(id string) {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		_, running := s.running[id]
		s.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// seed coloca na memória um item restaurado do banco, completando status
// pendente e data de criação quando a linha antiga não os trazia, e persiste.
func (s *Service) seed(item Item) {
	if item.Status == "" {
		item.Status = "pending"
	}
	if item.CreatedAt == 0 {
		item.CreatedAt = nowUnix()
	}
	stored := item
	s.mu.Lock()
	s.items[item.ID] = &stored
	s.mu.Unlock()
	_ = Save(context.Background(), s.db, stored)
}
