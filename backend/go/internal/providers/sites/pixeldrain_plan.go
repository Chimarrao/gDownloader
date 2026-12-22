package sites

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// PlanDownload resolve um /u/<id> para o GET da API. O nome gravado no disco
// passa por pixelFilename: o /file-info mostra o nome cru, mas aqui uma barra
// viraria pasta e o arquivo sairia de dest_dir. apiBase vazio usa o site real.
func (p PixelDrainProvider) PlanDownload(ctx context.Context, client *http.Client, rawURL, apiBase string) (string, uint64, string, error) {
	target := p.ParseTarget(rawURL)
	if target == nil || target.ID == "" || target.Type != PixelDrainFile {
		return "", 0, "", fmt.Errorf("URL do PixelDrain inválida: %s", rawURL)
	}
	base := pixelAPIBase(apiBase)
	var meta pixelBody
	infoURL := base + "/api/file/" + url.PathEscape(target.ID) + "/info"
	status, err := pixelGET(ctx, client, infoURL, &meta)
	if err != nil {
		return "", 0, "", err
	}
	if status >= 400 {
		return "", 0, "", fmt.Errorf("pixeldrain file info %d", status)
	}
	name := pixelFilename(pixelText(meta.Name, "arquivo_pixeldrain"), "arquivo_pixeldrain")
	return name, pixelSize(meta.Size), base + "/api/file/" + url.PathEscape(target.ID), nil
}

// PlanList resolve um /l/<id> para a pasta e os arquivos. Não filtra por
// #item=N nem por selected_children: o motor faz o filtro depois, porque a
// mesma lista pode ser baixada inteira ou só com os itens marcados. Arquivo
// sem id fica com FetchURL vazio para o motor recusar com o erro do Rust.
func (p PixelDrainProvider) PlanList(ctx context.Context, client *http.Client, rawURL, apiBase string) (string, []PixelFile, error) {
	target := p.ParseTarget(rawURL)
	if target == nil || target.ID == "" || target.Type != PixelDrainList {
		return "", nil, fmt.Errorf("URL do PixelDrain inválida: %s", rawURL)
	}
	base := pixelAPIBase(apiBase)
	var meta pixelBody
	status, err := pixelGET(ctx, client, base+"/api/list/"+url.PathEscape(target.ID), &meta)
	if err != nil {
		return "", nil, err
	}
	if status >= 400 {
		return "", nil, fmt.Errorf("pixeldrain list info %d", status)
	}
	if meta.Files == nil {
		return "", nil, fmt.Errorf("Lista do PixelDrain sem arquivos")
	}
	title := pixelFilename(pixelText(meta.Title, "lista_pixeldrain"), "lista_pixeldrain")
	return title, pixelPlanFiles(*meta.Files, base), nil
}

// pixelPlanFiles converte o JSON da lista nos arquivos que o motor grava.
// O nome no disco usa arquivo_N quando a API não manda um nome utilizável.
func pixelPlanFiles(raw []pixelBody, base string) []PixelFile {
	files := make([]PixelFile, 0, len(raw))
	for index, item := range raw {
		fallback := fmt.Sprintf("arquivo_%d", index)
		file := PixelFile{
			Name: pixelFilename(pixelText(item.Name, fallback), fallback),
			Size: pixelSize(item.Size),
		}
		if item.MimeType != nil {
			file.Mime = *item.MimeType
		}
		if item.ID != nil && *item.ID != "" {
			file.PageURL = "https://pixeldrain.com/u/" + *item.ID
			file.FetchURL = base + "/api/file/" + url.PathEscape(*item.ID)
		}
		files = append(files, file)
	}
	return files
}
