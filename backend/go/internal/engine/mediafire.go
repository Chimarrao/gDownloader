package engine

import "fmt"

// shapeMediaFire aplica o filtro da pasta. A seleção compara o source_url
// (página normal_download), não o href do botão. Lista que fica vazia usa
// o mesmo texto que o download do Rust mostrava na interface.
func shapeMediaFire(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	files := append([]plannedFile(nil), planned.files...)
	if len(req.SelectedChildren) > 0 {
		files = keepMediaFireFiles(files, req.SelectedChildren)
	}
	if len(files) == 0 {
		return downloadPlan{}, fmt.Errorf("Pasta do MediaFire vazia ou sem arquivos acessíveis")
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

// keepMediaFireFiles fica só com os filhos cuja pageURL está na seleção.
// A comparação é links.normal_download, que é o sourceUrl do file-info.
func keepMediaFireFiles(files []plannedFile, selected []string) []plannedFile {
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
