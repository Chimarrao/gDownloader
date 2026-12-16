package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestEventoDeProgressoNoFormatoDoRust(t *testing.T) {
	raw, err := json.Marshal(newProgress("dl-1", 0, 0, 0, 0, "downloading", nil))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, piece := range []string{`"type":"progress"`, `"bytes":0`, `"child_path":null`, `"child_filename":null`} {
		if !strings.Contains(text, piece) {
			t.Fatalf("JSON sem %s: %s", piece, text)
		}
	}
	if strings.Contains(text, "package_id") {
		t.Fatalf("sem grupo não pode mandar package_id: %s", text)
	}

	group := "pkg-1"
	raw, err = json.Marshal(newProgress("dl-1", 4, 10, 1, 2, "downloading", &group))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"package_id":"pkg-1"`) {
		t.Fatalf("com grupo: %s", raw)
	}
}

func TestStatusChangedLevaCaptchaNulo(t *testing.T) {
	raw, err := json.Marshal(newStatusChanged("dl-1", "rate_limited", nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, piece := range []string{`"type":"status_changed"`, `"error":null`, `"retry_at":null`, `"captcha_type":null`, `"captcha_sitekey":null`, `"captcha_page_url":null`} {
		if !strings.Contains(text, piece) {
			t.Fatalf("JSON sem %s: %s", piece, text)
		}
	}
}

func TestStatusECompletoSemCamposOpcionais(t *testing.T) {
	raw, err := json.Marshal(newStatus("abc", "paused"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"type":"status","id":"abc","status":"paused"}` {
		t.Fatalf("status: %s", raw)
	}
	raw, err = json.Marshal(newComplete("abc", "/tmp/a.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"type":"complete","id":"abc","path":"/tmp/a.bin"}` {
		t.Fatalf("complete: %s", raw)
	}
	raw, err = json.Marshal(newError("abc", "falhou"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"type":"error","id":"abc","message":"falhou"}` {
		t.Fatalf("error: %s", raw)
	}
}
