package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Alguns sites (AkiraBox, Katfile) só liberam o arquivo para um navegador de verdade: o helper do
// Electron abre a página, passa pelo Cloudflare/captcha, clica no botão e BAIXA o arquivo ele mesmo
// no destino. O motor Go só conduz esse "job": inicia, acompanha o progresso a cada meio segundo e,
// se o usuário pausar ou cancelar, manda o helper parar. As ações têm o nome do site no prefixo
// (katfile_download_file, katfile_job_status, katfile_cancel...).

// HelperJob descreve o helper de um site: o nome (para as mensagens), a variável com a porta e as
// ações de iniciar, consultar e cancelar.
type HelperJob struct {
	Label        string
	PortEnv      string
	StartAction  string
	StatusAction string
	CancelAction string
}

// helperJobTimeout é o prazo de cada chamada ao helper (as de status são rápidas; a de iniciar
// pode esperar a janela compartilhada ficar livre).
const helperJobTimeout = 180 * time.Second

// HelperJobStatus é o retrato do job no helper. Status: pending, downloading, solving_captcha
// (SolvingStage diz o que está sendo feito), complete, cancelled ou error.
type HelperJobStatus struct {
	Status          string  `json:"status"`
	BytesDownloaded uint64  `json:"bytesDownloaded"`
	TotalBytes      uint64  `json:"totalBytes"`
	SpeedBps        uint64  `json:"speedBps"`
	EtaSecs         uint64  `json:"etaSecs"`
	Filename        *string `json:"filename"`
	Error           *string `json:"error"`
	SolvingSolver   *string `json:"solvingSolver"`
	SolvingStage    *string `json:"solvingStage"`
}

// Start pede ao helper para baixar sourceURL em destPath e devolve o id do job.
func (j HelperJob) Start(ctx context.Context, sourceURL, destPath string) (string, error) {
	reply, err := helperAction(ctx, j.Label, j.PortEnv, map[string]any{"action": j.StartAction, "url": sourceURL, "destPath": destPath}, helperJobTimeout)
	if err != nil {
		return "", err
	}
	var started struct {
		JobID string `json:"jobId"`
	}
	if json.Unmarshal(reply, &started) != nil || started.JobID == "" {
		return "", fmt.Errorf("Helper local do %s não retornou um jobId", j.Label)
	}
	return started.JobID, nil
}

// Status pergunta ao helper como vai o job: progresso, fase do captcha ou o erro que o encerrou.
func (j HelperJob) Status(ctx context.Context, jobID string) (HelperJobStatus, error) {
	reply, err := helperAction(ctx, j.Label, j.PortEnv, map[string]any{"action": j.StatusAction, "jobId": jobID}, helperJobTimeout)
	if err != nil {
		return HelperJobStatus{}, err
	}
	var status HelperJobStatus
	if err := json.Unmarshal(reply, &status); err != nil {
		return HelperJobStatus{}, fmt.Errorf("Resposta inválida do helper local do %s: %v", j.Label, err)
	}
	return status, nil
}

// Cancel manda o helper parar o job que grava em destPath. Usa contexto próprio: quem cancelou foi
// o contexto do download, que já morreu. Falha é ignorada (o helper pode nem estar mais de pé).
func (j HelperJob) Cancel(destPath string) {
	if j.CancelAction == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, _ = helperAction(ctx, j.Label, j.PortEnv, map[string]any{"action": j.CancelAction, "destPath": destPath}, 15*time.Second)
}

// AkiraboxJob é o helper do AkiraBox.
var AkiraboxJob = HelperJob{
	Label: "AkiraBox", PortEnv: "AKIRABOX_PROXY_PORT",
	StartAction: "akirabox_download_file", StatusAction: "akirabox_job_status", CancelAction: "akirabox_cancel",
}

// KatfileJob é o helper do Katfile.
var KatfileJob = HelperJob{
	Label: "Katfile", PortEnv: "KATFILE_PROXY_PORT",
	StartAction: "katfile_download_file", StatusAction: "katfile_job_status", CancelAction: "katfile_cancel",
}
