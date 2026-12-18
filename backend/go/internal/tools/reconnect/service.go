// Package reconnect pede um IP novo quando um host bloqueia por cota.
// O comando é o que o usuário configurou (script do roteador ou curl).
// O app não liga Tor aqui: isso continua sendo o botão da interface.
package reconnect

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Config é o que o usuário salvou em Configurações.
type Config struct {
	Method   string // "none" | "router_script" | "curl_command"
	Command  string // pode conter {router_ip}
	RouterIP string
}

// Runtime são os efeitos colaterais (processo, ping, relógio). Os testes
// trocam isso por fakes para não esperar 90s nem falar com a rede.
type Runtime struct {
	Run        func(ctx context.Context, name string, args []string) error
	InternetUp func(ctx context.Context) bool
	Sleep      func(ctx context.Context, d time.Duration) error
	Now        func() time.Time
}

// Attempt roda o comando e espera a internet voltar.
// false = pulou ou falhou, sem erro para a fila (ela só espera o retry normal).
// Erro só se o contexto for cancelado no meio da espera.
func Attempt(ctx context.Context, cfg Config, runtime Runtime) (bool, error) {
	if cfg.Method == "none" || strings.TrimSpace(cfg.Command) == "" {
		return false, nil
	}
	command := strings.ReplaceAll(cfg.Command, "{router_ip}", cfg.RouterIP)
	parts := SplitCommand(command)
	if len(parts) == 0 {
		return false, nil
	}
	if err := runtime.Run(ctx, parts[0], parts[1:]); err != nil {
		return false, nil
	}

	// Alguns roteadores derrubam o link na hora; outros não. No máximo 15s.
	dropDeadline := runtime.Now()
	for runtime.Now().Sub(dropDeadline) < 15*time.Second {
		if !runtime.InternetUp(ctx) {
			break
		}
		if err := runtime.Sleep(ctx, 500*time.Millisecond); err != nil {
			return false, fmt.Errorf("espera da queda da internet: %w", err)
		}
	}

	backDeadline := runtime.Now()
	for runtime.Now().Sub(backDeadline) < 90*time.Second {
		if runtime.InternetUp(ctx) {
			return true, nil
		}
		if err := runtime.Sleep(ctx, time.Second); err != nil {
			return false, fmt.Errorf("espera da volta da internet: %w", err)
		}
	}
	return false, nil
}

// SplitCommand separa programa e argumentos do jeito simples do Rust:
// aspas simples ou duplas agrupam, espaço fora das aspas separa.
func SplitCommand(value string) []string {
	parts := []string{}
	var current strings.Builder
	inQuote := false
	var quote rune
	for _, ch := range value {
		switch {
		case (ch == '"' || ch == '\'') && !inQuote:
			inQuote = true
			quote = ch
		case inQuote && ch == quote:
			inQuote = false
		case ch == ' ' && !inQuote:
			if current.Len() > 0 {
				parts = append(parts, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(ch)
		}
	}
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}
	return parts
}
