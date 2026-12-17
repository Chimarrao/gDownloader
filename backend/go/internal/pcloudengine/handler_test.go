package pcloudengine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitForJob(t *testing.T, id string) JobSnapshot {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		job := JobByID(id)
		if job == nil {
			t.Fatalf("job %s não foi registrado", id)
		}
		snap := job.snapshot()
		if snap.Status == "done" || snap.Status == "error" {
			return snap
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s não terminou a tempo", id)
	return JobSnapshot{}
}

func TestFileInfoHandlerValidaURLERespondeJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	FileInfoHandler(rec, httptest.NewRequest(http.MethodGet, "/pcloud/file-info", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "url obrigatório") {
		t.Fatalf("sem url veio %d %s", rec.Code, rec.Body.String())
	}

	fd := newFakePCloud(t)
	useFakePCloud(t, fd)
	const link = "https://u.pcloud.link/publink/show?code=CODE1"
	rec = httptest.NewRecorder()
	target := "/pcloud/file-info?" + url.Values{"url": []string{link}}.Encode()
	FileInfoHandler(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("file-info veio %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Name     string      `json:"name"`
		Size     uint64      `json:"size"`
		IsFolder bool        `json:"isFolder"`
		Children []ChildInfo `json:"children"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON inválido (%s): %v", rec.Body.String(), err)
	}
	if body.Name != "Minha Pasta" || body.Size != 12 || !body.IsFolder || len(body.Children) != 2 {
		t.Fatalf("resposta inesperada: %+v", body)
	}

	rec = httptest.NewRecorder()
	target = "/pcloud/file-info?" + url.Values{"url": []string{"https://u.pcloud.link/publink/show?code=SEMDADOS"}}.Encode()
	FileInfoHandler(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "link inválido ou expirado") {
		t.Fatalf("erro de publink veio %d %s", rec.Code, rec.Body.String())
	}
}

func TestStartDownloadHandlerEStatusRespondemProgresso(t *testing.T) {
	rec := httptest.NewRecorder()
	StartDownloadHandler(rec, httptest.NewRequest(http.MethodPost, "/pcloud/jobs", strings.NewReader("{")))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "JSON inválido") {
		t.Fatalf("JSON inválido veio %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	StartDownloadHandler(rec, httptest.NewRequest(http.MethodPost, "/pcloud/jobs", strings.NewReader(`{"url":"x"}`)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "url e destPath são obrigatórios") {
		t.Fatalf("campo faltando veio %d %s", rec.Code, rec.Body.String())
	}

	fd := newFakePCloud(t)
	useFakePCloud(t, fd)
	dest := t.TempDir()
	body, _ := json.Marshal(map[string]interface{}{
		"url":      "https://u.pcloud.link/publink/show?code=CODE1",
		"destPath": dest,
	})
	rec = httptest.NewRecorder()
	StartDownloadHandler(rec, httptest.NewRequest(http.MethodPost, "/pcloud/jobs", strings.NewReader(string(body))))
	if rec.Code != http.StatusOK {
		t.Fatalf("início veio %d %s", rec.Code, rec.Body.String())
	}
	var started struct {
		JobID string `json:"jobId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || started.JobID == "" {
		t.Fatalf("jobId inválido (%s): %v", rec.Body.String(), err)
	}
	snap := waitForJob(t, started.JobID)
	if snap.Status != "done" || snap.BytesDownloaded != 12 || snap.TotalBytes != 12 {
		t.Fatalf("job veio %+v", snap)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "sub", "b.bin")); err != nil || string(data) != "1234567" {
		t.Fatalf("arquivo final veio %q (err=%v)", data, err)
	}

	rec = httptest.NewRecorder()
	JobStatusHandler(rec, httptest.NewRequest(http.MethodGet, "/pcloud/jobs/"+started.JobID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status veio %d %s", rec.Code, rec.Body.String())
	}
	var status struct {
		Status          string `json:"status"`
		BytesDownloaded int64  `json:"bytesDownloaded"`
		TotalBytes      int64  `json:"totalBytes"`
		Error           string `json:"error"`
		CurrentPath     string `json:"currentPath"`
		CurrentFilename string `json:"currentFilename"`
		CurrentBytes    int64  `json:"currentBytes"`
		CurrentTotal    int64  `json:"currentTotal"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("status JSON inválido (%s): %v", rec.Body.String(), err)
	}
	if status.Status != "done" || status.BytesDownloaded != 12 || status.TotalBytes != 12 || status.Error != "" ||
		status.CurrentPath != "sub/b.bin" || status.CurrentFilename != "b.bin" || status.CurrentBytes != 7 || status.CurrentTotal != 7 {
		t.Fatalf("status veio %+v", status)
	}

	rec = httptest.NewRecorder()
	JobStatusHandler(rec, httptest.NewRequest(http.MethodGet, "/pcloud/jobs/nao-existe", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "job não encontrado") {
		t.Fatalf("job desconhecido veio %d %s", rec.Code, rec.Body.String())
	}
}

func TestRegisterRoutesLigaEndpointsEMetodos(t *testing.T) {
	mux := http.NewServeMux()
	RegisterRoutes(mux)
	cases := []struct {
		name       string
		method     string
		target     string
		body       string
		wantStatus int
		wantError  string
	}{
		{name: "file-info sem url", method: http.MethodGet, target: "/pcloud/file-info", wantStatus: http.StatusBadRequest, wantError: "url obrigatório"},
		{name: "jobs GET recusado", method: http.MethodGet, target: "/pcloud/jobs", wantStatus: http.StatusMethodNotAllowed, wantError: "método não suportado"},
		{name: "jobs POST inválido", method: http.MethodPost, target: "/pcloud/jobs", body: "{", wantStatus: http.StatusBadRequest, wantError: "JSON inválido"},
		{name: "job desconhecido", method: http.MethodGet, target: "/pcloud/jobs/nao-existe", wantStatus: http.StatusNotFound, wantError: "job não encontrado"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body)))
			if rec.Code != tc.wantStatus || !strings.Contains(rec.Body.String(), tc.wantError) {
				t.Fatalf("veio %d %s, esperava %d com %q", rec.Code, rec.Body.String(), tc.wantStatus, tc.wantError)
			}
		})
	}
}
