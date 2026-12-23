package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHostWaitErrorLeOCabecalho(t *testing.T) {
	tests := []struct {
		name   string
		header http.Header
		want   string
	}{
		{name: "mega com tempo", header: http.Header{"X-Mega-Time-Left": {"7500"}}, want: "RATE_LIMIT:7500:O host confirmou 2h 05min até liberar o download (HTTP 509)"},
		{name: "zero vira o piso de 10 s", header: http.Header{"X-Mega-Time-Left": {"0"}}, want: "RATE_LIMIT:10:O host confirmou 10s até liberar o download (HTTP 509)"},
		{name: "retry-after em minutos", header: http.Header{"Retry-After": {"180"}}, want: "RATE_LIMIT:180:O host confirmou 3min até liberar o download (HTTP 509)"},
		{name: "sem cabeçalho", header: http.Header{}, want: ""},
		{name: "retry-after em data não é lido", header: http.Header{"Retry-After": {"Wed, 21 Oct 2026 07:28:00 GMT"}}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := hostWaitError(&http.Response{StatusCode: 509, Header: tt.header})
			got := ""
			if err != nil {
				got = err.Error()
			}
			if got != tt.want {
				t.Errorf("hostWaitError veio %q, esperava %q", got, tt.want)
			}
		})
	}
}

// O 509 do CDN do Mega sem prazo vira rate_limited com cadência de 5 min × (tentativa+1), teto 30 min.
func TestLimiteDeTrafegoDoMegaViraRateLimitComCadencia(t *testing.T) {
	message := "sondar https://g1.userstorage.mega.co.nz/dl/abc: 509 Bandwidth Limit Exceeded"
	tests := []struct {
		attempt uint32
		want    time.Duration
	}{{0, 5 * time.Minute}, {1, 10 * time.Minute}, {5, 30 * time.Minute}, {20, 30 * time.Minute}}
	for _, tt := range tests {
		got := decideFailure(message, tt.attempt, 3)
		if got.status != "rate_limited" || got.kind != "rate_limit" || got.retryAfter != tt.want {
			t.Errorf("tentativa %d: status=%s tipo=%s espera=%v, esperava rate_limited/rate_limit/%v", tt.attempt, got.status, got.kind, got.retryAfter, tt.want)
		}
		if !strings.Contains(got.message, "Mega respondeu HTTP 509") {
			t.Errorf("mensagem sem o aviso do Mega: %q", got.message)
		}
	}
	if got := decideFailure("servidor respondeu 5090 coisas", 0, 3); got.status == "rate_limited" {
		t.Errorf("5090 não é 509: %+v", got)
	}
}

// Ponta a ponta: o servidor responde 509 com x-mega-time-left; o Fetch devolve o erro com o prazo
// e o motor o transforma em rate_limited com exatamente esse tempo.
func TestFetch509ComPrazoDoServidor(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Mega-Time-Left", "1800")
		w.WriteHeader(509)
	}))
	t.Cleanup(server.Close)
	_, err := Fetch(context.Background(), server.Client(), server.URL, filepath.Join(t.TempDir(), "x"), nil, nil, nil)
	if err == nil || !strings.HasPrefix(err.Error(), "RATE_LIMIT:1800:") {
		t.Fatalf("erro veio %v, esperava RATE_LIMIT:1800:", err)
	}
	decision := decideFailure(err.Error(), 0, 3)
	if decision.status != "rate_limited" || decision.retryAfter != 30*time.Minute {
		t.Fatalf("decisão %+v, esperava rate_limited em 30 min", decision)
	}
	if _, statErr := os.Stat(filepath.Join(t.TempDir(), "x")); statErr == nil {
		t.Fatal("não podia ter criado o arquivo")
	}
}
