package onedriveengine

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// Job é o estado de um download de pasta do OneDrive acompanhado em
// background: guarda o progresso agregado (BytesDownloaded/TotalBytes), o
// status/erro e o progresso do arquivo atual (Current*) para a UI calcular
// velocidade/ETA/percentual por arquivo. Os campos são protegidos por mu e
// lidos pelo handler via snapshot.
type Job struct {
	mu              sync.Mutex
	Status          string // running|done|error
	BytesDownloaded int64
	TotalBytes      int64
	Error           string
	// Arquivo atualmente sendo baixado dentro do job — a tela de downloads
	// (pastas com filhos) calcula velocidade/ETA/percentual somando o
	// progresso POR ARQUIVO reportado, não o agregado do job inteiro. Sem
	// isso a velocidade ficava travada em "0 KB/s" mesmo com bytes reais
	// sendo escritos em disco.
	CurrentPath     string
	CurrentFilename string
	CurrentBytes    int64
	CurrentTotal    int64
}

// JobSnapshot é a cópia imutável do Job feita por snapshot, para o handler
// JSON responder sem segurar o mutex durante a codificação.
type JobSnapshot struct {
	Status          string
	BytesDownloaded int64
	TotalBytes      int64
	Error           string
	CurrentPath     string
	CurrentFilename string
	CurrentBytes    int64
	CurrentTotal    int64
}

// snapshot tira uma cópia consistente dos campos do Job sob o mutex, para o
// handler de status serializar sem corrida com a goroutine de download.
func (j *Job) snapshot() JobSnapshot {
	j.mu.Lock()
	defer j.mu.Unlock()
	return JobSnapshot{
		Status:          j.Status,
		BytesDownloaded: j.BytesDownloaded,
		TotalBytes:      j.TotalBytes,
		Error:           j.Error,
		CurrentPath:     j.CurrentPath,
		CurrentFilename: j.CurrentFilename,
		CurrentBytes:    j.CurrentBytes,
		CurrentTotal:    j.CurrentTotal,
	}
}

// fail marca o job como "error" guardando a mensagem para o polling.
func (j *Job) fail(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Status = "error"
	j.Error = err.Error()
}

// addBytes soma bytes já baixados ao progresso total do job.
func (j *Job) addBytes(n int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.BytesDownloaded += n
}

// setCurrentFile marca o arquivo atual do job (caminho relativo, nome e
// tamanho total) e zera o contador de bytes desse arquivo; é chamado antes de
// começar cada arquivo da pasta.
func (j *Job) setCurrentFile(path, filename string, total int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.CurrentPath = path
	j.CurrentFilename = filename
	j.CurrentBytes = 0
	j.CurrentTotal = total
}

// addCurrentBytes soma bytes ao contador do arquivo atual (usado também ao
// retomar para que a UI não volte a 0% a cada resume).
func (j *Job) addCurrentBytes(n int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.CurrentBytes += n
}

// setTotal define o total de bytes da pasta selecionada no job.
func (j *Job) setTotal(total int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.TotalBytes = total
}

// finish marca o job como concluído ("done").
func (j *Job) finish() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Status = "done"
}

// jobs guarda todos os jobs de download desta execução, indexados pelo id
// devolvido por StartDownload; o mapa nunca é limpo (jobs concluídos continuam
// consultáveis por JobStatusHandler).
var (
	jobsMu sync.Mutex
	jobs   = map[string]*Job{}
)

// JobByID devolve o job registrado com o id sob o mutex global, ou nil quando
// o id nunca foi iniciado.
func JobByID(id string) *Job {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	return jobs[id]
}

// jobSeq é o contador atômico que, combinado com time.Now().UnixNano() no id,
// evita dois downloads iniciados no mesmo instante colidirem e um sobrescrever
// o outro em jobs (dois POSTs em paralelo geraram o mesmo id na prática).
var jobSeq uint64

// StartDownload cria o Job com status running, registra-o no mapa global e
// dispara runDownload numa goroutine própria; devolve o id para polling em
// JobStatusHandler. selectedChildren vazio baixa todos os arquivos da pasta.
func StartDownload(rawURL, destPath string, selectedChildren []string) string {
	id := fmt.Sprintf("od-%d-%d", time.Now().UnixNano(), atomic.AddUint64(&jobSeq, 1))
	job := &Job{Status: "running"}
	jobsMu.Lock()
	jobs[id] = job
	jobsMu.Unlock()

	selected := map[string]bool{}
	for _, s := range selectedChildren {
		selected[s] = true
	}

	go runDownload(job, rawURL, destPath, selected)
	return id
}
