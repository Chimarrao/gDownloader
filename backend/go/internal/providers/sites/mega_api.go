package sites

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// megaDefaultAPI é a API pública do Mega. Os testes (e o e2e, pela variável GDL_MEGA_API) apontam
// para um servidor local, para nunca gastar a cota do site real.
const megaDefaultAPI = "https://g.api.mega.co.nz"

// megaAPITimeout limita cada chamada à API: um servidor parado não pode prender o Capturador.
const megaAPITimeout = 30 * time.Second

// megaAgainWaits são as esperas entre as tentativas quando a API responde -3 (EAGAIN, "tente de
// novo"), um erro passageiro que o Mega manda sob carga. É variável para o teste não esperar de verdade.
var megaAgainWaits = []time.Duration{500 * time.Millisecond, 1500 * time.Millisecond, 4 * time.Second}

// MegaAPIError é um código negativo devolvido pela API (ex.: -9 não existe, -16 bloqueado, -17
// cota estourada). Guarda o código para quem chama escolher a mensagem.
type MegaAPIError struct {
	Code int
}

// Error mostra só o código; a mensagem em português é montada por quem sabe o contexto.
func (e *MegaAPIError) Error() string {
	return fmt.Sprintf("Mega retornou erro %d", e.Code)
}

// megaAPIBase escolhe o servidor: override do teste, depois GDL_MEGA_API e por fim o site real.
func megaAPIBase(override string) string {
	for _, candidate := range []string{override, os.Getenv("GDL_MEGA_API")} {
		if base := strings.TrimRight(strings.TrimSpace(candidate), "/"); base != "" {
			return base
		}
	}
	return megaDefaultAPI
}

// megaCall faz UMA chamada de comando à API (POST de uma lista com um comando) e devolve o
// primeiro resultado. node, quando preenchido, vai em &n= (comandos dentro de uma pasta pública).
// Erro "-3" é repetido com espera; os outros códigos negativos voltam como *MegaAPIError.
func megaCall(ctx context.Context, client *http.Client, apiBase, node string, command map[string]any) (json.RawMessage, error) {
	endpoint := apiBase + "/cs?id=0"
	if node != "" {
		endpoint += "&n=" + url.QueryEscape(node)
	}
	for attempt := 0; ; attempt++ {
		result, err := megaPost(ctx, client, endpoint, command)
		var apiErr *MegaAPIError
		if errors.As(err, &apiErr) && apiErr.Code == -3 && attempt < len(megaAgainWaits) {
			select {
			case <-time.After(megaAgainWaits[attempt]):
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return result, err
	}
}

// megaPost envia o comando e interpreta a resposta. A API devolve uma lista com um resultado, ou
// (em falhas gerais) um número negativo solto; os dois viram *MegaAPIError. Corpo limitado a 64 MiB:
// pastas enormes têm listas grandes, mas nada além disso é legítimo.
func megaPost(ctx context.Context, client *http.Client, endpoint string, command map[string]any) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, megaAPITimeout)
	defer cancel()
	if client == nil {
		client = http.DefaultClient
	}
	payload, err := json.Marshal([]map[string]any{command})
	if err != nil {
		return nil, fmt.Errorf("montar comando do Mega: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("montar pedido do Mega: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", DefaultUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("consultar a API do Mega: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("ler resposta do Mega: %w", err)
	}
	return megaFirstResult(body)
}

// megaFirstResult tira o primeiro resultado da resposta, transformando número negativo em erro.
func megaFirstResult(body []byte) (json.RawMessage, error) {
	var code int
	if json.Unmarshal(body, &code) == nil {
		return nil, &MegaAPIError{Code: code}
	}
	var list []json.RawMessage
	if err := json.Unmarshal(body, &list); err != nil || len(list) == 0 {
		return nil, fmt.Errorf("resposta do Mega ilegível")
	}
	if json.Unmarshal(list[0], &code) == nil {
		return nil, &MegaAPIError{Code: code}
	}
	return list[0], nil
}
