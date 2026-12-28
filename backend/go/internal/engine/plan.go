package engine

import (
	"context"

	"gdownloader-go/internal/providers/sites"
	"gdownloader-go/internal/providers/sites/engines/pcloudengine"
)

// planner liga o reconhecimento de um link ao jeito de planejá-lo (ler nome, tamanho, pasta...).
type planner struct {
	matches func(rawURL string) bool
	plan    func(s *Service, ctx context.Context, rawURL string) (downloadPlan, error)
}

// planners é a lista de sites na ordem em que o link é testado; o primeiro que reconhece vence.
var planners = []planner{
	{sites.PixelDrainProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planPixelDrain(ctx, sites.PixelDrainProvider{}, u)
	}},
	{sites.MediaFireProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planMediaFire(ctx, sites.MediaFireProvider{}, u)
	}},
	{sites.GDriveProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planGoogleDrive(ctx, sites.GDriveProvider{}, u)
	}},
	{sites.SharePointProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planOneDrive(ctx, sites.SharePointProvider{}, u)
	}},
	{pcloudengine.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planPCloud(ctx, u)
	}},
	{sites.GofileProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planGofile(ctx, sites.GofileProvider{}, u)
	}},
	{sites.MegaProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planMega(ctx, sites.MegaProvider{}, u)
	}},
	{sites.TeraboxProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planTerabox(ctx, sites.TeraboxProvider{}, u)
	}},
	{sites.YouTubeProvider{}.Matches, func(s *Service, _ context.Context, u string) (downloadPlan, error) {
		return s.planYouTube(u)
	}},
	{sites.AkiraboxProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planAkirabox(ctx, sites.AkiraboxProvider{}, u)
	}},
	{sites.KatfileProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planKatfile(ctx, sites.KatfileProvider{}, u)
	}},
	{sites.SendNowProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planSendNow(ctx, sites.SendNowProvider{}, u)
	}},
	{sites.FichierProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planFichier(ctx, sites.FichierProvider{}, u)
	}},
	{sites.RapidgatorProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planRapidgator(ctx, sites.RapidgatorProvider{}, u)
	}},
	{sites.TransferItProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planTransferIt(ctx, sites.TransferItProvider{}, u)
	}},
	{sites.BrfilesProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planBrfiles(ctx, sites.BrfilesProvider{}, u)
	}},
	{sites.BruploadProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planBrupload(ctx, sites.BruploadProvider{}, u)
	}},
	{sites.MoonDLProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planMoonDL(ctx, sites.MoonDLProvider{}, u)
	}},
	{sites.DrimeProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planDrime(ctx, sites.DrimeProvider{}, u)
	}},
	{sites.ArchiveProvider{}.Matches, func(s *Service, ctx context.Context, u string) (downloadPlan, error) {
		return s.planArchive(ctx, sites.ArchiveProvider{}, u)
	}},
}

// plan escolhe o primeiro site cujo Matches aceita a URL e delega a leitura do link a ele; link de
// site desconhecido vira Direct HTTP: a própria URL é o endereço do arquivo.
func (s *Service) plan(ctx context.Context, rawURL string) (downloadPlan, error) {
	for _, candidate := range planners {
		if candidate.matches(rawURL) {
			return candidate.plan(s, ctx, rawURL)
		}
	}
	return downloadPlan{
		provider: "Direct HTTP",
		identity: identityKey("Direct HTTP", rawURL),
		fetchURL: rawURL,
	}, nil
}
