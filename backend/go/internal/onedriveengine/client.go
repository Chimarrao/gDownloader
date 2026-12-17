package onedriveengine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// userAgent é o User-Agent de navegador enviado em todas as requisições ao
// SharePoint (bootstrap do link, API REST e download).
const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// ChildInfo é um arquivo (nunca pasta) já achatado da árvore recursiva, com
// Path relativo à raiz do compartilhamento (preserva subpastas pra UI montar a
// árvore, mesma convenção de DownloadChild.path no resto do app) e SourceURL =
// caminho server-relative completo (estável, usado tanto pra selectedChildren
// quanto pra montar a URL de download depois). As tags JSON em camelCase são
// o formato lido pelo frontend.
type ChildInfo struct {
	Filename  string `json:"filename"`
	Size      uint64 `json:"size"`
	IsFolder  bool   `json:"isFolder"`
	Path      string `json:"path"`
	SourceURL string `json:"sourceUrl"`
}

// Matches reconhece especificamente o formato de link de COMPARTILHAMENTO
// (/:f:/...), não a URL de navegação crua (.../_layouts/15/onedrive.aspx) —
// essa última não funciona como ponto de entrada porque exige o cookie
// anônimo que só o link de compartilhamento concede.
func Matches(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if !strings.Contains(host, "sharepoint.com") {
		return false
	}
	return strings.Contains(u.Path, "/:f:/")
}

// newClient cria um http.Client com cookie jar próprio (para guardar o FedAuth
// anônimo obtido no bootstrap) e timeout de 120 segundos por requisição.
func newClient() (*http.Client, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &http.Client{Jar: jar, Timeout: 120 * time.Second}, nil
}

// bootstrap visita o link de compartilhamento (concede o FedAuth anônimo no
// cookie jar do client) e extrai, da URL final pós-redirect, o site base
// (https://host/personal/<user>) e o caminho server-relative da pasta raiz
// (query param "id=", já vem url-decoded pelo parser do Go).
func bootstrap(client *http.Client, shareURL string) (siteBase string, rootPath string, err error) {
	req, err := http.NewRequest("GET", shareURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("falha ao abrir o link do OneDrive: %w", err)
	}
	defer resp.Body.Close()

	final := resp.Request.URL
	id := final.Query().Get("id")
	if id == "" {
		return "", "", fmt.Errorf("não foi possível identificar a pasta compartilhada — o link pode exigir login (use o link de compartilhamento público, não a URL de navegação do OneDrive)")
	}
	segs := strings.Split(strings.Trim(final.Path, "/"), "/")
	if len(segs) < 2 || segs[0] != "personal" {
		return "", "", fmt.Errorf("formato de site OneDrive-for-Business inesperado")
	}
	siteBase = fmt.Sprintf("%s://%s/personal/%s", final.Scheme, final.Host, segs[1])
	return siteBase, id, nil
}

// spListResponse modela o JSON verbose (OData) da listagem do SharePoint.
// Length vem como STRING no OData clássico (serializa Edm.Int64 como texto
// pra não perder precisão em JS): unmarshal direto pra uint64 falhava com
// "cannot unmarshal string into ... Length of type uint64".
type spListResponse struct {
	D struct {
		Results []struct {
			Name              string `json:"Name"`
			ServerRelativeUrl string `json:"ServerRelativeUrl"`
			Length            string `json:"Length"`
		} `json:"results"`
	} `json:"d"`
}

// parseSPLength converte o campo Length (string do OData) em uint64; texto
// vazio, negativo ou inválido vira 0 em vez de abortar a listagem.
func parseSPLength(s string) uint64 {
	n, _ := strconv.ParseUint(s, 10, 64)
	return n
}

// apiGet chama a API REST do SharePoint com Accept application/json;odata=verbose
// (o client já carrega o cookie FedAuth anônimo obtido no bootstrap), recusa
// status >= 400 e decodifica a resposta OData em spListResponse.
func apiGet(client *http.Client, siteBase, endpoint string) (*spListResponse, error) {
	req, err := http.NewRequest("GET", siteBase+endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json;odata=verbose")
	req.Header.Set("User-Agent", userAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("SharePoint API HTTP %d", resp.StatusCode)
	}
	var out spListResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("resposta inesperada da API do SharePoint: %w", err)
	}
	return &out, nil
}

// listRecursive percorre a árvore inteira (arquivos + subpastas) a partir de
// relPath, achatando tudo em arquivos com Path relativo a rootBase e pulando a
// pasta de sistema Forms que o SharePoint cria em bibliotecas de documentos.
func listRecursive(client *http.Client, siteBase, relPath, rootBase string) ([]ChildInfo, error) {
	// PathEscape (não QueryEscape): o valor vai dentro de um segmento de PATH
	// ("GetFolderByServerRelativeUrl('<aqui>')"), onde espaço precisa virar
	// %20 — QueryEscape usa '+' pra espaço (convenção de query string), que o
	// parser de URL do SharePoint não interpreta como espaço nesse contexto
	// (bug real encontrado ao testar: retornava 0 arquivos sem erro nenhum).
	enc := url.PathEscape(relPath)
	var out []ChildInfo

	filesResp, err := apiGet(client, siteBase, fmt.Sprintf("/_api/web/GetFolderByServerRelativeUrl('%s')/Files", enc))
	if err != nil {
		return nil, err
	}
	for _, f := range filesResp.D.Results {
		rel := strings.TrimPrefix(f.ServerRelativeUrl, rootBase+"/")
		out = append(out, ChildInfo{
			Filename:  f.Name,
			Size:      parseSPLength(f.Length),
			IsFolder:  false,
			Path:      rel,
			SourceURL: f.ServerRelativeUrl,
		})
	}

	foldersResp, err := apiGet(client, siteBase, fmt.Sprintf("/_api/web/GetFolderByServerRelativeUrl('%s')/Folders", enc))
	if err != nil {
		return nil, err
	}
	for _, sub := range foldersResp.D.Results {
		// SharePoint sempre inclui uma subpasta de sistema "Forms" (metadados
		// de lista) em bibliotecas de documentos — nunca é conteúdo real.
		if strings.HasSuffix(sub.ServerRelativeUrl, "/Forms") {
			continue
		}
		children, err := listRecursive(client, siteBase, sub.ServerRelativeUrl, rootBase)
		if err != nil {
			return nil, err
		}
		out = append(out, children...)
	}
	return out, nil
}

// FileInfo resolve nome da pasta raiz + lista completa e achatada de arquivos
// (com tamanho total), usada pela prévia no Capturador de Links e pelo
// file-info do motor.
func FileInfo(rawURL string) (name string, totalSize uint64, children []ChildInfo, err error) {
	client, err := newClient()
	if err != nil {
		return "", 0, nil, err
	}
	siteBase, rootPath, err := bootstrap(client, rawURL)
	if err != nil {
		return "", 0, nil, err
	}
	children, err = listRecursive(client, siteBase, rootPath, rootPath)
	if err != nil {
		return "", 0, nil, err
	}
	for _, c := range children {
		totalSize += c.Size
	}
	segs := strings.Split(strings.TrimRight(rootPath, "/"), "/")
	name = "OneDrive"
	if len(segs) > 0 && segs[len(segs)-1] != "" {
		name = segs[len(segs)-1]
	}
	return name, totalSize, children, nil
}
