package engine

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"sync"

	"gdownloader-go/internal/providers/sites"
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
	// globalTor é o botão "Tor" do app ligado (proxyMode "tor" e startTor nas configurações): TODO
	// download passa pelo Tor, cada um com o seu circuito. host e porta são os do Tor que o app abriu.
	globalTor     bool
	globalTorHost string
	globalTorPort uint16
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

// Add cria um download e começa a baixar. Arquivo /u/id do PixelDrain baixa
// a API. Lista /l/id, pasta do Gofile e pasta do MediaFire viram uma pasta
// com um arquivo por item (ou só os que selected_children marcou).
func (s *Service) Add(ctx context.Context, req AddRequest) (Item, error) {
	if req.URL == "" || req.DestDir == "" {
		return Item{}, fmt.Errorf("url e dest_dir são obrigatórios")
	}
	planned, err := s.plan(ctx, req.URL)
	if err != nil {
		return Item{}, err
	}
	planned, err = applySelection(planned, req)
	if err != nil {
		return Item{}, err
	}
	item := newItem(req, planned)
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
	// Como o Rust: prioridade maior primeiro e, no empate, o mais recente.
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority > out[j].Priority
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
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
	// A transferência (arquivo ou pasta) mede a base no disco. O banco fica
	// defasado entre uma mudança de status e outra; usar o banco na retomada
	// mostrava centenas de MB/s que não tinham sido baixados agora.
	done, err := s.transferItem(sites.WithProxyURL(ctx, s.proxyURLFor(id)), client, snapshot)
	s.finish(id, done, ctx, err)
}
