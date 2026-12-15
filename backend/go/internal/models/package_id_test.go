package models

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDownloadPackageIDSerializaIgualAoRust(t *testing.T) {
	id := "pkg-1"
	withGroup := Download{ID: "dl-1", PackageID: &id}
	raw, err := json.Marshal(withGroup)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"package_id":"pkg-1"`) {
		t.Fatalf("esperava package_id snake_case, veio %s", raw)
	}
	if strings.Contains(string(raw), `"packageId"`) {
		t.Fatalf("não pode serializar packageId camelCase: %s", raw)
	}

	without := Download{ID: "dl-1"}
	raw, err = json.Marshal(without)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"package_id":null`) {
		t.Fatalf("package_id null precisa ir no JSON pra UI desagrupar, veio %s", raw)
	}
}
