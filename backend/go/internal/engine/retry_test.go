package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestDecideFalha(t *testing.T) {
	rate := decideFailure("RATE_LIMIT:2:aguarde o host", 0, 3)
	if rate.status != "rate_limited" || rate.kind != "rate_limit_server" || rate.retryAfter != 2*time.Second {
		t.Fatalf("rate: %+v", rate)
	}
	permanent := decideFailure("REMOVED:arquivo removido", 0, 3)
	if permanent.status != "error" || permanent.retryAfter != 0 || permanent.kind != "removed" {
		t.Fatalf("permanente: %+v", permanent)
	}
	disk := decideFailure("no space left on device", 0, 3)
	if disk.status != "disk_full" || disk.kind != "disk_full" {
		t.Fatalf("disco: %+v", disk)
	}
	network := decideFailure("connection reset by peer", 0, 3)
	if network.status != "pending" || network.kind != "network" || network.incrementRetry {
		t.Fatalf("rede: %+v", network)
	}
	again := decideFailure("servidor respondeu 500", 0, 3)
	if again.status != "pending" || !again.incrementRetry || again.retryAfter != time.Second {
		t.Fatalf("temporário: %+v", again)
	}
	done := decideFailure("servidor respondeu 500", 3, 3)
	if done.status != "error" || done.retryAfter != 0 {
		t.Fatalf("esgotado: %+v", done)
	}
}

func TestRateLimitEsperaERetoma(t *testing.T) {
	payload := []byte("depois")
	var gets atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "6")
			return
		}
		if gets.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte("RATE_LIMIT:1:aguarde o host"))
			return
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	name := "depois.bin"
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.URL + "/depois.bin", DestDir: t.TempDir(), Filename: &name,
	})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	sawLimited := false
	for time.Now().Before(deadline) {
		if mustItem(t, service, item.ID).Status == "rate_limited" {
			sawLimited = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !sawLimited {
		t.Fatalf("não entrou em rate_limited: %s", mustItem(t, service, item.ID).Status)
	}
	waitStatus(t, service, item.ID, "complete")
	if mustItem(t, service, item.ID).RetryCount < 1 {
		t.Fatal("não contou a tentativa")
	}
}
