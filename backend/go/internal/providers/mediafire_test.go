package providers

import "testing"

func TestMediaFireExtraiChaveNomeELink(t *testing.T) {
	p := MediaFireProvider{}
	key := p.ExtractFolderKey("https://www.mediafire.com/folder/abc123/nome#sub")
	if key == nil || *key != "abc123" {
		t.Fatalf("chave: %v", key)
	}
	sub := p.ExtractSelectedSubfolderKey("https://www.mediafire.com/folder/abc123/nome#sub")
	if sub == nil || *sub != "sub" {
		t.Fatalf("subpasta: %v", sub)
	}
	name := p.ExtractFilenameFromURL("https://www.mediafire.com/file/zzzz/filme.mkv/file")
	if name == nil || *name != "filme.mkv" {
		t.Fatalf("nome: %v", name)
	}
	link := p.ExtractDirectLink(`<a id="downloadButton" href="https://download.mediafire.com/get/x">baixar</a>`)
	if link == nil || *link != "https://download.mediafire.com/get/x" {
		t.Fatalf("link: %v", link)
	}
}

func TestMediaFireTamanhoVemComoTexto(t *testing.T) {
	if got := mediafireFileSize(map[string]interface{}{"size": "42"}); got != 42 {
		t.Fatalf("tamanho: %d", got)
	}
	if got := mediafireFileSize(map[string]interface{}{"size": 42}); got != 0 {
		t.Fatalf("número solto não é o formato da API: %d", got)
	}
}
