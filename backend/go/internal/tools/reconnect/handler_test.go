package reconnect

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlerRejeitaMetodoEJSONInvalido(t *testing.T) {
	cases := []struct {
		name       string
		method     string
		body       string
		wantStatus int
		wantError  string
	}{
		{name: "GET recusado", method: http.MethodGet, body: "", wantStatus: http.StatusMethodNotAllowed, wantError: "método não permitido"},
		{name: "JSON inválido", method: http.MethodPost, body: "{", wantStatus: http.StatusBadRequest, wantError: "JSON inválido"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			Handler(rec, httptest.NewRequest(tc.method, "/reconnect", strings.NewReader(tc.body)))
			if rec.Code != tc.wantStatus || !strings.Contains(rec.Body.String(), tc.wantError) {
				t.Fatalf("veio %d %s, esperava %d com %q", rec.Code, rec.Body.String(), tc.wantStatus, tc.wantError)
			}
		})
	}
}

func TestHandlerSemComandoRespondeOkFalse(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{name: "método none", body: `{"method":"none","command":"echo x"}`},
		{name: "comando só com espaços", body: `{"method":"curl_command","command":"   "}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			Handler(rec, httptest.NewRequest(http.MethodPost, "/reconnect", strings.NewReader(tc.body)))
			if rec.Code != http.StatusOK {
				t.Fatalf("status veio %d (%s), esperava 200", rec.Code, rec.Body.String())
			}
			var response struct {
				OK bool `json:"ok"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
				t.Fatalf("corpo inválido (%s): %v", rec.Body.String(), err)
			}
			if response.OK {
				t.Fatalf("sem comando devia responder ok=false, veio %s", rec.Body.String())
			}
		})
	}
}
