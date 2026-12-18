// Package hashverify confere hashes (md5, sha1, sha256, crc32) de arquivos
// em disco contra um valor esperado, como o hash que um site anuncia no link
// (ex.: #sha256=...) ou o que o usuário digitou.
//
// Arquivos:
//   - handler.go    rota POST /hash/verify (lê o JSON e chama VerifyFile)
//   - hashverify.go cálculo do hash, normalização e comparação
//
// O cálculo segue o mesmo algoritmo do Rust (hash_verify.rs) para que um
// download retomado entre os dois backends compare hashes do mesmo jeito.
package hashverify

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"os"
	"strings"
	"unicode"

	"gdownloader-go/internal/models"
)

// VerificationProgress é o andamento informado a cada bloco lido: quantos
// bytes já foram processados (BytesDone) e o tamanho total do arquivo
// (BytesTotal), ambos em bytes. O campo de progresso é opcional e pode ser
// estrangulado por quem recebe.
type VerificationProgress struct {
	BytesDone  uint64 `json:"bytesDone"`
	BytesTotal uint64 `json:"bytesTotal"`
}

// VerificationResult é o veredito de VerifyFile: o hash calculado (Actual,
// em hex minúsculo), o esperado já normalizado (Expected) e se os dois batem
// (Matched). Os nomes seguem o JSON que a interface espera.
type VerificationResult struct {
	Actual   string `json:"actual"`
	Expected string `json:"expected"`
	Matched  bool   `json:"matched"`
}

// NormalizeHash deixa só os caracteres hexadecimais do valor recebido e os
// passa para minúsculas: remove espaços, hífens e prefixos como "sha256:".
// É o que permite comparar o hash colado pelo site ou pelo usuário com o
// calculado, sem depender de formatação.
func NormalizeHash(value string) string {
	var b strings.Builder
	for _, ch := range value {
		if unicode.Is(unicode.ASCII_Hex_Digit, ch) {
			b.WriteRune(unicode.ToLower(ch))
		}
	}
	return b.String()
}

// VerifyFile calcula o hash de um arquivo em disco e compara com
// expected.Value, usando o algoritmo em expected.Algorithm (md5, sha1, sha256
// ou crc32). Lê em blocos de 1 MiB e, quando progressFn não é nil, o chama
// depois de cada bloco (quem chama deve limitar a frequência se precisar).
// Devolve erro se o arquivo não abrir, se o algoritmo for desconhecido ou se
// a leitura falhar; o hash não é normalizado de novo no fim, mas o esperado é
// via NormalizeHash. O match compara em minúsculas (EqualFold).
func VerifyFile(path string, expected models.ExpectedHash, progressFn func(VerificationProgress)) (VerificationResult, error) {
	file, err := os.Open(path)
	if err != nil {
		return VerificationResult{}, fmt.Errorf("Falha ao abrir arquivo para verificar hash: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	var total uint64
	if err == nil {
		total = uint64(info.Size())
	}

	h, crcHash, algo, err := newHasher(expected.Algorithm)
	if err != nil {
		return VerificationResult{}, err
	}
	actual, err := hashReader(file, algo, h, crcHash, total, progressFn)
	if err != nil {
		return VerificationResult{}, err
	}

	expectedNormalized := NormalizeHash(expected.Value)
	return VerificationResult{
		Actual:   actual,
		Expected: expectedNormalized,
		Matched:  strings.EqualFold(actual, expectedNormalized),
	}, nil
}

// newHasher escolhe o objeto de hash para o algoritmo pedido e devolve também
// o nome canônico em minúsculas. Para crc32 usa o polinômio IEEE; para os
// demais devolve hash.Hash. Algoritmo desconhecido é erro na hora, antes de
// ler o arquivo.
func newHasher(algorithm models.HashAlgorithm) (hash.Hash, hash.Hash32, string, error) {
	switch algorithm {
	case models.HashAlgoMd5:
		return md5.New(), nil, "md5", nil
	case models.HashAlgoSha1:
		return sha1.New(), nil, "sha1", nil
	case models.HashAlgoSha256:
		return sha256.New(), nil, "sha256", nil
	case models.HashAlgoCrc32:
		return nil, crc32.NewIEEE(), "crc32", nil
	default:
		return nil, nil, "", fmt.Errorf("algoritmo de hash desconhecido: %s", algorithm)
	}
}

// hashReader percorre o arquivo em blocos de 1 MiB, alimenta o hasher e
// informa o progresso depois de cada bloco (se progressFn existir). Devolve o
// hash final em hexadecimal: 8 dígitos para crc32, o tamanho normal do
// algoritmo para os outros. Erro de leitura (que não seja io.EOF) volta cru;
// um arquivo vazio termina com o hash do conteúdo vazio, sem erro.
func hashReader(file *os.File, algo string, h hash.Hash, crcHash hash.Hash32, total uint64, progressFn func(VerificationProgress)) (string, error) {
	buf := make([]byte, 1024*1024)
	var done uint64
	for {
		n, readErr := file.Read(buf)
		if n > 0 {
			if algo == "crc32" {
				_, _ = crcHash.Write(buf[:n])
			} else {
				_, _ = h.Write(buf[:n])
			}
			done += uint64(n)
			if progressFn != nil {
				progressFn(VerificationProgress{BytesDone: done, BytesTotal: total})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	if algo == "crc32" {
		return fmt.Sprintf("%08x", crcHash.Sum32()), nil
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyFileWithChannel adapta VerifyFile para um canal de progresso (como o
// mpsc do Rust): envia cada atualização para ch sem travar, pois o select com
// default descarta a amostra se o canal estiver cheio ou sem leitor. Se ch for
// nil, a verificação roda sem progresso nenhum.
func VerifyFileWithChannel(path string, expected models.ExpectedHash, ch chan<- VerificationProgress) (VerificationResult, error) {
	fn := func(p VerificationProgress) {
		select {
		case ch <- p:
		default:
		}
	}
	if ch == nil {
		fn = nil
	}
	return VerifyFile(path, expected, fn)
}
