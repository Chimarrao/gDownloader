package sites

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// DirectHTTPProvider é o link solto: qualquer URL http(s) de um site que nenhum provider conhece. O
// download em si é do motor (engine/fetch.go e engine/parts.go); aqui ficam as regras do link, a
// chave de retomada e a divisão em partes paralelas.
type DirectHTTPProvider struct{}

// PartRange é o pedaço de um arquivo baixado por uma conexão: bytes de Start a End (inclusive).
type PartRange struct {
	Index int
	Start uint64
	End   uint64
}

// Matches diz se a URL é http ou https.
func (p DirectHTTPProvider) Matches(rawURL string) bool {
	u := ParseURL(rawURL)
	if u == nil {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

// CleanURL tira o fragmento (#...) e os espaços das pontas: o fragmento não muda o arquivo.
func (p DirectHTTPProvider) CleanURL(rawURL string) string {
	if idx := strings.Index(rawURL, "#"); idx >= 0 {
		rawURL = rawURL[:idx]
	}
	return strings.TrimSpace(rawURL)
}

// DownloadKey é a chave da retomada de um download: a URL limpa e o destino, separados por quebra
// de linha. É a mesma chave que as partes gravam na tabela direct_http_parts.
func (p DirectHTTPProvider) DownloadKey(rawURL, destPath string) string {
	return p.CleanURL(rawURL) + "\n" + destPath
}

// BuildParts divide o arquivo em até parallelParts pedaços de pelo menos 2 MiB cada.
func BuildParts(totalBytes uint64, parallelParts int) []PartRange {
	const minPartSize uint64 = 2 * 1024 * 1024
	// Mesma regra do Rust (direct_http.rs build_parts): floor(total/minPart),
	// mínimo 1. Isso garante o mesmo número de .partN nas duas pontas, para um
	// download pausado no Rust continuar no motor Go.
	usefulParts := int(totalBytes / minPartSize)
	if usefulParts < 1 {
		usefulParts = 1
	}
	partCount := parallelParts
	if partCount > usefulParts {
		partCount = usefulParts
	}
	if partCount < 1 {
		partCount = 1
	}
	var out []PartRange
	for i := 0; i < partCount; i++ {
		start := (totalBytes * uint64(i)) / uint64(partCount)
		end := ((totalBytes * uint64(i+1)) / uint64(partCount)) - 1
		// for last part ensure end = total-1
		if i == partCount-1 {
			end = totalBytes - 1
		}
		out = append(out, PartRange{Index: i, Start: start, End: end})
	}
	return out
}

// MergePartsInto junta as partes no destino: a primeira vira o arquivo ".merging" por rename e as
// outras são anexadas nela (uma única cópia no disco, sem dobrar o espaço); por fim o arquivo ganha o
// nome final. Cada parte é apagada depois de anexada.
func MergePartsInto(destPath string, partPaths []string, totalBytes uint64) error {
	if len(partPaths) == 0 {
		return fmt.Errorf("nenhuma parte para juntar")
	}
	merging := destPath + ".merging"
	_ = os.Remove(merging)
	if err := os.Rename(partPaths[0], merging); err != nil {
		return err
	}
	out, err := os.OpenFile(merging, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer out.Close()

	buf := make([]byte, 1024*1024)
	for _, partPath := range partPaths[1:] {
		f, err := os.Open(partPath)
		if err != nil {
			return err
		}
		for {
			n, err := f.Read(buf)
			if n > 0 {
				if _, werr := out.Write(buf[:n]); werr != nil {
					f.Close()
					return werr
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				f.Close()
				return err
			}
		}
		f.Close()
		_ = os.Remove(partPath)
	}
	_ = out.Close()
	_ = os.Remove(destPath)
	return os.Rename(merging, destPath)
}
