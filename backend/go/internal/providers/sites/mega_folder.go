package sites

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// MegaFile é um arquivo dentro de uma pasta pública do Mega, já com nome aberto e chave própria.
// Path é o caminho relativo dentro da pasta (subpastas incluídas) e SourceURL é o link
// https://mega.nz/file/<handle>#<chave> que a interface devolve em selected_children.
type MegaFile struct {
	Handle    string
	Name      string
	Path      string
	Size      uint64
	Key       []byte
	SourceURL string
}

// MegaFolder é uma pasta pública já listada: nome e todos os arquivos, de todas as subpastas.
type MegaFolder struct {
	Handle string
	Name   string
	Files  []MegaFile
}

// megaNode é um nó da resposta de listagem. T diz o tipo: 0 arquivo, 1 pasta (2, 3 e 4 são raiz,
// lixeira e caixa de entrada, que não aparecem em link público). A e K vêm cifrados.
type megaNode struct {
	Handle string `json:"h"`
	Parent string `json:"p"`
	Type   int    `json:"t"`
	Attr   string `json:"a"`
	Key    string `json:"k"`
	Size   uint64 `json:"s"`
}

// megaDirectory guarda o que se precisa de cada pasta para montar caminhos: o pai e o nome.
type megaDirectory struct {
	parent string
	name   string
}

// ListFolder lista a pasta pública inteira (recursivo) com os nomes já abertos. Erros: *MegaAPIError
// embrulhado com a mensagem do Rust, resposta sem nós, ou falha de rede.
func (p MegaProvider) ListFolder(ctx context.Context, client *http.Client, target MegaTarget, apiBase string) (MegaFolder, error) {
	result, err := megaCall(ctx, client, megaAPIBase(apiBase), target.Handle, map[string]any{"a": "f", "c": 1, "r": 1})
	if err != nil {
		if apiErr, ok := err.(*MegaAPIError); ok {
			return MegaFolder{}, fmt.Errorf("Mega retornou erro %d ao listar a pasta pública", apiErr.Code)
		}
		return MegaFolder{}, err
	}
	var listing struct {
		Nodes []megaNode `json:"f"`
	}
	if json.Unmarshal(result, &listing) != nil || listing.Nodes == nil {
		return MegaFolder{}, fmt.Errorf("Resposta da pasta do Mega sem o campo de nós")
	}
	root := megaRootNode(listing.Nodes, target.Handle)
	folder := MegaFolder{Handle: target.Handle, Name: megaFolderName(root, target)}
	rootHandle := target.Handle
	if root != nil {
		rootHandle = root.Handle
	}
	folder.Files = megaCollectFiles(listing.Nodes, rootHandle, target.Key)
	if len(folder.Files) == 0 {
		// Pasta cuja raiz o Mega devolve com outro handle: tenta de novo sem filtrar pelo pai.
		folder.Files = megaCollectFiles(listing.Nodes, "", target.Key)
	}
	return folder, nil
}

// megaRootNode acha a raiz da pasta: o nó com o handle do link; senão uma pasta sem pai; senão
// qualquer pasta. Devolve nil se a lista não tem nenhuma pasta.
func megaRootNode(nodes []megaNode, handle string) *megaNode {
	for i := range nodes {
		if nodes[i].Handle == handle {
			return &nodes[i]
		}
	}
	for i := range nodes {
		if nodes[i].Type == 1 && nodes[i].Parent == "" {
			return &nodes[i]
		}
	}
	for i := range nodes {
		if nodes[i].Type == 1 {
			return &nodes[i]
		}
	}
	return nil
}

// megaFolderName abre o nome da pasta raiz; sem nome legível usa mega_<handle>, como o Rust.
func megaFolderName(root *megaNode, target MegaTarget) string {
	fallback := "mega_" + target.Handle
	if root == nil {
		return fallback
	}
	nodeKey := megaOwnKey(root.Key, target.Key)
	name := MegaDecryptName(root.Attr, megaAttrKey(nodeKey, false))
	return megaSafeName(name, fallback)
}

