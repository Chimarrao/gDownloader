package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGoldenFilesDoRustSaoJSONComStatus(t *testing.T) {
	dir := filepath.Join("testdata")
	names, err := Names(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) < 10 {
		t.Fatalf("esperava os golden files gravados do Rust, achei %d", len(names))
	}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(dir, name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var record struct {
			Status int `json:"status"`
		}
		if err := json.Unmarshal(raw, &record); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if record.Status == 0 {
			t.Fatalf("%s sem status", name)
		}
	}
}
