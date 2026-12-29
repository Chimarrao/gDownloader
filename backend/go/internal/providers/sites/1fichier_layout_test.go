package sites

import (
	"strings"
	"testing"
	"time"
)

// O 1Fichier redesenhou a página do arquivo: nome e tamanho ficam em tier-name e tier-feat. Antes o app
// lia o título da página ("1fichier.com: Cloud Storage") e tamanho zero.
func TestFichierLeNomeETamanhoDoLayoutNovo(t *testing.T) {
	html := `<title>1fichier.com: Cloud Storage</title><div class="tier-body">
		<span class="tier-name">Serie.S01.1080p.rar</span>
		<span class="tier-feat">11.43 GB</span></div>`
	name, size := FichierProvider{}.ExtractFilenameAndSize(html, "arquivo_1fichier")
	if name != "Serie.S01.1080p.rar" || size < 11_000_000_000 || size > 13_000_000_000 {
		t.Fatalf("veio %q com %d bytes", name, size)
	}
}

// O layout antigo continua aceito.
func TestFichierLeNomeETamanhoDoLayoutAntigo(t *testing.T) {
	html := `<span style="font-weight:bold">antigo.zip</span> <span style="font-size:0.9em;font-style:italic">1.5 MB</span>`
	if name, size := (FichierProvider{}).ExtractFilenameAndSize(html, "x"); name != "antigo.zip" || size == 0 {
		t.Fatalf("veio %q com %d bytes", name, size)
	}
}

// "Você já baixou mais de 10 arquivos grátis hoje": limite diário, com espera até a cota voltar. Antes o
// app procurava qualquer link na página e acabava em "Link temporário não retornou arquivo binário".
func TestFichierReconheceOLimiteDiario(t *testing.T) {
	html := `<p>You already downloaded for free more than 10 files today. The free offer is intended...</p><a href="https://1fichier.com/offers.html">Get the deal</a>`
	if !(FichierProvider{}).HasDailyLimit(html) {
		t.Fatal("o aviso do limite diário não foi reconhecido")
	}
	if _, err := (FichierProvider{}).afterForm(html); err == nil || !strings.HasPrefix(err.Error(), "RATE_LIMIT:") || !strings.Contains(err.Error(), "limite de arquivos grátis de hoje") {
		t.Fatalf("erro = %v", err)
	}
	err := fichierDailyLimit(time.Date(2026, 12, 28, 23, 0, 0, 0, time.UTC))
	if err == nil || !strings.HasPrefix(err.Error(), "RATE_LIMIT:") {
		t.Fatalf("erro = %v", err)
	}
}

// Página do limite diário: sem nome nem tamanho. O título do site não pode virar nome de arquivo.
func TestFichierSemNomeUsaOCodigoDoLink(t *testing.T) {
	html := `<title>1fichier.com: Cloud Storage</title><p>You already downloaded for free more than 10 files today.</p>`
	if name, size := (FichierProvider{}).ExtractFilenameAndSize(html, "1fichier_abc123"); name != "1fichier_abc123" || size != 0 {
		t.Fatalf("veio %q com %d bytes", name, size)
	}
	if got := fichierCode("https://1fichier.com/?abc123&af=1#x"); got != "abc123" {
		t.Fatalf("código = %q", got)
	}
}
