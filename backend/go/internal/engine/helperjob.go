package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gdownloader-go/internal/providers/sites"
)

// helperJobPlan marca um download que o helper do Electron faz sozinho (AkiraBox, Katfile): o motor
// só conduz o job (ver sites/helperjob.go). Só vale para arquivo único.
type helperJobPlan struct {
	job       sites.HelperJob
	sourceURL string
}

// pollInterval é de quanto em quanto tempo o motor pergunta ao helper como vai o job.
const pollInterval = 500 * time.Millisecond

// transferHelperJob inicia o job no helper e acompanha até o fim. Pausa e cancelamento (o
// contexto) mandam o helper parar, senão ele seguiria baixando e segurando a janela
// compartilhada. O helper grava o arquivo no destino; o motor mostra o progresso e, no fim, grava o
// tamanho real (a página anunciava um tamanho arredondado).
func (s *Service) transferHelperJob(ctx context.Context, snapshot Item, plan *helperJobPlan) (uint64, error) {
	if err := os.MkdirAll(filepath.Dir(snapshot.DestPath), 0o755); err != nil {
		return snapshot.BytesDownloaded, fmt.Errorf("criar a pasta do download: %w", err)
	}
	jobID, err := plan.job.Start(ctx, plan.sourceURL, snapshot.DestPath)
	if err != nil {
		return snapshot.BytesDownloaded, s.stopHelperJob(ctx, plan, snapshot, err)
	}
	started := time.Now()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			plan.job.Cancel(snapshot.DestPath)
			return snapshot.BytesDownloaded, ctx.Err()
		case <-ticker.C:
		}
		status, err := plan.job.Status(ctx, jobID)
		if err != nil {
			return snapshot.BytesDownloaded, s.stopHelperJob(ctx, plan, snapshot, err)
		}
		done, size, err := s.applyHelperStatus(snapshot, plan.job.Label, status, started)
		if done {
			return size, err
		}
	}
}

// stopHelperJob trata uma falha ao falar com o helper: se foi o contexto cancelado, avisa o
// helper; devolve o erro original.
func (s *Service) stopHelperJob(ctx context.Context, plan *helperJobPlan, snapshot Item, err error) error {
	if ctx.Err() != nil {
		plan.job.Cancel(snapshot.DestPath)
		return ctx.Err()
	}
	return err
}

// applyHelperStatus aplica um retrato do job ao item. done diz se o job terminou (com sucesso ou erro).
func (s *Service) applyHelperStatus(snapshot Item, label string, status sites.HelperJobStatus, started time.Time) (done bool, size uint64, err error) {
	total := status.TotalBytes
	if total == 0 {
		total = snapshot.Size
	}
	switch status.Status {
	case "solving_captcha":
		s.markSolving(snapshot.ID, solvingText(status))
	case "pending", "downloading":
		s.clearSolving(snapshot.ID)
		s.report(snapshot.ID, status.BytesDownloaded, total, started, 0)
	case "complete":
		size = max(status.BytesDownloaded, status.TotalBytes)
		s.settleSize(snapshot.ID, size)
		return true, size, nil
	case "cancelled":
		return true, 0, fmt.Errorf("O navegador integrado do %s cancelou este download.", label)
	case "error":
		message := fmt.Sprintf("O helper local do %s falhou.", label)
		if status.Error != nil && *status.Error != "" {
			message = *status.Error
		}
		return true, 0, fmt.Errorf("%s", message)
	default:
		return true, 0, fmt.Errorf("Status inesperado do helper do %s: %s", label, status.Status)
	}
	return false, 0, nil
}

// solvingText é o que o helper está fazendo enquanto resolve o captcha ("Resolvendo captcha com X...").
func solvingText(status sites.HelperJobStatus) string {
	for _, text := range []*string{status.SolvingStage, status.SolvingSolver} {
		if text != nil && *text != "" {
			return *text
		}
	}
	return "Resolvendo captcha..."
}

// markSolving põe o item em "waiting_captcha" com o que o solver está fazendo, só avisando a
// interface quando o texto muda (o helper repete o mesmo retrato a cada meio segundo).
func (s *Service) markSolving(id, text string) {
	s.mu.Lock()
	current := s.items[id]
	if current == nil || (current.Status == "waiting_captcha" && current.Error != nil && *current.Error == text) {
		s.mu.Unlock()
		return
	}
	kind := "captcha"
	current.Status, current.Error, current.ErrorKind = "waiting_captcha", &text, &kind
	current.SpeedBps, current.EtaSecs = 0, 0
	snapshot := *current
	s.mu.Unlock()
	_ = Save(context.Background(), s.db, snapshot)
	s.publish(newStatusChanged(id, "waiting_captcha", &text, nil))
}

// clearSolving devolve o item a "downloading" quando o captcha foi resolvido e o download começou.
func (s *Service) clearSolving(id string) {
	s.mu.Lock()
	current := s.items[id]
	if current == nil || current.Status != "waiting_captcha" {
		s.mu.Unlock()
		return
	}
	current.Status, current.Error, current.ErrorKind = "downloading", nil, nil
	snapshot := *current
	s.mu.Unlock()
	_ = Save(context.Background(), s.db, snapshot)
	s.publish(newStatus(id, "downloading"))
}

// settleSize grava o tamanho real do que foi baixado (o do plano podia ser uma estimativa) e põe
// o progresso em 100%.
func (s *Service) settleSize(id string, size uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.items[id]
	if current == nil || size == 0 {
		return
	}
	current.Size, current.BytesDownloaded = size, size
}
