package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"gdownloader-go/internal/models"
)

// TeraboxProvider reconhece e lista links do TeraBox (terabox.com, terabox.app, 1024tera.com).
// A listagem e o download dependem da sessão do app (ver terabox_helper.go): sem o helper do
// Electron nada é possível, porque o site pede verificação a visitantes.
//
// Os arquivos do pacote: terabox.go lista o link, terabox_helper.go fala com o helper e entrega
// o arquivo pronto para o motor (engine/terabox.go).
type TeraboxProvider struct{}

// Matches diz se a URL é de um link de compartilhamento do TeraBox.
func (p TeraboxProvider) Matches(rawURL string) bool {
	return teraboxMatches(rawURL)
}

// TeraboxFile é um arquivo dentro de uma pasta compartilhada. SourceURL é o link individual
// dele: a interface o devolve em selected_children e o helper o usa para achar o arquivo.
type TeraboxFile struct {
	Name      string
	Path      string
	SourceURL string
	Size      uint64
}

// TeraboxListing é o conteúdo de um link: um arquivo (Name, Size) ou uma pasta (Files).
type TeraboxListing struct {
	Name   string
	Size   uint64
	Folder bool
	Files  []TeraboxFile
}

// teraboxListingReply é a resposta da ação terabox_file_info. Os nomes dos campos são os que o
// helper já usava com o Rust (a raiz em snake_case, os filhos em camelCase).
type teraboxListingReply struct {
	Filename string `json:"filename"`
	Size     uint64 `json:"size"`
	IsFolder bool   `json:"is_folder"`
	Children []struct {
		Filename  string `json:"filename"`
		Size      uint64 `json:"size"`
		Path      string `json:"path"`
		SourceURL string `json:"sourceUrl"`
	} `json:"children"`
}

// Listar uma pasta grande leva dezenas de segundos, e o mesmo link é pedido várias vezes seguidas
// (o Capturador, o Add e cada tentativa do download). A resposta vale alguns minutos.
const teraboxListingTTL = 10 * time.Minute

var (
	teraboxListingMu    sync.Mutex
	teraboxListingCache = map[string]teraboxCachedListing{}
)

type teraboxCachedListing struct {
	listing TeraboxListing
	at      time.Time
}

// List lê o link pelo helper. O lock segura quem chega junto: o helper só atende uma navegação
// por vez, e assim o segundo pedido já encontra a resposta do primeiro no cache.
func (p TeraboxProvider) List(ctx context.Context, rawURL string) (TeraboxListing, error) {
	teraboxListingMu.Lock()
	defer teraboxListingMu.Unlock()
	if cached, found := teraboxListingCache[rawURL]; found && time.Since(cached.at) < teraboxListingTTL {
		return cached.listing, nil
	}
	reply, err := teraboxHelperAction(ctx, map[string]any{"action": "terabox_file_info", "url": rawURL}, teraboxInfoTimeout)
	if err != nil {
		return TeraboxListing{}, err
	}
	listing, err := parseTeraboxListing(reply)
	if err != nil {
		return TeraboxListing{}, err
	}
	teraboxListingCache[rawURL] = teraboxCachedListing{listing: listing, at: time.Now()}
	return listing, nil
}

// parseTeraboxListing converte a resposta do helper, deixando os nomes seguros para o disco.
func parseTeraboxListing(reply []byte) (TeraboxListing, error) {
	var parsed teraboxListingReply
	if err := json.Unmarshal(reply, &parsed); err != nil {
		return TeraboxListing{}, fmt.Errorf("Resposta inválida do helper do TeraBox: %v", err)
	}
	fallback := "arquivo_terabox"
	if parsed.IsFolder {
		fallback = "pasta_terabox"
	}
	listing := TeraboxListing{Name: safeDiskName(parsed.Filename, fallback), Size: parsed.Size, Folder: parsed.IsFolder}
	for _, child := range parsed.Children {
		listing.Files = append(listing.Files, TeraboxFile{
			Name:      safeDiskName(child.Filename, "arquivo_terabox"),
			Path:      teraboxSafePath(child.Path, child.Filename),
			SourceURL: child.SourceURL,
			Size:      child.Size,
		})
	}
	if listing.Folder && len(listing.Files) == 0 {
		return TeraboxListing{}, fmt.Errorf("Compartilhamento do TeraBox vazio")
	}
	return listing, nil
}

// teraboxSafePath deixa cada pedaço do caminho relativo seguro para o disco. O caminho vazio
// cai no nome do arquivo.
func teraboxSafePath(path, filename string) string {
	if strings.TrimSpace(path) == "" {
		path = filename
	}
	parts := strings.Split(path, "/")
	safe := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			safe = append(safe, safeDiskName(part, "arquivo_terabox"))
		}
	}
	return strings.Join(safe, "/")
}

// FileInfo descreve o link para o Capturador: pasta com um filho por arquivo, ou arquivo único.
func (p TeraboxProvider) FileInfo(ctx context.Context, rawURL string) (models.FileInfo, error) {
	listing, err := p.List(ctx, rawURL)
	if err != nil {
		return models.FileInfo{}, err
	}
	info := models.FileInfo{Filename: listing.Name, Size: listing.Size, IsFolder: listing.Folder}
	if !listing.Folder {
		return info, nil
	}
	children := make([]models.FileChildInfo, 0, len(listing.Files))
	for _, file := range listing.Files {
		path, source := file.Path, file.SourceURL
		children = append(children, models.FileChildInfo{Filename: file.Name, Size: file.Size, Path: &path, SourceURL: &source})
	}
	info.Children = &children
	return info, nil
}
