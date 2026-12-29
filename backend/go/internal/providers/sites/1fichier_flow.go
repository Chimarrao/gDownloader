package sites

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gdownloader-go/internal/models"
)

// Este arquivo é o fluxo do 1Fichier no motor: ler a página (arquivo ou pasta) e, na hora de
// baixar, passar pelo modo gratuito (espera, formulário) até o link temporário. As leituras do HTML
// ficam em 1fichier.go e o cache do link em fichier_cache.go.

// Limites do modo gratuito.
const (
	fichierMaxWait      = 90  // acima disso o motor reagenda em vez de ficar parado
	fichierCooldownSecs = 300 // espera quando o site não libera slot ou link
)

// fichierPage lê a página do 1Fichier (arquivo ou pasta) pelo cliente dado.
func fichierPage(ctx context.Context, client *http.Client, pageURL, apiBase string) (string, error) {
	return fetchPage(ctx, client, rebase(pageURL, baseURL(apiBase, "GDL_FICHIER_API", "")), "")
}

// fichierRestricted é o erro de quem o 1Fichier bloqueou (VPN, proxy, Tor, servidor).
func fichierRestricted() error {
	return fmt.Errorf("1Fichier bloqueou este IP para download gratuito (VPN, proxy, Tor ou infraestrutura de servidor detectada). Desative o proxy/Tor e use uma conexão residencial, ou utilize uma conta premium.")
}

// fichierDailyLimit é o limite diário do modo gratuito: o 1Fichier só deixa cada IP baixar umas 10
// arquivos grátis por dia. A cota volta à meia-noite (horário de Paris, onde fica o site); sem os
// fusos instalados, tenta de novo em 1 hora.
func fichierDailyLimit(now time.Time) error {
	wait := uint64(3600)
	if paris, err := time.LoadLocation("Europe/Paris"); err == nil {
		local := now.In(paris)
		midnight := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 5, 0, 0, paris)
		wait = uint64(midnight.Sub(local).Seconds())
	}
	return errRateLimit(wait, "1Fichier: este IP já baixou o limite de arquivos grátis de hoje (cerca de 10 por dia). O app tenta de novo quando a cota voltar; com o botão Tor o IP muda e libera mais downloads")
}

// fichierNoSlot é a espera quando os slots gratuitos estão todos ocupados.
func fichierNoSlot() error {
	return errRateLimit(fichierCooldownSecs, "1Fichier está sem slot gratuito disponível no momento. O host exige aguardar ou entrar com conta.")
}

// FileInfo descreve o link: o arquivo (nome e tamanho da página) ou a pasta com um filho por arquivo.
func (p FichierProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	page := p.ExtractDownloadPage(rawURL)
	if page == nil {
		return models.FileInfo{}, fmt.Errorf("URL do 1fichier inválida: %s", rawURL)
	}
	html, err := fichierPage(ctx, flowClient(client), *page, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	if p.HasRestrictedAccessError(html) {
		return models.FileInfo{}, fichierRestricted()
	}
	if wait := p.ExtractWaitSeconds(html); wait != nil && *wait > fichierMaxWait {
		return models.FileInfo{}, errRateLimit(*wait, fmt.Sprintf("1Fichier: aguarde %d minutos", *wait/60))
	}
	if p.IsFolderPage(*page, html) {
		return p.folderInfo(html), nil
	}
	// Com o limite diário esgotado, a página não traz nome nem tamanho: o item entra na fila com o código
	// do link como nome e espera a cota voltar.
	fallback := "arquivo_1fichier"
	if code := fichierCode(*page); code != "" {
		fallback = "1fichier_" + code
	}
	name, size := p.ExtractFilenameAndSize(html, fallback)
	return models.FileInfo{Filename: safeDiskName(name, fallback), Size: size}, nil
}

// folderInfo monta a pasta com os arquivos listados na página.
func (p FichierProvider) folderInfo(html string) models.FileInfo {
	name := "pasta_1fichier"
	if folder := p.ExtractFolderName(html); folder != nil {
		name = *folder
	} else if title := fichierExtractBetween(html, "<title>", "</title>"); title != nil {
		name = *title
	}
	info := models.FileInfo{Filename: safeDiskName(name, "pasta_1fichier"), IsFolder: true}
	var children []models.FileChildInfo
	for _, child := range p.ExtractFolderChildren(html) {
		source, path := child.SourceURL, child.Path
		children = append(children, models.FileChildInfo{Filename: child.Filename, Size: child.Size, Path: &path, SourceURL: &source})
		info.Size += child.Size
	}
	if len(children) > 0 {
		info.Children = &children
	}
	return info
}

// Resolve devolve o link temporário do arquivo. Primeiro tenta o que já foi resolvido e guardado
// (vale 24 h, e reaproveitá-lo não gasta outro slot gratuito, que tem espera); só se ele não servir
// passa pelo modo gratuito: página, espera, formulário e leitura do botão. db pode ser nil.
func (p FichierProvider) Resolve(ctx context.Context, base *http.Client, db *sql.DB, pageURL, apiBase string) (Resolved, error) {
	client := flowClient(base)
	site := rebase(pageURL, baseURL(apiBase, "GDL_FICHIER_API", ""))
	if cached := p.LoadCachedDirectLink(db, pageURL); cached != nil {
		if resolved, ok := fichierUsable(ctx, client, *cached, site); ok {
			p.TouchCachedDirectLink(db, pageURL)
			return resolved, nil
		}
		p.RemoveCachedDirectLink(db, pageURL)
	}
	direct, err := p.freeFlow(ctx, client, site)
	if err != nil {
		return Resolved{}, err
	}
	resolved, ok := fichierUsable(ctx, client, direct, site)
	if !ok {
		return Resolved{}, fmt.Errorf("Link temporário não retornou arquivo binário")
	}
	p.SaveCachedDirectLink(db, pageURL, direct)
	return resolved, nil
}

// fichierUsable confere se o link responde como arquivo (pede o primeiro byte): um token vencido
// responde uma página HTML com HTTP 200, e não pode virar o conteúdo do arquivo.
func fichierUsable(ctx context.Context, client *http.Client, direct, referer string) (Resolved, bool) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, direct, nil)
	if err != nil {
		return Resolved{}, false
	}
	setBrowserHeaders(request, referer)
	request.Header.Set("Range", "bytes=0-0")
	response, err := client.Do(request)
	if err != nil {
		return Resolved{}, false
	}
	defer response.Body.Close()
	if response.StatusCode >= 400 || !FichierProvider.IsBinaryResponse(FichierProvider{}, response) {
		return Resolved{}, false
	}
	return Resolved{URL: direct, Header: finalHeader(client, direct, referer)}, true
}

