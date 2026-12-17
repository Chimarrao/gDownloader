package pcloudengine

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// userAgent é o User-Agent de navegador enviado à página publicada, à API e ao
// download do pCloud.
const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// Matches reconhece links públicos do pCloud (u.pcloud.link ou my.pcloud.com,
// ambos usados pra link de compartilhamento) no formato .../publink/show?code=<code>.
func Matches(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if !strings.Contains(host, "pcloud.link") && !strings.Contains(host, "pcloud.com") {
		return false
	}
	return strings.Contains(u.Path, "/publink/show") && u.Query().Get("code") != ""
}

// extractCode lê o parâmetro code do link público do pCloud e devolve erro
// quando ele falta (link sem código de compartilhamento).
func extractCode(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	code := u.Query().Get("code")
	if code == "" {
		return "", fmt.Errorf("link do pCloud sem código de compartilhamento")
	}
	return code, nil
}

// ChildInfo é um arquivo achatado da árvore do publink, com Path relativo à
// raiz (preserva subpastas) e SourceURL = fileid numérico em string (usado na
// seleção e para pedir o link de download). As tags JSON em camelCase são o
// formato lido pelo frontend.
type ChildInfo struct {
	Filename  string `json:"filename"`
	Size      uint64 `json:"size"`
	IsFolder  bool   `json:"isFolder"`
	Path      string `json:"path"`
	SourceURL string `json:"sourceUrl"` // aqui: o fileid como string
}

// pcloudItem espelha o shape de cada entrada em publinkData.metadata.contents
// (e recursivamente dentro de si mesma via Contents).
type pcloudItem struct {
	Name     string       `json:"name"`
	IsFolder bool         `json:"isfolder"`
	FileID   int64        `json:"fileid"`
	Size     uint64       `json:"size"`
	Contents []pcloudItem `json:"contents"`
}

// publinkData é o objeto embutido no HTML da página pública: Result 0 indica
// sucesso e Metadata traz o nome da pasta raiz, a flag de pasta e Contents.
type publinkData struct {
	Result   int `json:"result"`
	Metadata struct {
		Name     string       `json:"name"`
		IsFolder bool         `json:"isfolder"`
		Contents []pcloudItem `json:"contents"`
	} `json:"metadata"`
}

// publinkDataRe captura o objeto JS `var publinkData = {...};` no HTML da
// página; o (?s) deixa o ponto atravessar linhas e o grupo 1 é o JSON.
var publinkDataRe = regexp.MustCompile(`(?s)var publinkData\s*=\s*(\{.*?\});`)

// publinkPageBase, downloadAPIBase e downloadScheme são as pontas fixas da
// página/API pública do pCloud; ficam em variáveis só para os testes apontarem
// para um servidor local, com os mesmos valores https em produção.
var (
	publinkPageBase = "https://u.pcloud.link/publink/show"
	downloadAPIBase = "https://api.pcloud.com/getpublinkdownload"
	downloadScheme  = "https"
)

// fetchPublinkData baixa a página pública do link (publinkPageBase?code=...),
// extrai o bloco `var publinkData = {...}` do HTML e o decodifica; falha
// quando o bloco não existe, o JSON é inválido ou result != 0 (link inválido
// ou expirado).
func fetchPublinkData(code string) (*publinkData, error) {
	pageURL := fmt.Sprintf("%s?code=%s", publinkPageBase, url.QueryEscape(code))
	req, err := http.NewRequest("GET", pageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("falha ao acessar o link do pCloud: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	match := publinkDataRe.FindSubmatch(body)
	if match == nil {
		return nil, fmt.Errorf("não foi possível ler os dados da pasta do pCloud (link inválido ou expirado)")
	}
	var data publinkData
	if err := json.Unmarshal(match[1], &data); err != nil {
		return nil, fmt.Errorf("resposta inesperada do pCloud: %w", err)
	}
	if data.Result != 0 {
		return nil, fmt.Errorf("pCloud recusou o link (código de erro %d)", data.Result)
	}
	return &data, nil
}

// flattenItems percorre recursivamente os contents do publink acumulando o
// prefixo de pastas em Path e devolve só arquivos, com SourceURL = fileid em
// string e o tamanho informado; pastas não entram na lista, só seus filhos.
func flattenItems(items []pcloudItem, prefix string) []ChildInfo {
	var out []ChildInfo
	for _, item := range items {
		relPath := item.Name
		if prefix != "" {
			relPath = prefix + "/" + item.Name
		}
		if item.IsFolder {
			out = append(out, flattenItems(item.Contents, relPath)...)
			continue
		}
		out = append(out, ChildInfo{
			Filename:  item.Name,
			Size:      item.Size,
			IsFolder:  false,
			Path:      relPath,
			SourceURL: fmt.Sprintf("%d", item.FileID),
		})
	}
	return out
}

// FileInfo resolve nome da pasta raiz + lista completa e achatada de arquivos
// (com tamanho total), usada pela prévia no Capturador de Links; falha com
// "pasta do pCloud vazia" quando o publink não tem nenhum arquivo.
func FileInfo(rawURL string) (name string, totalSize uint64, children []ChildInfo, err error) {
	code, err := extractCode(rawURL)
	if err != nil {
		return "", 0, nil, err
	}
	data, err := fetchPublinkData(code)
	if err != nil {
		return "", 0, nil, err
	}
	children = flattenItems(data.Metadata.Contents, "")
	if len(children) == 0 {
		return "", 0, nil, fmt.Errorf("pasta do pCloud vazia")
	}
	var total uint64
	for _, c := range children {
		total += c.Size
	}
	name = data.Metadata.Name
	if name == "" {
		name = "pCloud"
	}
	return name, total, children, nil
}

// resolveDownloadURL consulta a API pública getpublinkdownload para obter a
// URL real (com token temporário) de um arquivo do link compartilhado:
// devolve downloadScheme://hosts[0]path, ou erro se result != 0 / sem hosts.
func resolveDownloadURL(code string, fileID string) (string, error) {
	api := fmt.Sprintf("%s?code=%s&fileid=%s", downloadAPIBase, url.QueryEscape(code), url.QueryEscape(fileID))
	req, err := http.NewRequest("GET", api, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("falha ao resolver link de download do pCloud: %w", err)
	}
	defer resp.Body.Close()
	var out struct {
		Result int      `json:"result"`
		Path   string   `json:"path"`
		Hosts  []string `json:"hosts"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("resposta inválida do pCloud: %w", err)
	}
	if out.Result != 0 || len(out.Hosts) == 0 {
		return "", fmt.Errorf("pCloud recusou gerar o link de download (código %d)", out.Result)
	}
	return downloadScheme + "://" + out.Hosts[0] + out.Path, nil
}
