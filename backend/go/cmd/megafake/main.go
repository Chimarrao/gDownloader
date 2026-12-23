// Command megafake imprime, em JSON, o conteúdo do Mega falso usado nos testes (pasta com
// subpastas, arquivos cifrados de verdade e os links). O e2e em Python usa essa saída para
// responder como se fosse o Mega, sem precisar de AES nem de rede.
//
// Uso (de dentro de backend/go): go run ./cmd/megafake > ../../tools/e2e/mega_fixture.json
package main

import (
	"encoding/json"
	"os"

	"gdownloader-go/internal/providers/sites/megafake"
)

// main gera sempre o mesmo conteúdo (as chaves vêm de uma semente fixa).
func main() {
	files := []megafake.File{
		{Path: "raiz.txt", Content: []byte("mega raiz")},
		{Path: "serie/ep1.bin", Content: []byte("episodio um do e2e")},
		{Path: "serie/extras/making.bin", Content: []byte("extra")},
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", " ")
	if err := encoder.Encode(megafake.Dump(files)); err != nil {
		os.Exit(1)
	}
}
