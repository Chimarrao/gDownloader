package ws

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestProgressEventPackageID(t *testing.T) {
	id := "pkg-1"
	withGroup := ProgressEvent{
		Type:      "progress",
		ID:        "dl-1",
		Bytes:     10,
		Total:     100,
		Status:    "downloading",
		PackageID: &id,
	}
	raw, err := json.Marshal(withGroup)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"package_id":"pkg-1"`) {
		t.Fatalf("evento com grupo: %s", raw)
	}

	without := withGroup
	without.PackageID = nil
	raw, err = json.Marshal(without)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "package_id") {
		t.Fatalf("evento sem grupo não pode mandar package_id, senão a UI desagrupa: %s", raw)
	}
}
