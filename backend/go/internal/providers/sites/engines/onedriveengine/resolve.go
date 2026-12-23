package onedriveengine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"

	"gdownloader-go/internal/models"
)

// Resolved é a pasta :f: pronta para a fila gravar. Cookie é o FedAuth
// anônimo que o SharePoint solta ao abrir o link de compartilhamento; o
// download.aspx sem ele cai no login. Arquivo público (?download=1) não
// passa por aqui.
type Resolved struct {
	Name   string
	Size   uint64
	Cookie string
	Files  []ResolvedFile
}

// ResolvedFile é um arquivo achatado. PageURL é o caminho no servidor
// (o sourceUrl que a interface devolve na seleção). FetchURL só entrega
// bytes se o pedido levar o Cookie. Path conserva a subpasta.
type ResolvedFile struct {
	Name     string
	Size     uint64
	Path     string
	PageURL  string
	FetchURL string
}

// Resolve lista a pasta :f: . apiBase vazio usa GDL_ONEDRIVE_API e, sem os
// dois, o host do link. Não faz login: URL de navegação e qualquer link que
// não seja :f: são recusados.
func Resolve(ctx context.Context, client *http.Client, rawURL, apiBase string) (Resolved, error) {
	if !Matches(rawURL) {
		return Resolved{}, fmt.Errorf("link não é pasta compartilhada do OneDrive")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return Resolved{}, err
	}
	shareURL, err := rewriteShareURL(rawURL, apiBase)
	if err != nil {
		return Resolved{}, err
	}
	client, err = ensureJar(client)
	if err != nil {
		return Resolved{}, err
	}
	siteBase, rootPath, err := bootstrap(client, shareURL)
	if err != nil {
		return Resolved{}, err
	}
	children, err := listRecursive(client, siteBase, rootPath, rootPath)
	if err != nil {
		return Resolved{}, err
	}
	cookie, err := cookieHeader(client.Jar, siteBase)
	if err != nil {
		return Resolved{}, err
	}
	return resolvedFrom(siteBase, rootPath, cookie, children), nil
}

// Info é o /file-info da pasta :f:. O nome da pasta é o último segmento do
// caminho, como o sidecar já devolvia. Filho traz path e sourceUrl para a
// seleção.
func Info(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	resolved, err := Resolve(ctx, client, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	children := make([]models.FileChildInfo, 0, len(resolved.Files))
	for _, file := range resolved.Files {
		path := file.Path
		source := file.PageURL
		children = append(children, models.FileChildInfo{
			Filename:  file.Name,
			Size:      file.Size,
			Path:      &path,
			SourceURL: &source,
		})
	}
	return models.FileInfo{
		Filename: resolved.Name,
		Size:     resolved.Size,
		IsFolder: true,
		Children: &children,
	}, nil
}

// resolvedFrom monta o plano a partir da árvore já listada. O link de cada
// arquivo aponta para download.aspx no mesmo site que concedeu o cookie.
func resolvedFrom(siteBase, rootPath, cookie string, children []ChildInfo) Resolved {
	files := make([]ResolvedFile, 0, len(children))
	var size uint64
	for _, child := range children {
		size += child.Size
		files = append(files, ResolvedFile{
			Name:     child.Filename,
			Size:     child.Size,
			Path:     child.Path,
			PageURL:  child.SourceURL,
			FetchURL: siteBase + "/_layouts/15/download.aspx?SourceUrl=" + url.PathEscape(child.SourceURL),
		})
	}
	return Resolved{Name: folderDisplayName(rootPath), Size: size, Cookie: cookie, Files: files}
}

// rewriteShareURL troca só esquema e host pelo servidor de teste. O caminho
// :f: e a query ficam. Sem base, a chamada vai ao host do link.
func rewriteShareURL(rawURL, apiBase string) (string, error) {
	base := oneDriveBase(apiBase)
	if base == "" {
		return rawURL, nil
	}
	page, err := url.Parse(rawURL)
	if err != nil || page.Host == "" {
		return "", fmt.Errorf("URL da pasta OneDrive inválida")
	}
	replacement, err := url.Parse(base)
	if err != nil || replacement.Host == "" {
		return "", fmt.Errorf("base do OneDrive inválida")
	}
	if replacement.Scheme == "" {
		replacement.Scheme = "http"
	}
	page.Scheme = replacement.Scheme
	page.Host = replacement.Host
	return page.String(), nil
}

// oneDriveBase escolhe o host. O teste passa apiBase; o e2e usa
// GDL_ONEDRIVE_API. Sem os dois, a chamada vai ao host do link.
func oneDriveBase(apiBase string) string {
	base := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(os.Getenv("GDL_ONEDRIVE_API")), "/")
	}
	return base
}

// ensureJar devolve um cliente com pote de cookies. Sem ele o FedAuth do
// redirect se perde e a API responde como se o link exigisse login.
func ensureJar(client *http.Client) (*http.Client, error) {
	if client != nil && client.Jar != nil {
		return client, nil
	}
	if client == nil {
		return newClient()
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	clone := *client
	clone.Jar = jar
	return &clone, nil
}

// cookieHeader junta os cookies do site numa linha Cookie. A fila grava
// com outro cliente, que não herda o pote usado na listagem.
func cookieHeader(jar http.CookieJar, siteBase string) (string, error) {
	u, err := url.Parse(siteBase)
	if err != nil {
		return "", err
	}
	cookies := jar.Cookies(u)
	if len(cookies) == 0 {
		return "", fmt.Errorf("cookie anônimo do OneDrive ausente")
	}
	parts := make([]string, len(cookies))
	for i, c := range cookies {
		parts[i] = c.Name + "=" + c.Value
	}
	return strings.Join(parts, "; "), nil
}

func folderDisplayName(rootPath string) string {
	segs := strings.Split(strings.TrimRight(rootPath, "/"), "/")
	if len(segs) > 0 && segs[len(segs)-1] != "" {
		return segs[len(segs)-1]
	}
	return "OneDrive"
}
