package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Este arquivo é a conversa com o helper de navegador do Electron para o Send.now (ação
// sendnow_resolve): ele navega na sessão persistente (atrás do Cloudflare) e devolve o endereço
// temporário do arquivo, ou os dados para pedi-lo por POST.

const sendNowHelperTimeout = 30 * time.Second

// sendNowResolution é a resposta do helper.
type sendNowResolution struct {
	URL          string `json:"url"`
	UserAgent    string `json:"userAgent"`
	CookieHeader string `json:"cookieHeader"`
	DownloadID   string `json:"downloadId"`
	Rand         string `json:"rand"`
	Referer      string `json:"referer"`
}

// Resolve descobre o endereço temporário do arquivo (o motor chama a cada tentativa: ele expira).
// Quando o Cloudflare exige uma confirmação humana, devolve SENDNOW_MANUAL_VERIFICATION_REQUIRED:<página>,
// que o motor transforma num pedido de verificação manual, em vez de repetir à toa.
func (p SendNowProvider) Resolve(ctx context.Context, client *http.Client, id, apiBase string) (Resolved, error) {
	source := "https://send.now/" + id
	request := map[string]any{"action": "sendnow_resolve", "url": source}
	if proxy := proxyURLOf(ctx); proxy != "" {
		request["proxy"] = proxy
	}
	reply, helperErr := helperAction(ctx, "Send.now", "SENDNOW_PROXY_PORT", request, sendNowHelperTimeout)
	if helperErr != nil && strings.Contains(helperErr.Error(), sendNowManualMarker) {
		return Resolved{}, fmt.Errorf("%s:%s", sendNowManualMarker, source)
	}
	var resolution sendNowResolution
	if helperErr == nil {
		_ = json.Unmarshal(reply, &resolution)
	}
	direct := resolution.URL
	if !strings.HasPrefix(direct, "http://") && !strings.HasPrefix(direct, "https://") {
		var err error
		if direct, err = sendNowPost(ctx, client, id, source, resolution, helperErr, apiBase); err != nil {
			return Resolved{}, err
		}
	}
	header := http.Header{}
	header.Set("User-Agent", DefaultUserAgent)
	header.Set("Referer", sendNowHome)
	return Resolved{URL: direct, Header: header}, nil
}

// SendNowManualVerification lê o aviso de verificação manual e devolve a página do host que o
// usuário precisa abrir. false quando a mensagem é outra.
func SendNowManualVerification(message string) (string, bool) {
	_, after, found := strings.Cut(message, sendNowManualMarker+":")
	page := strings.TrimSpace(after)
	return page, found && strings.HasPrefix(page, "https://send.now/")
}

// sendNowPost pede o endereço por POST (op=download2) com o que o helper informou (id, rand,
// referer, User-Agent e cookies), sem seguir o redirecionamento: o Location é o endereço.
func sendNowPost(ctx context.Context, client *http.Client, id, source string, resolution sendNowResolution, helperErr error, apiBase string) (string, error) {
	downloadID := id
	if resolution.DownloadID != "" && isAlphanumeric(resolution.DownloadID) {
		downloadID = resolution.DownloadID
	}
	referer := source
	if strings.HasPrefix(resolution.Referer, "https://send.now/") {
		referer = resolution.Referer
	}
	form := url.Values{"op": {"download2"}, "id": {downloadID}, "rand": {resolution.Rand}, "referer": {referer}, "method_free": {""}, "method_premium": {""}}
	home := baseURL(apiBase, "GDL_SENDNOW_API", sendNowHome)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, home, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	setBrowserHeaders(request, sendNowHome)
	if strings.TrimSpace(resolution.UserAgent) != "" {
		request.Header.Set("User-Agent", resolution.UserAgent)
	}
	if strings.TrimSpace(resolution.CookieHeader) != "" {
		request.Header.Set("Cookie", resolution.CookieHeader)
	}
	response, err := noRedirect(flowClient(client)).Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if target, ok := redirectTarget(response); ok && (strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://")) {
		return target, nil
	}
	detail := ""
	if helperErr != nil {
		detail = fmt.Sprintf(" (%v)", helperErr)
	}
	return "", fmt.Errorf("Send.now não retornou o link temporário do arquivo%s", detail)
}
