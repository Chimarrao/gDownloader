package stats

import (
	"encoding/json"
	"net/http"
)

// Handler atende GET /stats/realtime e devolve {"ticks": [...]} com o
// histórico global, do ponto mais antigo para o mais novo. Sem amostras
// ainda, devolve uma lista vazia (nunca null), formato que a interface espera.
func Handler(w http.ResponseWriter, _ *http.Request) {
	writeTicks(w, DefaultManager)
}

// HandlerWithManager faz o mesmo que Handler, mas lê o histórico do manager
// recebido; serve para testes e para quem tem um histórico próprio.
func HandlerWithManager(w http.ResponseWriter, _ *http.Request, m *StatsManager) {
	writeTicks(w, m)
}

// writeTicks serializa os pontos do manager como {"ticks": [...]} com
// Content-Type de JSON; é o corpo comum das duas funções que atendem a rota.
func writeTicks(w http.ResponseWriter, m *StatsManager) {
	ticks := m.LatestRealtimeStats()
	if ticks == nil {
		ticks = []RealtimeStats{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ticks": ticks})
}
