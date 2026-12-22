package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// pixelGET faz o GET da API e decodifica o JSON em dest. Status 400 ou maior
// volta sem erro de transporte (o chamador monta a mensagem "pixeldrain ... N",
// que o /file-info já mostrava). Falha de rede ou JSON ilegível vem embrulhada.
func pixelGET(ctx context.Context, client *http.Client, rawURL string, dest any) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, fmt.Errorf("montar pedido do PixelDrain: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("consultar PixelDrain: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return resp.StatusCode, nil
	}
	if err := json.NewDecoder(resp.Body).Decode(dest); err != nil {
		return resp.StatusCode, fmt.Errorf("ler resposta do PixelDrain: %w", err)
	}
	return resp.StatusCode, nil
}
