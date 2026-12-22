package engine

import "fmt"

// shapeGofile aplica a regra do download do Rust. Sem marcas e com um arquivo
// só, grava direto no dest_path (files zera para a lista não mostrar filho).
// Com marcas, ou com mais de um arquivo, vira pasta — inclusive quando a marca
// deixa um único arquivo. Marca que não encontra ninguém é erro, não um download vazio.
func shapeGofile(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	files := append([]plannedFile(nil), planned.files...)
	if len(files) == 0 {
		return downloadPlan{}, fmt.Errorf("Gofile: nenhum arquivo encontrado neste link")
	}
	if len(req.SelectedChildren) > 0 {
		files = keepGofileFiles(files, req.SelectedChildren)
		if len(files) == 0 {
			return downloadPlan{}, fmt.Errorf("Gofile: nenhum arquivo selecionado disponível")
		}
	}
	if len(files) == 1 && len(req.SelectedChildren) == 0 {
		file := files[0]
		planned.folder = false
		planned.files = nil
		planned.fetchURL = file.fetchURL
		planned.filename = file.name
		planned.size = file.size
		planned.identity = identityKey(planned.provider, req.URL)
		return planned, nil
	}
	planned.folder = true
	planned.files = files
	planned.fetchURL = ""
	planned.size = 0
	for _, file := range files {
		planned.size += file.size
	}
	planned.identity = identityWith(planned.provider, req.URL, true, req.SelectedChildren)
	return planned, nil
}

// keepGofileFiles fica só com os filhos cuja pageURL está na seleção. A
// comparação é a URL pública https://gofile.io/d/<código>?file=<id>, não o
// link temporário da CDN.
func keepGofileFiles(files []plannedFile, selected []string) []plannedFile {
	want := make(map[string]bool, len(selected))
	for _, page := range selected {
		want[page] = true
	}
	kept := make([]plannedFile, 0, len(selected))
	for _, file := range files {
		if file.pageURL != "" && want[file.pageURL] {
			kept = append(kept, file)
		}
	}
	return kept
}
