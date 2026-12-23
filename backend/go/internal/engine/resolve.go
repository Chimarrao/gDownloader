package engine

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"gdownloader-go/internal/providers/sites"
	"gdownloader-go/internal/providers/sites/engines/onedriveengine"
	"gdownloader-go/internal/providers/sites/engines/pcloudengine"
)

// downloadPlan é o que a fila precisa antes de gravar o item.
// fetchURL é o endereço dos bytes. A URL guardada no item continua
// sendo a página que o usuário colou.
type downloadPlan struct {
	provider string
	identity string
	filename string
	size     uint64
	fetchURL string
	header   http.Header
	// folder marca uma lista: vários arquivos, cada um em files, gravados
	// dentro de uma pasta. O arquivo único deixa files vazio.
	folder bool
	files  []plannedFile
	// decrypt, quando preenchido, decifra o corpo baixado (Mega): recebe o corpo e a posição do
	// primeiro byte dentro do arquivo, e devolve o corpo em claro.
	decrypt bodyDecrypter
	// youtube guarda o que o Add leu de um vídeo, playlist ou canal do YouTube.
	youtube *youtubePlan
	// children, quando preenchido, são os filhos que a lista mostra (no YouTube vêm do file-info,
	// não de arquivos planejados).
	children []FileChild
	// fixedName diz que filename já é o nome final do item: vale mais que o nome do pedido.
	fixedName bool
	// meta é o que a lista mostra além do nome: miniatura, canal e duração.
	meta itemMeta
	// job, quando preenchido, entrega o download inteiro ao helper do Electron (AkiraBox, Katfile).
	job *helperJobPlan
	// acquire, quando preenchido, entrega a URL e os cabeçalhos do arquivo único só na hora de
	// baixar (TeraBox: salva na conta e pede o endereço). O plano do Add não o chama: preparar
	// tem efeito na conta do usuário.
	acquire fileAcquirer
	// failure é um erro adiado: o plano saiu com nome e tamanho (o link pode ser adicionado), mas
	// baixar agora é impossível (ex.: cota do Mega). Quem baixa devolve este erro na tentativa, e o
	// motor o trata como qualquer falha (aqui, RATE_LIMIT: tenta de novo mais tarde).
	failure error
}

// itemMeta são os dados de apresentação de um item (hoje só o YouTube preenche).
type itemMeta struct {
	thumbnailURL        *string
	channelName         *string
	channelThumbnailURL *string
	durationSecs        *uint64
}

// plannedFile é um arquivo dentro de uma pasta. pageURL é o link que a
// interface manda em selected_children; fetchURL é de onde os bytes saem.
// header viaja com o arquivo: o Gofile precisa do cookie em cada filho, e o
// PixelDrain deixa o mapa vazio. relPath, quando preenchido, é o caminho
// relativo dentro da pasta (a subpasta do MediaFire). open, quando preenchido,
// descobre a URL dos bytes na hora do Fetch: o href do MediaFire expira.
type plannedFile struct {
	name      string
	relPath   string
	size      uint64
	mime      string
	pageURL   string
	fetchURL  string
	header    http.Header
	open      func(context.Context, *http.Client) (string, error)
	resetHTML bool
	// decrypt decifra o corpo deste arquivo (ver downloadPlan.decrypt).
	decrypt bodyDecrypter
	// acquire prepara o arquivo na hora de gravar e devolve URL e cabeçalhos (ver downloadPlan.acquire).
	acquire fileAcquirer
}

// acquiredFile é um arquivo preparado para baixar. release devolve o que o preparo tomou emprestado
// (no TeraBox, apaga a cópia temporária da conta) e é chamado quando o arquivo termina, falha ou é
// cancelado.
type acquiredFile struct {
	url     string
	header  http.Header
	release func()
}

// fileAcquirer prepara um arquivo para baixar. Quem o chama deve usar `release` ao terminar.
type fileAcquirer func(ctx context.Context, client *http.Client) (acquiredFile, error)

