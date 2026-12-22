package engine

import (
	"testing"
)

func TestSubmitCaptchaDevolveParaAFila(t *testing.T) {
	service := New(openEngineDB(t), 1)
	service.seed(Item{
		ID: "c1", URL: "https://exemplo/arquivo", Provider: "Direct HTTP",
		Filename: "a.bin", DestPath: t.TempDir() + "/a.bin",
		Status: "waiting_captcha", TorRequired: true,
	})
	if err := service.SubmitCaptcha("c1", "token-123"); err != nil {
		t.Fatal(err)
	}
	got := mustItem(t, service, "c1")
	if got.CaptchaToken == nil || *got.CaptchaToken != "token-123" {
		t.Fatalf("token: %+v", got.CaptchaToken)
	}
	if got.Status != "pending" {
		t.Fatalf("status: %s", got.Status)
	}
	if got.CaptchaType != nil || got.RetryAt != nil {
		t.Fatalf("captcha antigo ficou: %+v", got)
	}
	if err := service.SubmitCaptcha("nao-existe", "x"); err == nil {
		t.Fatal("id ausente deveria falhar")
	}
}

func TestTokenDeCaptchaNoFragmento(t *testing.T) {
	token := "abc"
	if got := withCaptchaToken("https://exemplo/a#velho", &token); got != "https://exemplo/a#captcha_token=abc" {
		t.Fatalf("url: %s", got)
	}
	if got := withCaptchaToken("https://exemplo/a", nil); got != "https://exemplo/a" {
		t.Fatalf("sem token: %s", got)
	}
	kept := "https://www.mediafire.com/folder/raiz#sub"
	if got := withCaptchaToken(kept, nil); got != kept {
		t.Fatalf("fragmento sem token: %s", got)
	}
}
