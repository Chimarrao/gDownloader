package main

import "testing"

func TestNormalizeIgnoraIdEHorario(t *testing.T) {
	got := []byte(`{"status":"ok","id":"abc","createdAt":1,"items":[{"id":"x","name":"a"}]}`)
	want := []byte(`{"items":[{"name":"a","id":"outro"}],"createdAt":99,"status":"ok"}`)
	ok, diff := Equal(got, want)
	if !ok {
		t.Fatal(diff)
	}
}

func TestNormalizeIgnoraTicksDeStats(t *testing.T) {
	got := []byte(`{"ticks":[]}`)
	want := []byte(`{"ticks":[{"per_host_speed":{},"total_speed_bps":0}]}`)
	ok, diff := Equal(got, want)
	if !ok {
		t.Fatal(diff)
	}
}

func TestTextoQueNaoEJSONComparaCru(t *testing.T) {
	ok, diff := Equal([]byte("jdownloader=true;\n"), []byte("jdownloader=true;\n"))
	if !ok {
		t.Fatal(diff)
	}
}
