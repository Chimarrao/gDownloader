package engine

import (
	"context"
	"net/http"

	"gdownloader-go/internal/providers/sites"
)

// planAkirabox lê nome e tamanho pelo helper do navegador. O download inteiro é do helper (ver
// helperjob.go).
func (s *Service) planAkirabox(ctx context.Context, akirabox sites.AkiraboxProvider, rawURL string) (downloadPlan, error) {
	info, err := akirabox.FileInfo(ctx, rawURL)
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "AkiraBox", identity: identityKey("AkiraBox", rawURL), filename: info.Filename, size: info.Size,
		job: &helperJobPlan{job: sites.AkiraboxJob, sourceURL: rawURL},
	}, nil
}

// planKatfile lê a página do arquivo (HTTP simples). O download inteiro, com captcha e espera por
// IP, é do helper do navegador.
func (s *Service) planKatfile(ctx context.Context, katfile sites.KatfileProvider, rawURL string) (downloadPlan, error) {
	info, err := katfile.FileInfo(ctx, (*http.Client)(nil), rawURL, s.apiBaseFor("katfile"))
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "Katfile", identity: identityKey("Katfile", rawURL), filename: info.Filename, size: info.Size,
		job: &helperJobPlan{job: sites.KatfileJob, sourceURL: rawURL},
	}, nil
}