// plan escolhe o primeiro provider cujo Matches aceita a URL e delega a
// resolução; links sem provider conhecido viram Direct HTTP usando a própria
// URL como fetchURL e identidade "direct_http".
func (s *Service) plan(ctx context.Context, rawURL string) (downloadPlan, error) {
	pixel := sites.PixelDrainProvider{}
	if pixel.Matches(rawURL) {
		return s.planPixelDrain(ctx, pixel, rawURL)
	}
	mediafire := sites.MediaFireProvider{}
	if mediafire.Matches(rawURL) {
		return s.planMediaFire(ctx, mediafire, rawURL)
	}
	drive := sites.GDriveProvider{}
	if drive.Matches(rawURL) {
		return s.planGoogleDrive(ctx, drive, rawURL)
	}
	onedrive := sites.SharePointProvider{}
	if onedrive.Matches(rawURL) {
		return s.planOneDrive(ctx, onedrive, rawURL)
	}
	if pcloudengine.Matches(rawURL) {
		return s.planPCloud(ctx, rawURL)
	}
	gofile := sites.GofileProvider{}
	if gofile.Matches(rawURL) {
		return s.planGofile(ctx, gofile, rawURL)
	}
	mega := sites.MegaProvider{}
	if mega.Matches(rawURL) {
		return s.planMega(ctx, mega, rawURL)
	}
	terabox := sites.TeraboxProvider{}
	if terabox.Matches(rawURL) {
		return s.planTerabox(ctx, terabox, rawURL)
	}
	if (sites.YouTubeProvider{}).Matches(rawURL) {
		return s.planYouTube(rawURL)
	}
	if akirabox := (sites.AkiraboxProvider{}); akirabox.Matches(rawURL) {
		return s.planAkirabox(ctx, akirabox, rawURL)
	}
	if katfile := (sites.KatfileProvider{}); katfile.Matches(rawURL) {
		return s.planKatfile(ctx, katfile, rawURL)
	}
	if sendnow := (sites.SendNowProvider{}); sendnow.Matches(rawURL) {
		return s.planSendNow(ctx, sendnow, rawURL)
	}
	if fichier := (sites.FichierProvider{}); fichier.Matches(rawURL) {
		return s.planFichier(ctx, fichier, rawURL)
	}
	if rapidgator := (sites.RapidgatorProvider{}); rapidgator.Matches(rawURL) {
		return s.planRapidgator(ctx, rapidgator, rawURL)
	}
	if transferit := (sites.TransferItProvider{}); transferit.Matches(rawURL) {
		return s.planTransferIt(ctx, transferit, rawURL)
	}
	if brfiles := (sites.BrfilesProvider{}); brfiles.Matches(rawURL) {
		return s.planBrfiles(ctx, brfiles, rawURL)
	}
	if brupload := (sites.BruploadProvider{}); brupload.Matches(rawURL) {
		return s.planBrupload(ctx, brupload, rawURL)
	}
	if moondl := (sites.MoonDLProvider{}); moondl.Matches(rawURL) {
		return s.planMoonDL(ctx, moondl, rawURL)
	}
	if drime := (sites.DrimeProvider{}); drime.Matches(rawURL) {
		return s.planDrime(ctx, drime, rawURL)
	}
	if archive := (sites.ArchiveProvider{}); archive.Matches(rawURL) {
		return s.planArchive(ctx, archive, rawURL)
	}
	return downloadPlan{
		provider: "Direct HTTP",
		identity: identityKey("Direct HTTP", rawURL),
		fetchURL: rawURL,
	}, nil
}

// planPixelDrain resolve um link do PixelDrain. /l/<id> vira pasta (a lista
// baixa arquivo por arquivo). /u/<id> continua um arquivo só, pela API.
func (s *Service) planPixelDrain(ctx context.Context, pixel sites.PixelDrainProvider, rawURL string) (downloadPlan, error) {
	if target := pixel.ParseTarget(rawURL); target != nil && target.Type == sites.PixelDrainList {
		return s.planPixelList(ctx, pixel, rawURL)
	}
	name, size, fetchURL, err := pixel.PlanDownload(
		ctx, nil, rawURL, s.apiBaseFor("pixeldrain.com"),
	)
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "PixelDrain",
		identity: identityKey("PixelDrain", rawURL),
		filename: name,
		size:     size,
		fetchURL: fetchURL,
	}, nil
}

// planMediaFire manda /folder/ para a lista recursiva. /file/ continua um
// arquivo só, com o href do botão resolvido neste plano.
func (s *Service) planMediaFire(ctx context.Context, mediafire sites.MediaFireProvider, rawURL string) (downloadPlan, error) {
	if mediafire.IsFolderURL(rawURL) {
		return s.planMediaFireFolder(ctx, mediafire, rawURL)
	}
	name, size, fetchURL, err := mediafire.PlanDownload(
		ctx, nil, rawURL, s.apiBaseFor("mediafire.com"),
	)
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "MediaFire",
		identity: identityKey("MediaFire", rawURL),
		filename: name,
		size:     size,
		fetchURL: fetchURL,
	}, nil
}