// freeFlow percorre o modo gratuito e devolve o link do botão "Click here to download".
func (p FichierProvider) freeFlow(ctx context.Context, client *http.Client, page string) (string, error) {
	landing, err := fetchPage(ctx, client, page, "")
	if err != nil {
		return "", err
	}
	if err := p.landingVerdict(ctx, landing); err != nil {
		return "", err
	}
	response, err := postForm(ctx, noRedirect(client), page, page, url.Values{"dl_no_ssl": {"on"}})
	if err != nil {
		return "", err
	}
	if target, ok := redirectTarget(response); ok {
		response.Body.Close()
		return target, nil
	}
	if response.StatusCode >= 400 {
		response.Body.Close()
		return "", fmt.Errorf("1Fichier HTTP %d", response.StatusCode)
	}
	if p.IsBinaryResponse(response) {
		response.Body.Close()
		return "", fmt.Errorf("O 1Fichier devolveu o arquivo direto no formulário, e este fluxo não sabe retomar essa resposta")
	}
	return p.afterForm(pageText(response))
}

// landingVerdict lê a página inicial: IP bloqueado, sem slot gratuito e espera (>90 s reagenda,
// até 90 s espera aqui mesmo).
func (p FichierProvider) landingVerdict(ctx context.Context, html string) error {
	if p.HasRestrictedAccessError(html) {
		return fichierRestricted()
	}
	if p.HasDailyLimit(html) {
		return fichierDailyLimit(time.Now())
	}
	if p.HasFreeSlotError(html) {
		return fichierNoSlot()
	}
	wait := uint64(0)
	if seconds := p.ExtractWaitSeconds(html); seconds != nil {
		wait = *seconds
	}
	if wait > fichierMaxWait {
		return errRateLimit(wait, fmt.Sprintf("1Fichier: aguarde %d minutos", wait/60))
	}
	if wait > 0 {
		return sleepContext(ctx, time.Duration(wait)*time.Second)
	}
	return nil
}

// afterForm lê a página que o formulário devolveu: bloqueio, falta de slot, nova espera ou o link.
func (p FichierProvider) afterForm(html string) (string, error) {
	if p.HasRestrictedAccessError(html) {
		return "", fichierRestricted()
	}
	if p.HasDailyLimit(html) {
		return "", fichierDailyLimit(time.Now())
	}
	if p.HasFreeSlotError(html) {
		return "", fichierNoSlot()
	}
	if seconds := p.ExtractWaitSeconds(html); seconds != nil && *seconds > 0 {
		return "", errRateLimit(max(*seconds, 60), fmt.Sprintf("1Fichier: o host pediu aguardar %d segundos antes de liberar o link", *seconds))
	}
	if direct := p.ExtractDirectLink(html); direct != nil && !strings.HasPrefix(*direct, "javascript") {
		return *direct, nil
	}
	return "", errRateLimit(fichierCooldownSecs, "1Fichier ainda não disponibilizou o link temporário. O parcial foi preservado e a fila vai tentar novamente após o cooldown.")
}

// fichierCode devolve o código do link ("m652ewossk88kjbeyomw" em https://1fichier.com/?m652...), ou "".
func fichierCode(page string) string {
	_, query, found := strings.Cut(page, "?")
	if !found {
		return ""
	}
	query, _, _ = strings.Cut(query, "&")
	query, _, _ = strings.Cut(query, "#")
	return strings.TrimSpace(query)
}
