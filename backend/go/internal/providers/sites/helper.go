package sites

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

type proxyKey struct{}

// WithProxyURL anota no contexto o proxy (SOCKS do Tor) por onde o download passa. Os helpers de
// navegador que resolvem um link temporário precisam navegar pelo MESMO circuito que baixará os
// bytes: o host amarra o link ao IP de saída e serve uma página de verificação a outro IP.
func WithProxyURL(ctx context.Context, proxyURL string) context.Context {
	if proxyURL == "" {
		return ctx
	}
	return context.WithValue(ctx, proxyKey{}, proxyURL)
}

// proxyURLOf lê o proxy do download anotado por WithProxyURL ("" quando é conexão direta).
func proxyURLOf(ctx context.Context) string {
	value, _ := ctx.Value(proxyKey{}).(string)
	return value
}

// helperAction manda uma ação JSON ao helper de navegador do Electron (um servidor local na porta
// de portEnv, autenticado pelo token compartilhado) e devolve o corpo da resposta. O helper
// responde {"error": "..."} com HTTP 500 quando falha; a mensagem volta como erro em português.
// label é o nome do site, para o texto de "helper não disponível".
func helperAction(ctx context.Context, label, portEnv string, payload map[string]any, timeout time.Duration) ([]byte, error) {
	port := os.Getenv(portEnv)
	token := strings.TrimSpace(os.Getenv("GDOWNLOADER_HELPER_TOKEN"))
	if port == "" || token == "" {
		return nil, fmt.Errorf("Helper local do %s não disponível", label)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, _ := json.Marshal(payload)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:"+port+"/", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-GDownloader-Token", token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	reply, _ := io.ReadAll(response.Body)
	if response.StatusCode >= 400 {
		return nil, fmt.Errorf("%s", helperMessage(reply, label, response.StatusCode))
	}
	return reply, nil
}

// helperMessage extrai o texto do erro do helper ({"error":"Error: ..."}).
func helperMessage(reply []byte, label string, status int) string {
	var failure struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(reply, &failure) == nil && failure.Error != "" {
		return strings.TrimPrefix(failure.Error, "Error: ")
	}
	return fmt.Sprintf("Helper local do %s respondeu HTTP %d", label, status)
}
