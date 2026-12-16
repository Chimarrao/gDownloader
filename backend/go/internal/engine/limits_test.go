package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLimiteDeVelocidadeSeguraACopia(t *testing.T) {
	payload := make([]byte, 96*1024)
	for i := range payload {
		payload[i] = byte(i)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "98304")
			return
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	service := New(openEngineDB(t), 1)
	service.PauseAll()
	name := "lento.bin"
	item, err := service.Add(context.Background(), AddRequest{
		URL: server.URL + "/lento.bin", DestDir: t.TempDir(), Filename: &name,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SetSpeedLimit(item.ID, 64); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	service.ResumeAll()
	waitStatus(t, service, item.ID, "complete")
	if time.Since(started) < time.Second {
		t.Fatalf("o limite de 64 KiB/s não segurou o arquivo: %s", time.Since(started))
	}
}

func TestReduzirMaximoDevolveOExcedente(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer server.Close()

	service := New(openEngineDB(t), 2)
	one := "a.bin"
	two := "b.bin"
	first, err := service.Add(context.Background(), AddRequest{URL: server.URL + "/a", DestDir: t.TempDir(), Filename: &one})
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Add(context.Background(), AddRequest{URL: server.URL + "/b", DestDir: t.TempDir(), Filename: &two})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, service, first.ID, "downloading")
	waitStatus(t, service, second.ID, "downloading")
	if err := service.SetPriority(first.ID, 5); err != nil {
		t.Fatal(err)
	}
	service.SetLimits(1, 0)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if mustItem(t, service, second.ID).Status == "pending" && mustItem(t, service, first.ID).Status == "downloading" {
			close(release)
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("primeiro=%s segundo=%s", mustItem(t, service, first.ID).Status, mustItem(t, service, second.ID).Status)
}
