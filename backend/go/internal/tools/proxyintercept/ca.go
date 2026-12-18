package proxyintercept

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gdownloader-go/internal/models"
)

// ensureCAFiles devolve o caminho do certificado PEM da CA local do proxy,
// criando em <pasta do banco>/proxy-ca (ou ./proxy-ca se dbPath vier vazio) um
// par RSA 2048 autoassinado com validade de um ano quando o certificado ou a
// chave ainda não existem. Se os dois arquivos já estão lá, reutiliza-os sem
// regerar, para o certificado instalado no sistema continuar válido.
func ensureCAFiles(dbPath string) (string, error) {
	base := filepath.Join(filepath.Dir(dbPath), "proxy-ca")
	if dbPath == "" {
		base = filepath.Join(".", "proxy-ca")
	}
	if err := os.MkdirAll(base, 0755); err != nil {
		return "", err
	}
	certPath := filepath.Join(base, "gdownloader-local-ca.pem")
	keyPath := filepath.Join(base, "gdownloader-local-ca-key.pem")
	if _, err := os.Stat(certPath); err == nil {
		if _, err2 := os.Stat(keyPath); err2 == nil {
			return certPath, nil
		}
	}
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", err
	}
	template := x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject: pkix.Name{
			CommonName: "gDownloader Local Intercept",
		},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(365 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		return "", err
	}
	certOut, err := os.Create(certPath)
	if err != nil {
		return "", err
	}
	_ = pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	certOut.Close()
	keyOut, err := os.Create(keyPath)
	if err != nil {
		return "", err
	}
	privBytes := x509.MarshalPKCS1PrivateKey(priv)
	_ = pem.Encode(keyOut, &pem.Block{Type: "RSA PRIVATE KEY", Bytes: privBytes})
	keyOut.Close()
	return certPath, nil
}

// isBlocked diz se a URL contém algum trecho da InterceptDomainBlocklist,
// comparando em minúsculas e ignorando entradas vazias. Domínios bloqueados
// não são interceptados: o proxy apenas repassa a requisição à origem.
func isBlocked(rawURL string, settings *models.PublicSettings) bool {
	lower := strings.ToLower(rawURL)
	for _, entry := range settings.InterceptDomainBlocklist {
		e := strings.TrimSpace(strings.ToLower(entry))
		if e == "" {
			continue
		}
		if strings.Contains(lower, e) {
			return true
		}
	}
	return false
}

// filenameFromURL deriva o nome do arquivo do último segmento não vazio do
// caminho da URL, ignorando a query string e barras finais; quando não sobra
// segmento nenhum, usa "download".
func filenameFromURL(raw string) string {
	clean := strings.Split(raw, "?")[0]
	clean = strings.TrimRight(clean, "/")
	parts := strings.Split(clean, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if strings.TrimSpace(parts[i]) != "" {
			return parts[i]
		}
	}
	return "download"
}

// filenameFromContentDisposition extrai o valor de filename= do cabeçalho
// Content-Disposition (aceitando aspas e qualquer caixa), devolvendo vazio
// quando o cabeçalho não traz um nome utilizável.
func filenameFromContentDisposition(v string) string {
	for _, part := range strings.Split(v, ";") {
		part = strings.TrimSpace(part)
		lower := strings.ToLower(part)
		if strings.HasPrefix(lower, "filename=") {
			if idx := strings.Index(part, "="); idx >= 0 {
				raw := strings.Trim(strings.TrimSpace(part[idx+1:]), "\"")
				if raw != "" {
					return raw
				}
			}
		}
	}
	return ""
}

// mimeAllowed diz se o Content-Type começa com algum prefixo da
// InterceptMimeAllowlist, sem diferenciar maiúsculas/minúsculas. Respostas de
// MIME fora da lista só são interceptadas se tiverem Content-Disposition.
func mimeAllowed(contentType string, settings *models.PublicSettings) bool {
	mime := strings.ToLower(contentType)
	for _, entry := range settings.InterceptMimeAllowlist {
		if strings.HasPrefix(mime, strings.ToLower(entry)) {
			return true
		}
	}
	return false
}

// captureHeaders converte os cabeçalhos da requisição em um mapa com chaves
// minúsculas e só o primeiro valor de cada nome; é o formato guardado no
// histórico e usado para remontar os cabeçalhos enviados à origem.
func captureHeaders(h http.Header) map[string]string {
	out := map[string]string{}
	for k, vals := range h {
		if len(vals) > 0 {
			out[strings.ToLower(k)] = vals[0]
		}
	}
	return out
}

// toReqwestHeaders remonta um http.Header a partir do mapa capturado,
// descartando Host, Connection e Content-Length: esses três são recalculados
// pelo cliente HTTP ao enviar a requisição e não devem ser copiados do
// navegador.
func toReqwestHeaders(in map[string]string) http.Header {
	out := http.Header{}
	for k, v := range in {
		lower := strings.ToLower(k)
		if lower == "host" || lower == "connection" || lower == "content-length" {
			continue
		}
		out.Set(k, v)
	}
	return out
}
