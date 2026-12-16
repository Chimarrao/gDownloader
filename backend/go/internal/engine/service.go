package engine

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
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
	}
}

// Events devolve o canal dos eventos de progresso. A UI ainda não escuta
// este canal: o WebSocket do processo Rust continua no ar até a troca.
func (s *Service) Events() <-chan Event {
	return s.events
}

// Add cria um download HTTP direto e começa a baixar.
func (s *Service) Add(ctx context.Context, req AddRequest) (Item, error) {
	if req.URL == "" || req.DestDir == "" {
		return Item{}, fmt.Errorf("url e dest_dir são obrigatórios")
	}
	filename := filenameFromRequest(req)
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
		Provider:      "HTTP",
		IdentityKey:   "HTTP\n" + req.URL,
		Filename:      filename,
		DestPath:      filepath.Join(req.DestDir, filename),
		Status:        "pending",
		MaxRetries:    retries,
		ParallelParts: parts,
		CreatedAt:     now,
		TorRequired:   req.TorRequired != nil && *req.TorRequired,
	}
	if err := Save(ctx, s.db, item); err != nil {
		return Item{}, err
	}
	s.mu.Lock()
	s.items[item.ID] = &item
	s.mu.Unlock()
	s.publish(Event{Type: "status_changed", ID: item.ID, Status: "pending"})
	go s.run(item.ID)
	return item, nil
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
	defer s.mu.Unlock()
	item := s.items[id]
	if item == nil {
		return fmt.Errorf("download não encontrado")
	}
	if cancel := s.cancels[id]; cancel != nil {
		cancel()
	}
	item.Status = "paused"
	item.SpeedBps = 0
	return Save(context.Background(), s.db, *item)
}

// Resume volta a baixar um item pausado.
func (s *Service) Resume(id string) error {
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return fmt.Errorf("download não encontrado")
	}
	if item.Status == "downloading" {
		s.mu.Unlock()
		return nil
	}
	item.Status = "pending"
	item.Error = nil
	s.mu.Unlock()
	go s.run(id)
	return nil
}

func (s *Service) run(id string) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	item := s.items[id]
	if item == nil || item.Status == "complete" || item.Status == "cancelled" {
		s.mu.Unlock()
		cancel()
		return
	}
	now := uint64(time.Now().Unix())
	item.Status = "downloading"
	item.StartedAt = &now
	s.cancels[id] = cancel
	snapshot := *item
	s.mu.Unlock()
	_ = Save(context.Background(), s.db, snapshot)
	s.publish(Event{Type: "status_changed", ID: id, Status: "downloading"})

	started := time.Now()
	done, err := Fetch(ctx, nil, snapshot.URL, snapshot.DestPath, func(got, total uint64) {
		s.mu.Lock()
		current := s.items[id]
		if current == nil {
			s.mu.Unlock()
			return
		}
		current.BytesDownloaded = got
		current.Size = total
		elapsed := time.Since(started).Seconds()
		if elapsed > 0 {
			current.SpeedBps = uint64(float64(got) / elapsed)
			if total > got && current.SpeedBps > 0 {
				current.EtaSecs = (total - got) / current.SpeedBps
			}
		}
		stamp := uint64(time.Now().Unix())
		current.LastProgressAt = &stamp
		copyItem := *current
		s.mu.Unlock()
		s.publish(Event{
			Type: "progress", ID: id, Bytes: got, Total: total,
			Speed: copyItem.SpeedBps, Eta: copyItem.EtaSecs, Status: "downloading",
			PackageID: copyItem.PackageID,
		})
	})

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cancels, id)
	current := s.items[id]
	if current == nil {
		cancel()
		return
	}
	current.BytesDownloaded = done
	if err != nil {
		if ctx.Err() != nil || current.Status == "paused" {
			current.Status = "paused"
			current.SpeedBps = 0
			_ = Save(context.Background(), s.db, *current)
			s.publish(Event{Type: "status_changed", ID: id, Status: "paused"})
			cancel()
			return
		}
		message := err.Error()
		current.Status = "error"
		current.Error = &message
		kind := "network"
		current.ErrorKind = &kind
		_ = Save(context.Background(), s.db, *current)
		s.publish(Event{Type: "error", ID: id, Message: message})
		cancel()
		return
	}
	finished := uint64(time.Now().Unix())
	current.Status = "complete"
	current.CompletedAt = &finished
	current.SpeedBps = 0
	current.EtaSecs = 0
	_ = Save(context.Background(), s.db, *current)
	s.publish(Event{Type: "complete", ID: id, Path: current.DestPath})
	cancel()
}

func (s *Service) publish(event Event) {
	select {
	case s.events <- event:
	default:
	}
}

func filenameFromRequest(req AddRequest) string {
	if req.Filename != nil && *req.Filename != "" {
		return *req.Filename
	}
	parsed, err := url.Parse(req.URL)
	if err != nil {
		return "arquivo"
	}
	base := filepath.Base(parsed.Path)
	if base == "." || base == "/" || base == "" {
		return "arquivo"
	}
	return base
}
