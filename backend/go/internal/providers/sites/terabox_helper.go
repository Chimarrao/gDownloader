package sites

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Este arquivo é o cliente do helper do Electron para o TeraBox. O site só entrega o endereço de
// download a quem está logado e exige que o arquivo seja salvo na conta antes; isso só o navegador
// do app (sessão "persist:terabox") consegue fazer. O Go pede três coisas ao helper:
//
//	terabox_file_info    lista o link (arquivo ou pasta, com subpastas e tamanhos exatos);
//	terabox_prepare_file salva o arquivo na conta e devolve o endereço + os cabeçalhos da sessão;
//	terabox_release_file apaga da conta as cópias temporárias criadas para um "lease".
//
// Quem baixa os bytes é o motor Go, direto do endereço devolvido (com retomada e as regras de disco).

// Prazos: listar uma pasta grande navega pasta por pasta (alguns segundos cada), e preparar um
// arquivo salva na conta e pede o endereço (~30 s).
const (
	teraboxInfoTimeout    = 20 * time.Minute
	teraboxPrepareTimeout = 5 * time.Minute
	teraboxReleaseTimeout = 3 * time.Minute
)

// teraboxPrepared é o que o helper devolve quando o arquivo está pronto para baixar.
type teraboxPrepared struct {
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers"`
	Size     uint64            `json:"size"`
	Filename string            `json:"filename"`
	FsID     string            `json:"fsId"`
}

// TeraboxPrepared é o arquivo pronto para o motor baixar: endereço, cabeçalhos da sessão (cookie
// e User-Agent) e o nome e o tamanho conferidos na conta.
type TeraboxPrepared struct {
	URL      string
	Header   http.Header
	Size     uint64
	Filename string
}

// teraboxHelperAction manda uma ação JSON ao helper (autenticada com o token) e devolve o corpo.
// O helper responde {"error": "..."} com HTTP 500; a mensagem volta como erro em português.
func teraboxHelperAction(ctx context.Context, payload map[string]any, timeout time.Duration) ([]byte, error) {
	port := os.Getenv("TERABOX_PROXY_PORT")
	token := strings.TrimSpace(os.Getenv("GDOWNLOADER_HELPER_TOKEN"))
	if port == "" || token == "" {
		return nil, fmt.Errorf("Helper local do TeraBox não disponível")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1:"+port+"/", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GDownloader-Token", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	reply, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%s", teraboxHelperMessage(reply, resp.StatusCode))
	}
	return reply, nil
}

// teraboxHelperMessage extrai o texto do erro do helper ({"error":"Error: ..."}).
func teraboxHelperMessage(reply []byte, status int) string {
	var failure struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(reply, &failure) == nil && failure.Error != "" {
		return strings.TrimPrefix(failure.Error, "Error: ")
	}
	return fmt.Sprintf("Helper local do TeraBox respondeu HTTP %d", status)
}

// TeraboxAcquire prepara UM arquivo do TeraBox para baixar: salva na conta (se preciso) e devolve
// o endereço com os cabeçalhos. release apaga a cópia temporária e DEVE ser chamado quando o
// arquivo terminar, falhar ou for cancelado. Se o preparo falha ou é interrompido, o release já
// é agendado aqui: o helper pode ter salvo a cópia mesmo depois de o Go desistir de esperar.
func TeraboxAcquire(ctx context.Context, sourceURL string) (TeraboxPrepared, func(), error) {
	lease := newTeraboxLease()
	release := func() { teraboxRelease(lease) }
	reply, err := teraboxHelperAction(ctx, map[string]any{
		"action": "terabox_prepare_file", "url": sourceURL, "lease": lease,
	}, teraboxPrepareTimeout)
	if err != nil {
		go release()
		return TeraboxPrepared{}, nil, teraboxPermanent(err)
	}
	var prepared teraboxPrepared
	if json.Unmarshal(reply, &prepared) != nil || prepared.URL == "" {
		go release()
		return TeraboxPrepared{}, nil, fmt.Errorf("O helper do TeraBox não devolveu o endereço de download")
	}
	header := http.Header{}
	for name, value := range prepared.Headers {
		header.Set(name, value)
	}
	return TeraboxPrepared{URL: prepared.URL, Header: header, Size: prepared.Size, Filename: prepared.Filename}, release, nil
}

// teraboxPermanent marca como definitivo (REMOVED:, que o motor não retenta) o erro de quem sumiu do
// compartilhamento. Os demais erros do helper (sessão, rede, conta cheia) seguem como temporários.
func teraboxPermanent(err error) error {
	if strings.Contains(err.Error(), "não está mais nesta pasta compartilhada") {
		return fmt.Errorf("REMOVED:Terabox:%s", err.Error())
	}
	return err
}

// teraboxRelease apaga as cópias do lease. Usa um contexto próprio: o download pode ter sido
// cancelado (contexto morto) e a cópia na conta precisa sair do mesmo jeito. Falha só é registrada:
// o helper guarda as cópias num registro e limpa as que sobrarem na próxima abertura do app.
func teraboxRelease(lease string) {
	_, err := teraboxHelperAction(context.Background(), map[string]any{
		"action": "terabox_release_file", "lease": lease,
	}, teraboxReleaseTimeout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "TeraBox: não consegui apagar a cópia temporária da conta: %v\n", err)
	}
}

// newTeraboxLease gera o id de uma tentativa de download (o helper agrupa as cópias por ele).
func newTeraboxLease() string {
	raw := make([]byte, 12)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}
