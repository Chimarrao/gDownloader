package reconnect

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"runtime"
	"time"
)

// requestBody é o corpo de POST /reconnect com os mesmos nomes do Rust:
// method diz o tipo de comando ("none", "router_script" ou "curl_command"),
// command traz o script/URL (pode conter {router_ip}) e router_ip substitui
// esse marcador antes de executar.
type requestBody struct {
	Method   string `json:"method"`
	Command  string `json:"command"`
	RouterIP string `json:"router_ip"`
}

// Handler atende POST /reconnect no listener fixo 127.0.0.1:48653, chamado
// quando um host bloqueia por cota para pedir um IP novo. Lê {method, command,
// router_ip} e executa o comando configurado pelo usuário via Attempt.
// Responde 200 {"ok": true|false} (false quando pulou ou a internet não voltou
// em 90s), 400 {"error":"JSON inválido"} em corpo inválido, 405 em método
// diferente de POST e 504 {"error":"reconnect cancelado"} se a requisição for
// cancelada durante a espera. Não liga o Tor: isso é decisão do usuário.
func Handler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"método não permitido"}`, http.StatusMethodNotAllowed)
		return
	}
	var body requestBody
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"JSON inválido"}`, http.StatusBadRequest)
		return
	}
	ok, err := Attempt(r.Context(), Config{
		Method:   body.Method,
		Command:  body.Command,
		RouterIP: body.RouterIP,
	}, liveRuntime())
	if err != nil {
		http.Error(w, `{"error":"reconnect cancelado"}`, http.StatusGatewayTimeout)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": ok})
}

// liveRuntime monta o Runtime de verdade: Run executa o comando externo com
// exec.CommandContext (cancelar o contexto mata o processo), InternetUp faz
// ping em 8.8.8.8 com os mesmos parâmetros do reconnect.rs (Windows usa
// -n/-w; os demais usam -c/-W) e Sleep usa um timer que respeita o
// cancelamento. Existe separado para os testes injetarem fakes sem rede.
func liveRuntime() Runtime {
	return Runtime{
		Run: func(ctx context.Context, name string, args []string) error {
			return exec.CommandContext(ctx, name, args...).Run()
		},
		InternetUp: func(ctx context.Context) bool {
			args := []string{"-c", "1", "-W", "1", "8.8.8.8"}
			if runtime.GOOS == "windows" {
				args = []string{"-n", "1", "-w", "1000", "8.8.8.8"}
			}
			return exec.CommandContext(ctx, "ping", args...).Run() == nil
		},
		Sleep: func(ctx context.Context, d time.Duration) error {
			timer := time.NewTimer(d)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return nil
			}
		},
		Now: time.Now,
	}
}

// AttemptLive roda o comando de reconexão de verdade (processo externo e ping), para quem não passa
// pelo HTTP: a fila do motor chama isto quando um host limita por IP.
func AttemptLive(ctx context.Context, cfg Config) (bool, error) {
	return Attempt(ctx, cfg, liveRuntime())
}
