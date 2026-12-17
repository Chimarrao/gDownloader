// Package integrity verifica se o arquivo baixado veio íntegro: a checagem
// leve feita logo depois do download, sem recalcular hash completo.
//
// Ela confere três coisas: o arquivo existe e é regular (não pasta), não está
// vazio e tem o tamanho esperado quando informado; o começo do conteúdo não é
// uma página HTML de erro (salvo se a extensão for HTML/SVG); e os primeiros
// bytes batem com a assinatura mágica esperada para a extensão (MKV, MP4,
// ZIP, PDF, PNG, JPEG...). Extensão desconhecida não é julgada.
//
// Arquivos:
//   - handler.go   rota GET /integrity/check
//   - integrity.go CheckFile, leitura do começo/fim e tabela de assinaturas
package integrity

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Integrity é o resultado de CheckFile: Ok diz se o arquivo passou e, quando
// false, Reason guarda o motivo em português que a interface pode mostrar.
type Integrity struct {
	Ok     bool
	Reason string
}

// IsOk devolve o campo Ok; é um acessor para deixar o uso na rota mais legível
// (res.IsOk() em vez de res.Ok).
func (i Integrity) IsOk() bool { return i.Ok }

// ReasonStr devolve nil quando a checagem passou e um ponteiro para o motivo
// quando falhou, para montar o campo "reason" do JSON como ausente ou texto.
func (i Integrity) ReasonStr() *string {
	if i.Ok {
		return nil
	}
	return &i.Reason
}

// CheckFile faz a verificação leve de um arquivo no caminho dado. Devolve
// falha se o arquivo não existe/não pode ser lido, se o caminho não é um
// arquivo regular, se está vazio, se o tamanho difere de expectedSize (quando
// expectedSize > 0; zero significa "não sei o tamanho, não conferir"), se o
// conteúdo parece página HTML de erro (exceto extensões html/htm/xhtml/svg) ou
// se a assinatura mágica da extensão não bate. Extensão desconhecida passa.
func CheckFile(path string, expectedSize uint64) Integrity {
	info, err := os.Stat(path)
	if err != nil {
		return Integrity{Ok: false, Reason: fmt.Sprintf("arquivo inacessível: %v", err)}
	}
	if !info.Mode().IsRegular() {
		return Integrity{Ok: false, Reason: "o destino não é um arquivo"}
	}
	size := uint64(info.Size())
	if size == 0 {
		return Integrity{Ok: false, Reason: "arquivo vazio (0 bytes)"}
	}
	if expectedSize > 0 && size != expectedSize {
		return Integrity{Ok: false, Reason: fmt.Sprintf("tamanho difere do esperado: %d bytes (esperado %d)", size, expectedSize)}
	}

	head, tail, err := readHeadTail(path, size)
	if err != nil {
		return Integrity{Ok: false, Reason: fmt.Sprintf("falha ao ler o arquivo: %v", err)}
	}

	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext != "html" && ext != "htm" && ext != "xhtml" && ext != "svg" {
		if looksLikeHTML(head) {
			return Integrity{Ok: false, Reason: "o conteúdo parece uma página HTML de erro, não o arquivo"}
		}
	}

	if reason := checkSignature(ext, head, tail); reason != nil {
		return Integrity{Ok: false, Reason: *reason}
	}

	return Integrity{Ok: true}
}

// readHeadTail lê até 64 bytes do começo e até 64 bytes do fim do arquivo
// (para arquivos menores que 64 bytes, os dois pedaços são o arquivo todo e
// podem se sobrepor). O tail é obtido com Seek a partir do fim. Devolve erro
// se abrir, buscar ou ler falhar.
func readHeadTail(path string, size uint64) ([]byte, []byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	headLen := int(min64(size, 64))
	head := make([]byte, headLen)
	if _, err := io.ReadFull(f, head); err != nil {
		return nil, nil, err
	}
	tailLen := int(min64(size, 64))
	tail := make([]byte, tailLen)
	if _, err := f.Seek(-int64(tailLen), io.SeekEnd); err != nil {
		return nil, nil, err
	}
	if _, err := io.ReadFull(f, tail); err != nil {
		return nil, nil, err
	}
	return head, tail, nil
}

// min64 devolve o menor dos dois números; serve para limitar a leitura ao
// tamanho do arquivo quando ele tem menos de 64 bytes.
func min64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

// looksLikeHTML é uma heurística sobre os primeiros bytes já lidos do
// arquivo: ignora espaços iniciais, passa para minúsculas e reconhece
// <!doctype html, <html e o início <?xml ... <html (páginas de erro XHTML).
// Não é um parser: só pega o começo de páginas de erro gravadas no lugar do
// arquivo real.
func looksLikeHTML(head []byte) bool {
	n := len(head)
	if n > 64 {
		n = 64
	}
	start := strings.ToLower(strings.TrimLeft(string(head[:n]), " \t\r\n"))
	if strings.HasPrefix(start, "<!doctype html") {
		return true
	}
	if strings.HasPrefix(start, "<html") {
		return true
	}
	if strings.HasPrefix(start, "<?xml") && strings.Contains(start, "<html") {
		return true
	}
	return false
}

// startsWith diz se b começa com os bytes da assinatura sig, sem acessar fora
// do buffer quando b é curto.
func startsWith(b, sig []byte) bool {
	if len(b) < len(sig) {
		return false
	}
	return bytes.Equal(b[:len(sig)], sig)
}

