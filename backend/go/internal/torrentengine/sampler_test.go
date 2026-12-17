package torrentengine

import (
	"testing"
	"time"
)

func TestSampleRates(t *testing.T) {
	cases := []struct {
		name                string
		read, written       int64
		lastRead, lastWrite int64
		elapsed             float64
		wantDown, wantUp    uint64
	}{
		{name: "primeira amostra fica zero", read: 200, written: 300, elapsed: 1, wantDown: 0, wantUp: 0},
		{name: "calcula taxas por segundo", read: 200, written: 300, lastRead: 100, lastWrite: 200, elapsed: 2, wantDown: 50, wantUp: 50},
		{name: "trunca fração de byte", read: 15, written: 1, lastRead: 10, lastWrite: 0, elapsed: 2, wantDown: 2, wantUp: 0},
		{name: "contador para trás zera", read: 50, written: 50, lastRead: 100, lastWrite: 100, elapsed: 2, wantDown: 0, wantUp: 0},
		{name: "sem tráfego zera", read: 100, written: 200, lastRead: 100, lastWrite: 200, elapsed: 1, wantDown: 0, wantUp: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			down, up := sampleRates(tc.read, tc.written, tc.lastRead, tc.lastWrite, tc.elapsed)
			if down != tc.wantDown || up != tc.wantUp {
				t.Fatalf("sampleRates veio (%d, %d), esperava (%d, %d)", down, up, tc.wantDown, tc.wantUp)
			}
		})
	}
}

func TestSampleRecordSemHandleMantemValores(t *testing.T) {
	t0 := time.Now().Add(-5 * time.Second)
	rec := &record{downBps: 7, upBps: 3, lastRead: 10, lastWrite: 5, lastSample: t0}
	sampleRecord(rec)
	if rec.downBps != 7 || rec.upBps != 3 || rec.lastRead != 10 || rec.lastWrite != 5 || !rec.lastSample.Equal(t0) {
		t.Fatalf("sampleRecord sem handle não deveria alterar o record: %+v", rec)
	}
}

func TestSnapshotRecordsCopiaSemSegurarMapa(t *testing.T) {
	a := &record{id: "a"}
	b := &record{id: "b"}
	e := testEngineWith(a, b)
	snapshot := e.snapshotRecords()
	if len(snapshot) != 2 {
		t.Fatalf("snapshot veio com %d registros, esperava 2", len(snapshot))
	}
	e.mu.Lock()
	delete(e.managed, "a")
	e.mu.Unlock()
	if len(snapshot) != 2 {
		t.Fatalf("snapshot deveria ser independente do mapa; veio com %d", len(snapshot))
	}
	if got := e.snapshotRecords(); len(got) != 1 || got[0].id != "b" {
		t.Fatalf("novo snapshot veio %+v, esperava só b", got)
	}
}