// planMediaFireFolder guarda a página de cada arquivo, não o href. open lê
// o botão na hora do Fetch. O caminho relativo vira a subpasta no disco.
func (s *Service) planMediaFireFolder(ctx context.Context, mediafire sites.MediaFireProvider, rawURL string) (downloadPlan, error) {
	apiBase := s.apiBaseFor("mediafire.com")
	folder, err := mediafire.ListFolder(ctx, nil, rawURL, apiBase)
	if err != nil {
		return downloadPlan{}, err
	}
	planned := downloadPlan{
		provider: "MediaFire",
		identity: identityKey("MediaFire", rawURL),
		filename: folder.Title,
		folder:   true,
	}
	for _, file := range folder.Files {
		pageURL := file.PageURL
		planned.files = append(planned.files, plannedFile{
			name: file.Name, relPath: file.Path, size: file.Size, mime: file.Mime, pageURL: pageURL,
			open: func(ctx context.Context, client *http.Client) (string, error) {
				return mediafire.OpenDownload(ctx, client, pageURL, apiBase)
			},
		})
		planned.size += file.Size
	}
	return planned, nil
}

// planOneDrive manda a pasta :f: para a lista com cookie anônimo. O arquivo
// público continua com ?download=1. Os dois compartilham o nome OneDrive.
func (s *Service) planOneDrive(ctx context.Context, onedrive sites.SharePointProvider, rawURL string) (downloadPlan, error) {
	if onedriveengine.Matches(rawURL) {
		return s.planOneDriveFolder(ctx, rawURL)
	}
	name, size, fetchURL, err := onedrive.PlanDownload(
		ctx, nil, rawURL, s.apiBaseFor(onedriveHostKey(rawURL)),
	)
	if err != nil {
		return downloadPlan{}, err
	}
	return downloadPlan{
		provider: "OneDrive",
		identity: identityKey("OneDrive", rawURL),
		filename: name,
		size:     size,
		fetchURL: fetchURL,
	}, nil
}

// planGofile consulta a API e monta o plano. Um arquivo só já sai com
// fetchURL e o cookie; a pasta deixa fetchURL vazio e a lista em files.
// Os files do arquivo único continuam preenchidos para a seleção poder
// transformá-lo em pasta. shapeGofile faz esse corte antes de gravar.
func (s *Service) planGofile(ctx context.Context, gofile sites.GofileProvider, rawURL string) (downloadPlan, error) {
	resolved, err := gofile.Resolve(ctx, nil, rawURL, s.apiBaseFor("gofile.io"))
	if err != nil {
		return downloadPlan{}, err
	}
	header := http.Header{}
	header.Set("Cookie", "accountToken="+resolved.Token)
	planned := downloadPlan{
		provider: "Gofile",
		identity: identityKey("Gofile", rawURL),
		filename: resolved.Title,
		folder:   resolved.Folder,
		header:   header,
	}
	for _, file := range resolved.Files {
		planned.files = append(planned.files, plannedFile{
			name: file.Name, size: file.Size, mime: file.Mime,
			pageURL: file.PageURL, fetchURL: file.FetchURL, header: header.Clone(),
		})
		planned.size += file.Size
	}
	if !resolved.Folder && len(resolved.Files) == 1 {
		planned.fetchURL = resolved.Files[0].FetchURL
	}
	return planned, nil
}

// setAPIBase aponta o host de um provider para um servidor de teste.
// Em produção o mapa fica vazio e a chamada vai ao site real.
func (s *Service) setAPIBase(host, base string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.apiBase == nil {
		s.apiBase = map[string]string{}
	}
	s.apiBase[host] = base
}

// apiBaseFor devolve o servidor substituto configurado por setAPIBase para o
// host; mapa nil ou host ausente devolve vazio para o provider usar a API real.
func (s *Service) apiBaseFor(host string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.apiBase == nil {
		return ""
	}
	return s.apiBase[host]
}

// onedriveHostKey escolhe o host de API do OneDrive/SharePoint: 1drv.ms fica
// como está, subdomínios sharepoint.com são preservados e o restante cai em
// onedrive.live.com.
func onedriveHostKey(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "onedrive.live.com"
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case host == "1drv.ms":
		return "1drv.ms"
	case strings.HasSuffix(host, "sharepoint.com"):
		return host
	default:
		return "onedrive.live.com"
	}
}