// megaOwnKey abre a chave do nó. O campo k é "<dono>:<chave cifrada>"; vale o que vem depois do
// último ":". A abertura usa a chave da pasta (AES-ECB).
func megaOwnKey(field string, sharedKey []byte) []byte {
	if at := strings.LastIndex(field, ":"); at >= 0 {
		field = field[at+1:]
	}
	return MegaDecryptNodeKey(sharedKey, MegaBase64Decode(field))
}

// megaSafeName deixa o nome seguro para o disco: troca caracteres proibidos e recusa "." e "..".
func megaSafeName(name, fallback string) string {
	safe := SanitizeFilename(name, fallback)
	if safe == "" || safe == "." || safe == ".." {
		return fallback
	}
	return safe
}

// megaCollectFiles percorre os nós e devolve os arquivos que estão sob rootHandle (todos, se
// rootHandle for vazio). Arquivo sem chave legível é ignorado, como no Rust.
func megaCollectFiles(nodes []megaNode, rootHandle string, sharedKey []byte) []MegaFile {
	directories := megaDirectories(nodes, sharedKey)
	seen := map[string]bool{}
	var files []MegaFile
	for _, node := range nodes {
		if node.Type != 0 || node.Handle == "" || seen[node.Handle] {
			continue
		}
		if rootHandle != "" && !megaUnder(node.Parent, rootHandle, directories) {
			continue
		}
		file, ok := megaBuildFile(node, rootHandle, directories, sharedKey)
		if !ok {
			continue
		}
		seen[node.Handle] = true
		files = append(files, file)
	}
	return files
}

// megaBuildFile abre chave e nome de um arquivo e monta o caminho relativo dentro da pasta.
func megaBuildFile(node megaNode, rootHandle string, directories map[string]megaDirectory, sharedKey []byte) (MegaFile, bool) {
	nodeKey := megaOwnKey(node.Key, sharedKey)
	attrKey := megaAttrKey(nodeKey, true)
	if attrKey == nil {
		return MegaFile{}, false
	}
	fallback := "mega_" + node.Handle
	name := megaSafeName(MegaDecryptName(node.Attr, attrKey), fallback)
	path := name
	if segments := megaSegments(node.Parent, rootHandle, directories); len(segments) > 0 {
		path = strings.Join(segments, "/") + "/" + name
	}
	return MegaFile{
		Handle: node.Handle, Name: name, Path: path, Size: node.Size, Key: nodeKey,
		SourceURL: "https://mega.nz/file/" + node.Handle + "#" + MegaBase64Encode(nodeKey),
	}, true
}

// megaDirectories indexa as pastas por handle, com o nome já aberto (pasta ilegível vira
// mega_<handle>). É o mapa que permite subir de um arquivo até a raiz.
func megaDirectories(nodes []megaNode, sharedKey []byte) map[string]megaDirectory {
	directories := map[string]megaDirectory{}
	for _, node := range nodes {
		if node.Type != 1 || node.Handle == "" {
			continue
		}
		name := MegaDecryptName(node.Attr, megaAttrKey(megaOwnKey(node.Key, sharedKey), false))
		directories[node.Handle] = megaDirectory{parent: node.Parent, name: megaSafeName(name, "pasta_mega")}
	}
	return directories
}

// megaUnder diz se a pasta `start` é a raiz ou fica dentro dela. O limite de passos protege contra
// uma listagem malformada em que as pastas apontam umas para as outras em círculo.
func megaUnder(start, rootHandle string, directories map[string]megaDirectory) bool {
	current := start
	for steps := 0; current != "" && steps <= len(directories); steps++ {
		if current == rootHandle {
			return true
		}
		current = directories[current].parent
	}
	return false
}

// megaSegments devolve os nomes das subpastas entre a raiz e o arquivo, de fora para dentro.
func megaSegments(start, rootHandle string, directories map[string]megaDirectory) []string {
	var segments []string
	current := start
	for steps := 0; current != "" && steps <= len(directories); steps++ {
		if rootHandle != "" && current == rootHandle {
			break
		}
		directory, known := directories[current]
		if !known {
			break
		}
		segments = append([]string{directory.name}, segments...)
		current = directory.parent
	}
	return segments
}