// mismatch monta a mensagem padrão de assinatura errada para o formato
// indicado; o ponteiro é devolvido explicitamente para caber no *string de
// checkSignature (nil significaria "tudo certo").
func mismatch(fmtName string) *string {
	s := fmt.Sprintf("assinatura de %s não confere (arquivo possivelmente corrompido)", fmtName)
	return &s
}

// signatureRule diz que as extensões em extensions têm o formato format e
// precisam começar com uma das assinaturas em prefixes.
type signatureRule struct {
	extensions []string
	format     string
	prefixes   [][]byte
}

// signatureRules são os formatos cuja assinatura é só uma comparação de
// prefixo no começo do arquivo (os bytes mágicos). Os bytes esperados são os
// mesmos do Rust (integrity.rs). Formatos com regra especial (mp4, pdf, jpeg,
// mp3, iso) ficam no switch de checkSignature.
var signatureRules = []signatureRule{
	{[]string{"mkv", "webm", "mka"}, "Matroska/WebM", [][]byte{{0x1A, 0x45, 0xDF, 0xA3}}},
	{[]string{"avi"}, "AVI", [][]byte{[]byte("RIFF")}},
	{[]string{"zip", "apk", "docx", "xlsx", "pptx", "epub", "jar"}, "ZIP", [][]byte{
		{0x50, 0x4B, 0x03, 0x04}, // arquivo normal
		{0x50, 0x4B, 0x05, 0x06}, // ZIP vazio (fim de diretório central)
		{0x50, 0x4B, 0x07, 0x08}, // entrada dividida
	}},
	{[]string{"rar"}, "RAR", [][]byte{{0x52, 0x61, 0x72, 0x21, 0x1A, 0x07}}},
	{[]string{"7z"}, "7-Zip", [][]byte{{0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C}}},
	{[]string{"gz", "tgz"}, "GZIP", [][]byte{{0x1F, 0x8B}}},
	{[]string{"png"}, "PNG", [][]byte{{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}}},
	{[]string{"gif"}, "GIF", [][]byte{[]byte("GIF87a"), []byte("GIF89a")}},
	{[]string{"flac"}, "FLAC", [][]byte{[]byte("fLaC")}},
}

// checkSignature confere a assinatura mágica (primeiros bytes) conforme a
// extensão do arquivo, e em alguns formatos também o final (PDF precisa de
// %%EOF e JPEG de FFD9, para pegar download truncado). Devolve nil quando a
// assinatura confere ou quando a extensão não tem regra; devolve o motivo
// quando não confere. iso é sempre aceito e qualquer outra extensão não é
// julgada.
func checkSignature(ext string, head, tail []byte) *string {
	switch ext {
	case "mp4", "m4v", "mov", "m4a":
		if !hasMP4Signature(head) {
			return mismatch("MP4/MOV")
		}
		return nil
	case "pdf":
		return checkPDF(head, tail)
	case "jpg", "jpeg":
		return checkJPEG(head, tail)
	case "mp3":
		if !startsWith(head, []byte("ID3")) && !hasMP3FrameSync(head) {
			return mismatch("MP3")
		}
		return nil
	case "iso":
		return nil
	}
	return checkSimpleSignature(ext, head)
}

// checkSimpleSignature procura a extensão em signatureRules e confere se head
// começa com uma das assinaturas aceitas para o formato. Extensão sem regra
// passa sem julgamento (nil); extensão conhecida com bytes errados devolve a
// mensagem de assinatura do formato.
func checkSimpleSignature(ext string, head []byte) *string {
	for _, rule := range signatureRules {
		for _, candidate := range rule.extensions {
			if candidate != ext {
				continue
			}
			for _, prefix := range rule.prefixes {
				if startsWith(head, prefix) {
					return nil
				}
			}
			return mismatch(rule.format)
		}
	}
	return nil
}

// hasMP4Signature reconhece um arquivo MP4/MOV: o tamanho do atom "ftyp" vem
// nos 4 primeiros bytes e a marca "ftyp" ocupa os bytes 4..7.
func hasMP4Signature(head []byte) bool {
	return len(head) >= 8 && bytes.Equal(head[4:8], []byte("ftyp"))
}

// hasMP3FrameSync diz se o arquivo começa direto num quadro MP3 (sem tag
// ID3): os 11 primeiros bits são 1, ou seja, o primeiro byte é 0xFF e os três
// bits altos do segundo também. A máscara 0xE0 ignora os bits de versão/camada.
func hasMP3FrameSync(head []byte) bool {
	return len(head) >= 2 && head[0] == 0xFF && head[1]&0xE0 == 0xE0
}

// checkPDF exige o cabeçalho %PDF no começo e o marcador %%EOF nos últimos
// bytes (lidos por readHeadTail), para detectar PDF cortado no meio.
func checkPDF(head, tail []byte) *string {
	if !startsWith(head, []byte("%PDF")) {
		return mismatch("PDF")
	}
	if !strings.Contains(string(tail), "%%EOF") {
		s := "PDF truncado: não encontrei o marcador %%EOF no final"
		return &s
	}
	return nil
}

// checkJPEG exige o começo FFD8FF e o fim FFD9 (marcador EOI), que precisa
// estar nos dois últimos bytes lidos do arquivo; pega JPEG truncado.
func checkJPEG(head, tail []byte) *string {
	if !startsWith(head, []byte{0xFF, 0xD8, 0xFF}) {
		return mismatch("JPEG")
	}
	if !(len(tail) >= 2 && tail[len(tail)-2] == 0xFF && tail[len(tail)-1] == 0xD9) {
		s := "JPEG truncado: não termina com o marcador de fim (FFD9)"
		return &s
	}
	return nil
}
