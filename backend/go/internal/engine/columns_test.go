package engine

import (
	"context"
	"testing"
)

func TestGravaELeTodasAsColunasDoRust(t *testing.T) {
	database := openEngineDB(t)
	mime := "video/mp4"
	childPath := "a/foto.bin"
	status := "complete"
	user := "alguem"
	duration := uint64(12)
	retryAt := uint64(99)
	captcha := "recaptcha2"
	sitekey := "chave"
	page := "https://exemplo/captcha"
	token := "tok"
	thumb := "https://img/t"
	thumbData := "data:image/jpeg;base64,aaa"
	channel := "Canal"
	channelThumb := "https://img/c"
	hash := ExpectedHash{Algorithm: "sha256", Value: "abc"}
	route := NetworkRoute{Mode: "proxy", Isolated: true, ProxyHost: "127.0.0.1", ProxyPort: 9050, ProxyUsername: &user}
	item := Item{
		ID: "dl-colunas", URL: "https://exemplo/a", Provider: "PixelDrain", IdentityKey: "pixeldrain::https://exemplo/a::file::",
		Filename: "foto.bin", DestPath: "/tmp/foto.bin", Size: 10, Status: "paused", BytesDownloaded: 4,
		DurationSecs: &duration, IsFolder: true,
		Children:   []FileChild{{Filename: "foto.bin", Size: 10, MimeType: &mime, Path: &childPath, Status: &status}},
		RetryCount: 2, MaxRetries: 5, SpeedLimitKib: 128, ParallelParts: 4,
		SelectedChildren: []string{"https://exemplo/a?file=1"},
		ExpectedHash:     &hash, RetryAt: &retryAt,
		CaptchaType: &captcha, CaptchaSiteKey: &sitekey, CaptchaPageURL: &page, CaptchaToken: &token,
		Priority: 3, CreatedAt: 10, Pinned: true,
		NetworkRoute: &route,
		ThumbnailURL: &thumb, ThumbnailData: &thumbData,
		ChannelName: &channel, ChannelThumbnailURL: &channelThumb,
		AutoTorOnLimit: true, TorRequired: true,
	}
	if err := Save(context.Background(), database, item); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE downloads SET package_id = 'pkg-1' WHERE id = ?`, item.ID); err != nil {
		t.Fatal(err)
	}
	item.BytesDownloaded = 6
	if err := Save(context.Background(), database, item); err != nil {
		t.Fatal(err)
	}
	got, err := loadStored(context.Background(), database, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.PackageID == nil || *got.PackageID != "pkg-1" {
		t.Fatalf("package_id apagado: %+v", got.PackageID)
	}
	if got.RetryCount != 2 || got.RetryAt == nil || *got.RetryAt != 99 {
		t.Fatalf("retry: %+v", got)
	}
	if len(got.Children) != 1 || got.Children[0].MimeType == nil || *got.Children[0].MimeType != mime {
		t.Fatalf("filhos: %+v", got.Children)
	}
	if got.ExpectedHash == nil || got.ExpectedHash.Algorithm != "sha256" || got.ExpectedHash.Value != "abc" {
		t.Fatalf("hash: %+v", got.ExpectedHash)
	}
	if got.NetworkRoute == nil || got.NetworkRoute.ProxyHost != "127.0.0.1" || !got.NetworkRoute.Isolated {
		t.Fatalf("rota: %+v", got.NetworkRoute)
	}
	if got.CaptchaToken == nil || *got.CaptchaToken != token || got.ChannelName == nil || *got.ChannelName != channel {
		t.Fatalf("captcha/canal: %+v", got)
	}
	if !got.TorRequired || !got.AutoTorOnLimit || got.BytesDownloaded != 6 {
		t.Fatalf("flags: %+v", got)
	}
}
