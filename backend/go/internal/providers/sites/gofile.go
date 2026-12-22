package sites

import (
	"crypto/sha256"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// O Gofile exige que o User-Agent do hash seja o mesmo das requisições.
// Se os dois divergirem, a API responde error-notPremium para a sessão de convidado.
const gofileUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36"

// Sal copiado do wt.obf.js do site. Quando o Gofile rotacionar esse valor,
// a sessão de convidado passa a ser recusada e este texto precisa ser trocado.
const gofileWTSalt = "5d4f7g8sd45fsd"

// A janela do hash muda a cada 4 horas (14400 segundos). Fora dela o token do site não confere.
const gofileTokenWindow = 14400

// A criação de conta de convidado (POST /accounts) é limitada. Reusar a mesma
// sessão por 6 horas evita um 429 a cada link capturado.
const gofileTokenTTL = 6 * time.Hour

// GofileProvider lê links gofile.io/d/<código>. O código não é o arquivo:
// a API devolve um arquivo ou uma pasta de filhos, e o download pede o link
// temporário de cada um com o cookie da sessão.
type GofileProvider struct{}

// GofileFile é um arquivo já resolvido para a fila. Name é o nome no disco
// (barra e outros caracteres proibidos viram _). PageURL é o endereço estável
// que a interface manda em selected_children. FetchURL é o link temporário
// dos bytes e muda entre sessões, por isso não serve de identidade.
type GofileFile struct {
	Name     string
	Size     uint64
	Mime     string
	PageURL  string
	FetchURL string
}

// GofileResolved é o resultado de uma consulta à API, pronto para baixar.
// Folder falso significa um arquivo só, gravado direto no destino. Folder
// verdadeiro grava cada Files dentro de uma pasta chamada Title. Token entra
// no cookie accountToken; sem ele o link temporário responde 401.
type GofileResolved struct {
	Title  string
	Folder bool
	Token  string
	Files  []GofileFile
}

// gofileTokenMu protege a sessão em memória. Duas capturas ao mesmo tempo,
// sem esse mutex, criariam duas contas e gastariam a cota de POST /accounts.
var (
	gofileTokenMu     sync.Mutex
	gofileCachedToken string
	gofileTokenAt     time.Time
)

// Matches aceita só o host gofile.io (e www). O caminho não importa: a raiz
// do site ainda é Gofile no /detect, e o código /d/ é exigido só na hora de baixar.
func (p GofileProvider) Matches(rawURL string) bool {
	return HostMatches(rawURL, []string{"gofile.io", "www.gofile.io"})
}

// ContentID devolve o trecho depois de /d/. Vazio significa que a página não
// aponta para um conteúdo: /detect ainda diz Gofile, mas file-info e download recusam.
func (p GofileProvider) ContentID(rawURL string) string {
	segs := PathSegments(rawURL)
	if len(segs) >= 2 && segs[0] == "d" && segs[1] != "" {
		return segs[1]
	}
	return ""
}

// ChildSourceURL é o link estável de um filho. O link temporário da API muda;
// a interface marca o arquivo com este endereço, que o Rust também grava.
func (p GofileProvider) ChildSourceURL(contentID, fileID string) string {
	return fmt.Sprintf("https://gofile.io/d/%s?file=%s", contentID, fileID)
}

// websiteToken reproduz o hash que o site manda em X-Website-Token.
// A conta é SHA-256 de UA::en-US::token::janela::sal, em hexadecimal.
func (p GofileProvider) websiteToken(accountToken string) string {
	window := time.Now().Unix() / gofileTokenWindow
	payload := fmt.Sprintf("%s::en-US::%s::%d::%s", gofileUA, accountToken, window, gofileWTSalt)
	sum := sha256.Sum256([]byte(payload))
	return fmt.Sprintf("%x", sum)
}

// gofileAPIBase escolhe o servidor. override (teste) vence; senão a variável
// GDL_GOFILE_API; senão a API real. custom verdadeiro não grava o cache global,
// para um teste não deixar um token falso valendo por 6 horas.
func gofileAPIBase(override string) (base string, custom bool) {
	base = strings.TrimRight(strings.TrimSpace(override), "/")
	if base != "" {
		return base, true
	}
	base = strings.TrimRight(strings.TrimSpace(os.Getenv("GDL_GOFILE_API")), "/")
	if base != "" {
		return base, true
	}
	return "https://api.gofile.io", false
}

// invalidateGofileToken esquece a sessão. A próxima consulta cria outra,
// que é o que a API pede quando responde que a sessão de convidado expirou.
func invalidateGofileToken() {
	gofileTokenMu.Lock()
	gofileCachedToken = ""
	gofileTokenMu.Unlock()
}
