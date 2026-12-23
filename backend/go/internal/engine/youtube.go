package engine

import (
	"fmt"
	"path/filepath"
	"strings"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers/sites"
)

// youtubePlan é o que o Add guarda de um link do YouTube: a leitura do yt-dlp (nome, formatos,
// vídeos da playlist) e as configurações vigentes, que decidem o nome e se o destino é pasta.
type youtubePlan struct {
	info     models.FileInfo
	settings sites.DownloadContext
}

// errYouTubeEmptySelection é o texto do Rust para uma playlist cuja seleção não casa nenhum vídeo.
var errYouTubeEmptySelection = fmt.Errorf("Nenhum arquivo selecionado da pasta pôde ser resolvido")

// youtubeSettings lê as configurações do YouTube e do proxy; sem elas valem as padrão.
func (s *Service) youtubeSettings() sites.DownloadContext {
	if pub, err := db.LoadPublicSettings(s.db); err == nil {
		return sites.DownloadContextFromSettings(pub)
	}
	return sites.DefaultDownloadContext()
}

// planYouTube lê o link pelo yt-dlp. Se o Capturador já leu este link, usa o que ele guardou (a
// leitura do YouTube demora vários segundos e o usuário acabou de esperar por ela).
func (s *Service) planYouTube(rawURL string) (downloadPlan, error) {
	settings := s.youtubeSettings()
	info, err := s.youtubeInfo(rawURL, settings)
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "YouTube",
		identity: identityKey("YouTube", rawURL),
		filename: info.Filename,
		size:     info.Size,
		folder:   info.IsFolder,
		youtube:  &youtubePlan{info: info, settings: settings},
	}, nil
}

// youtubeInfo devolve a leitura do link: do cache do Capturador ou do yt-dlp (e então a guarda).
func (s *Service) youtubeInfo(rawURL string, settings sites.DownloadContext) (models.FileInfo, error) {
	providerID := sites.ProviderID("YouTube")
	if cached, err := db.LoadCachedFileInfo(s.db, rawURL); err == nil && cached != nil && cached.ProviderID == providerID {
		return models.FileInfo{
			Filename: cached.Name, Size: cached.Size, DurationSecs: cached.DurationSecs, MimeType: cached.MimeType,
			IsFolder: cached.IsFolder, Children: cached.Children, ThumbnailURL: cached.ThumbnailURL,
			ChannelName: cached.ChannelName, ChannelThumbnailURL: cached.ChannelThumbnailURL,
		}, nil
	}
	info, err := sites.YouTubeProvider{}.InfoFor(rawURL, &settings)
	if err != nil {
		if sites.IsYouTubeAuthError(err.Error()) {
			return models.FileInfo{}, fmt.Errorf("%s", sites.YouTubeAuthMessage)
		}
		return models.FileInfo{}, fmt.Errorf("Falha ao obter informações do arquivo: %w", err)
	}
	_ = db.SaveCachedFileInfo(s.db, rawURL, providerID, info.Filename, info.Size, info.DurationSecs, info.MimeType,
		info.IsFolder, info.Children, info.ThumbnailURL, info.ChannelName, info.ChannelThumbnailURL)
	return info, nil
}

// shapeYouTube aplica ao plano o que o pedido escolheu: os vídeos marcados de uma playlist, ou o
// formato, o contêiner e o modo de saída (arquivo, ou pasta no Pack e nos capítulos) de um vídeo.
func shapeYouTube(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	plan := planned.youtube
	if plan == nil {
		return planned, nil
	}
	info := plan.info
	var err error
	if info.IsFolder {
		planned, err = shapeYouTubeCollection(planned, info, req)
	} else {
		planned = shapeYouTubeVideo(planned, info, plan.settings, req)
	}
	if err != nil {
		return downloadPlan{}, err
	}
	planned.identity = identityWith(planned.provider, req.URL, planned.folder, req.SelectedChildren)
	planned.meta = itemMeta{
		thumbnailURL: info.ThumbnailURL, channelName: info.ChannelName,
		channelThumbnailURL: info.ChannelThumbnailURL, durationSecs: info.DurationSecs,
	}
	return planned, nil
}

