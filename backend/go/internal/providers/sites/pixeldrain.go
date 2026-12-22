package sites

import (
	"os"
	"strconv"
	"strings"
)

// PixelDrainProvider reconhece links do PixelDrain. O site tem API própria:
// /u/<id> é um arquivo e /l/<id> é uma lista. O fragmento #item=N é lido, mas
// nem o file-info nem o download filtram por ele — a lista inteira volta, e
// quem escolhe arquivos é selected_children (igual ao provider Rust).
type PixelDrainProvider struct{}

// PixelDrainTargetType distingue um arquivo (/u/<id>) de uma lista (/l/<id>).
type PixelDrainTargetType string

const (
	// PixelDrainFile marca o link /u/<id>, que aponta para um arquivo só.
	PixelDrainFile PixelDrainTargetType = "file"
	// PixelDrainList marca o link /l/<id>, que aponta para uma lista de arquivos.
	PixelDrainList PixelDrainTargetType = "list"
)

// PixelDrainTarget é o alvo extraído da URL: tipo, id e, nas listas, o índice
// do fragmento #item=N (0 quando o fragmento não traz um número).
type PixelDrainTarget struct {
	Type          PixelDrainTargetType
	ID            string
	SelectedIndex int
}

// PixelFile é um arquivo de uma lista, já com nome seguro para gravar no disco.
// PageURL é o link https://pixeldrain.com/u/<id> que a interface manda quando o
// usuário marca só alguns arquivos. FetchURL é de onde os bytes saem (a API,
// que nos testes aponta para um servidor local).
type PixelFile struct {
	Name     string
	Size     uint64
	Mime     string
	PageURL  string
	FetchURL string
}

// pixelBody é o JSON da API de arquivo e de lista. Ponteiros separam campo
// ausente de string vazia ou zero, porque o Rust trata os dois de jeito diferente.
type pixelBody struct {
	ID       *string      `json:"id"`
	Name     *string      `json:"name"`
	Title    *string      `json:"title"`
	Size     *uint64      `json:"size"`
	MimeType *string      `json:"mime_type"`
	Files    *[]pixelBody `json:"files"`
}

// Matches aceita qualquer URL cujo host seja pixeldrain.com ou www.pixeldrain.com.
// O formato do caminho (/u/ ou /l/) não entra aqui: o Rust também casa só o host,
// e o /detect precisa continuar devolvendo "PixelDrain" até para um caminho estranho.
func (p PixelDrainProvider) Matches(rawURL string) bool {
	return HostMatches(rawURL, []string{"pixeldrain.com", "www.pixeldrain.com"})
}

// ParseTarget lê os dois primeiros segmentos do caminho. /u/<id> vira arquivo,
// /l/<id> vira lista com o índice do fragmento, e qualquer outro formato devolve nil.
func (p PixelDrainProvider) ParseTarget(rawURL string) *PixelDrainTarget {
	if !p.Matches(rawURL) {
		return nil
	}
	segments := PathSegments(rawURL)
	if len(segments) < 2 || segments[1] == "" {
		return nil
	}
	switch segments[0] {
	case "u":
		return &PixelDrainTarget{Type: PixelDrainFile, ID: segments[1]}
	case "l":
		return &PixelDrainTarget{
			Type: PixelDrainList, ID: segments[1], SelectedIndex: p.ExtractSelectedIndex(rawURL),
		}
	default:
		return nil
	}
}

// ExtractSelectedIndex procura o primeiro item=N do fragmento (#item=2&outra=1).
// Sem fragmento, sem o par, ou com texto que não é um inteiro, devolve 0.
// ParseURL não serve aqui: ele corta o # antes de ler, e o índice sumiria.
func (p PixelDrainProvider) ExtractSelectedIndex(rawURL string) int {
	_, fragment, found := strings.Cut(rawURL, "#")
	if !found {
		return 0
	}
	for _, part := range strings.Split(fragment, "&") {
		raw, ok := strings.CutPrefix(part, "item=")
		if !ok {
			continue
		}
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			continue
		}
		return value
	}
	return 0
}

// pixelAPIBase escolhe o servidor da API. override vem do teste do motor.
// Vazio usa GDL_PIXELDRAIN_API, para o e2e apontar um servidor local sem
// bater no site real. Sem os dois, a chamada vai para https://pixeldrain.com.
func pixelAPIBase(override string) string {
	base := strings.TrimRight(strings.TrimSpace(override), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(os.Getenv("GDL_PIXELDRAIN_API")), "/")
	}
	if base == "" {
		return "https://pixeldrain.com"
	}
	return base
}

// pixelFilename troca barra e os outros caracteres proibidos por underscore e
// recusa nome vazio, "." e "..", para o arquivo não sair da pasta de destino.
func pixelFilename(name, fallback string) string {
	safe := SanitizeFilename(name, fallback)
	if safe == "" || safe == "." || safe == ".." {
		return fallback
	}
	return safe
}

// pixelText devolve o texto do campo ou o fallback quando o JSON não trouxe a chave.
// String vazia continua vazia: é o unwrap_or do Rust, que só troca null.
func pixelText(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

// pixelSize devolve o tamanho em bytes, ou 0 quando a API não mandou o campo.
func pixelSize(value *uint64) uint64 {
	if value == nil {
		return 0
	}
	return *value
}
