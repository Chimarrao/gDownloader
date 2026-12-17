package stats

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewUsaPadraoEPreservaTamanhoValido(t *testing.T) {
	cases := []struct {
		name     string
		entrada  int
		esperado int
	}{
		{name: "zero vira 60", entrada: 0, esperado: 60},
		{name: "negativo vira 60", entrada: -3, esperado: 60},
		{name: "positivo é mantido", entrada: 2, esperado: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manager := New(tc.entrada)
			if manager.bufferSize != tc.esperado {
				t.Fatalf("bufferSize veio %d, esperava %d", manager.bufferSize, tc.esperado)
			}
		})
	}
}

func TestRecordStatsDescartaOsMaisAntigosECopiaMapa(t *testing.T) {
	manager := New(2)
	hosts := map[string]uint64{"Mega": 100}
	manager.RecordStats(100, hosts)
	hosts["Mega"] = 999
	manager.RecordStats(200, nil)
	manager.RecordStats(300, map[string]uint64{"Gofile": 300})

	points := manager.LatestRealtimeStats()
	if len(points) != 2 {
		t.Fatalf("histórico guardou %d pontos, esperava 2", len(points))
	}
	if points[0].TotalSpeedBps != 200 || points[1].TotalSpeedBps != 300 {
		t.Fatalf("pontos guardados = %d, %d; esperava 200, 300", points[0].TotalSpeedBps, points[1].TotalSpeedBps)
	}
	if points[0].PerHostSpeed == nil || len(points[0].PerHostSpeed) != 0 {
		t.Fatalf("mapa nil devia virar mapa vazio, veio %#v", points[0].PerHostSpeed)
	}

	manager = New(1)
	original := map[string]uint64{"Mega": 100}
	manager.RecordStats(100, original)
	original["Mega"] = 999
	current := manager.CurrentStats()
	if current == nil || current.PerHostSpeed["Mega"] != 100 {
		t.Fatalf("mudar o mapa original não devia alterar o ponto guardado: %+v", current)
	}
}

func TestCurrentStatsDevolveUltimoOuNil(t *testing.T) {
	manager := New(3)
	if got := manager.CurrentStats(); got != nil {
		t.Fatalf("histórico vazio devia devolver nil, veio %+v", got)
	}
	manager.RecordStats(10, nil)
	manager.RecordStats(20, map[string]uint64{"PixelDrain": 20})
	got := manager.CurrentStats()
	if got == nil || got.TotalSpeedBps != 20 {
		t.Fatalf("CurrentStats devia devolver o último ponto (20), veio %+v", got)
	}
}

func TestHandlerDevolveTicksEmJSON(t *testing.T) {
	cases := []struct {
		name         string
		comAmostra   bool
		wantQuantity int
	}{
		{name: "vazio devolve lista vazia", comAmostra: false, wantQuantity: 0},
		{name: "com amostra devolve um ponto", comAmostra: true, wantQuantity: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manager := New(5)
			if tc.comAmostra {
				manager.RecordStats(42, map[string]uint64{"MediaFire": 42})
			}
			rec := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/stats/realtime", nil)
			HandlerWithManager(rec, request, manager)

			if rec.Code != http.StatusOK {
				t.Fatalf("status veio %d, esperava 200", rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Fatalf("Content-Type veio %q, esperava application/json", got)
			}
			var body struct {
				Ticks []RealtimeStats `json:"ticks"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("corpo inválido (%s): %v", rec.Body.String(), err)
			}
			if body.Ticks == nil || len(body.Ticks) != tc.wantQuantity {
				t.Fatalf("ticks veio %#v, esperava %d item(ns)", body.Ticks, tc.wantQuantity)
			}
			if tc.comAmostra && body.Ticks[0].TotalSpeedBps != 42 {
				t.Fatalf("TotalSpeedBps veio %d, esperava 42", body.Ticks[0].TotalSpeedBps)
			}
		})
	}
}