// shapeYouTubeCollection mantém numa playlist ou canal só os vídeos marcados (todos, sem marcas).
func shapeYouTubeCollection(planned downloadPlan, info models.FileInfo, req AddRequest) (downloadPlan, error) {
	var kept []models.FileChildInfo
	if info.Children != nil {
		want := make(map[string]bool, len(req.SelectedChildren))
		for _, link := range req.SelectedChildren {
			want[link] = true
		}
		for _, child := range *info.Children {
			if len(want) == 0 || (child.SourceURL != nil && want[*child.SourceURL]) {
				kept = append(kept, child)
			}
		}
	}
	if len(kept) == 0 {
		return downloadPlan{}, errYouTubeEmptySelection
	}
	planned.children = fileChildren(kept)
	planned.size = 0
	for _, child := range kept {
		planned.size += child.Size
	}
	planned.folder = true
	return planned, nil
}

// shapeYouTubeVideo ajusta um vídeo: o tamanho do formato escolhido, o nome com o contêiner
// escolhido, o nome digitado pelo usuário e a pasta (Pack e capítulos).
func shapeYouTubeVideo(planned downloadPlan, info models.FileInfo, settings sites.DownloadContext, req AddRequest) downloadPlan {
	job := sites.YouTubeProvider{}.NewJob(req.URL, req.SelectedChildren, settings)
	name := info.Filename
	switch {
	case job.SelectedExt != nil:
		name = strings.TrimSuffix(name, filepath.Ext(name)) + "." + *job.SelectedExt
	case job.SelectedMergeFormat != nil:
		name = strings.TrimSuffix(name, filepath.Ext(name)) + "." + *job.SelectedMergeFormat
	}
	var chosen []models.FileChildInfo
	if info.Children != nil {
		for _, child := range *info.Children {
			if len(req.SelectedChildren) == 0 || (child.SourceURL != nil && youtubeChildMatches(*child.SourceURL, req.SelectedChildren)) {
				chosen = append(chosen, child)
			}
		}
	}
	planned.children = fileChildren(chosen)
	if len(req.SelectedChildren) > 0 && len(chosen) > 0 && chosen[0].Size > 0 {
		planned.size = chosen[0].Size
	}
	if req.Filename != nil && *req.Filename != "" {
		name = customFilename(name, *req.Filename)
		planned.fixedName = true
	}
	if job.OutputIsFolder {
		// Pack e capítulos geram vários arquivos: o destino é uma pasta com o nome do vídeo.
		name = strings.TrimSuffix(name, filepath.Ext(name))
		planned.folder = true
	}
	planned.filename = name
	return planned
}

// youtubeChildMatches diz se a linha de formato é uma das marcadas: o mesmo link, ou o mesmo
// formato (ytdlp_format) mesmo com outras opções no fragmento.
func youtubeChildMatches(childURL string, selected []string) bool {
	childFormat := sites.YouTubeFragment(childURL, "ytdlp_format")
	for _, link := range selected {
		if link == childURL {
			return true
		}
		if format := sites.YouTubeFragment(link, "ytdlp_format"); format != "" && format == childFormat {
			return true
		}
	}
	return false
}

// customFilename aplica o nome digitado pelo usuário: tira os caracteres que o sistema de
// arquivos recusa e, se ele não digitou extensão, usa a do nome original.
func customFilename(original, custom string) string {
	cleaned := strings.TrimSpace(strings.Map(func(r rune) rune {
		if strings.ContainsRune("/\\:\x00<>|\"?*", r) {
			return -1
		}
		return r
	}, custom))
	if cleaned == "" {
		return original
	}
	if filepath.Ext(cleaned) == "" && filepath.Ext(original) != "" {
		return cleaned + filepath.Ext(original)
	}
	return cleaned
}

// fileChildren converte os filhos do file-info nos filhos que a lista da fila mostra.
func fileChildren(children []models.FileChildInfo) []FileChild {
	if len(children) == 0 {
		return nil
	}
	out := make([]FileChild, 0, len(children))
	for _, child := range children {
		pending := "pending"
		out = append(out, FileChild{
			Filename: child.Filename, Size: child.Size, MimeType: child.MimeType, Path: child.Path,
			SourceURL: child.SourceURL, BytesDownloaded: new(uint64), SpeedBps: new(uint64),
			EtaSecs: new(uint64), Status: &pending,
		})
	}
	return out
}
