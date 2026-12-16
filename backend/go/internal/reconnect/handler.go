package reconnect

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"runtime"
	"time"
)

type requestBody struct {
	Method   string `json:"method"`
	Command  string `json:"command"`
	RouterIP string `json:"router_ip"`
}

// Handler é POST /reconnect no listener fixo 127.0.0.1:48653.
// O scheduler Rust chama isso no rate-limit. A resposta é {"ok": true|false}.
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

// liveRuntime (26 linhas) implementa liveRuntime (26 linhas) no pacote reconnect, conforme o contrato de handler.go.
func liveRuntime() Runtime {
	return Runtime{
		Run: func(ctx context.Context, name string, args []string) error {
			return exec.CommandContext(ctx, name, args...).Run()
		},
		InternetUp: func(ctx context.Context) bool {
			// Mesmos argumentos do reconnect.rs: Windows usa -n/-w, o resto -c/-W.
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
