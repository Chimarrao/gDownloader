package engine

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Service guarda a fila na memória e no SQLite.
// O mapa tem um dono: quem chama Add/Pause/Resume segura mu.
// Cada download em andamento tem um cancel para a pausa.
type Service struct {
	db        *sql.DB
	mu        sync.Mutex
	items     map[string]*Item
	cancels   map[string]context.CancelFunc
	events    chan Event
	maxActive int
	pausedAll bool
	bypass    map[string]bool
	running   map[string]bool
	// torPort 0 = o usuário não ligou o Tor. Este campo nunca dispara o processo.
	torPort uint16
	// apiBase troca o host de um provider nos testes. O main.go não preenche.
	apiBase map[string]string
	// globalBps é o teto total de banda, em bytes/s. 0 não limita.
	// O valor é dividido entre os downloads ativos.
	globalBps uint64
	// owned são os providers que este motor assume (ver SetProviders).
	owned map[string]bool
}

// New cria a fila. maxActive 0 vira 3, o mesmo padrão do Rust.
func New(database *sql.DB, maxActive int) *Service {
	if maxActive < 1 {
		maxActive = 3
	}
	return &Service{
		db:        database,
		items:     map[string]*Item{},
		cancels:   map[string]context.CancelFunc{},
		events:    make(chan Event, 64),
		maxActive: maxActive,
		bypass:    map[string]bool{},
		running:   map[string]bool{},
	}
}

// Events devolve o canal dos eventos de progresso. O mesmo JSON também
// vai para o hub /ws. A interface continua no Rust até a fila ser trocada.
func (s *Service) Events() <-chan Event {
	return s.events
}

// Add cria um download e começa a baixar. Uma URL /u/id do Pixeldrain
// baixa o arquivo da API. Lista ainda é recusada.
func (s *Service) Add(ctx context.Context, req AddRequest) (Item, error) {
	if req.URL == "" || req.DestDir == "" {
		return Item{}, fmt.Errorf("url e dest_dir são obrigatórios")
	}
	planned, err := s.plan(ctx, req.URL)
	if err != nil {
		return Item{}, err
	}
	filename := filenameFromRequest(req)
	if planned.filename != "" && (req.Filename == nil || *req.Filename == "") {
		filename = planned.filename
	}
	now := uint64(time.Now().Unix())
	retries := uint32(3)
	if req.MaxRetries != nil {
		retries = *req.MaxRetries
	}
	parts := uint32(1)
	if req.ParallelParts != nil && *req.ParallelParts > 0 {
		parts = *req.ParallelParts
	}
	item := Item{
		ID:            uuid.NewString(),
		URL:           req.URL,
		Provider:      planned.provider,
		IdentityKey:   planned.identity,
		Filename:      filename,
		DestPath:      filepath.Join(req.DestDir, filename),
		Size:          planned.size,
		Status:        "pending",
		MaxRetries:    retries,
		ParallelParts: parts,
		CreatedAt:     now,
		TorRequired:   req.TorRequired != nil && *req.TorRequired,
		ExpectedHash:  hashFromFragment(req.URL),
	}
	if err := Save(ctx, s.db, item); err != nil {
		return Item{}, err
	}
	stored := item
	s.mu.Lock()
	s.items[item.ID] = &stored
	s.mu.Unlock()
	updated := s.groupNew(item.ID)
	s.publish(newStatus(item.ID, "pending"))
	s.record(item.ID, "created", "Adicionado à fila")
	s.schedule()
	return updated, nil
}

// List devolve uma cópia da fila, mais novos primeiro.
func (s *Service) List() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Item, 0, len(s.items))
	for _, item := range s.items {
		out = append(out, *item)
	}
	return out
}

// Pause pede para a goroutine parar e marca o item como pausado.
func (s *Service) Pause(id string) error {
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fail(404, "Download não encontrado")
	}
	cancel := s.cancels[id]
	item.Status = "paused"
	item.SpeedBps = 0
	item.EtaSecs = 0
	item.Error = nil
	snapshot := *item
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if err := Save(context.Background(), s.db, snapshot); err != nil {
		return err
	}
	s.record(id, "paused", "Pausado pelo usuário")
	s.publish(newStatus(id, "paused"))
	s.schedule()
	return nil
}

// Resume volta a baixar um item parado, preservando os bytes já gravados.
func (s *Service) Resume(id string) error {
	return s.restart(id, false, false)
}

// run executa uma tentativa de download: evita duas goroutines para o mesmo
// id com s.running, reserva a vaga em claimLocked, prepara client/plano e
// transfere; erros de qualquer etapa chegam a finish, que decide o estado.
func (s *Service) run(id string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	s.mu.Lock()
	if s.running[id] {
		s.mu.Unlock()
		return
	}
	start, snapshot, found := s.claimLocked(id)
	if !found || !start {
		s.mu.Unlock()
		if found {
			_ = Save(context.Background(), s.db, snapshot)
		}
		return
	}
	s.running[id] = true
	s.cancels[id] = cancel
	s.mu.Unlock()
	_ = Save(context.Background(), s.db, snapshot)
	s.publish(newStatus(id, "downloading"))

	client, routeErr := s.prepareClient(&snapshot)
	if routeErr != nil {
		s.finish(id, snapshot.BytesDownloaded, ctx, routeErr)
		return
	}
	planned, planErr := s.plan(ctx, withCaptchaToken(snapshot.URL, snapshot.CaptchaToken))
	if planErr != nil {
		s.finish(id, snapshot.BytesDownloaded, ctx, planErr)
		return
	}
	started := time.Now()
	// `base` = bytes que JÁ ESTÃO NO DISCO ao começar esta tentativa (retomada). Lido do disco, não do
	// banco (o banco só guarda o progresso quando o status muda, então fica defasado): sem isso a
	// retomada parecia baixar GB de uma vez (velocidade de 200 MB/s falsa). Velocidade, ETA e limite
	// de banda só contam o que foi baixado agora.
	base := bytesOnDisk(snapshot.DestPath)
	pacer := s.newPacer(id, started, base)
	done, err := transfer(ctx, s.db, client, planned.fetchURL, snapshot.DestPath, effectiveParts(snapshot.DestPath, snapshot.ParallelParts), planned.header, func(got, total uint64) {
		s.report(id, got, total, started, base)
	}, pacer.wait, func() func() {
		s.markReading(id)
		return acquireMergeSlot(snapshot.DestPath)
	})
	s.finish(id, done, ctx, err)
}
