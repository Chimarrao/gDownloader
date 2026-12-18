package onedriveengine

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
)

// runDownload executa em background o download da pasta: cria um client com
// cookie jar, faz bootstrap do link, lista a árvore, filtra pelos filhos
// selecionados (se houver), soma o total, cria a pasta de destino e baixa um
// arquivo por vez; qualquer erro marca o job como error e encerra.
func runDownload(job *Job, rawURL, destPath string, selected map[string]bool) {
	client, err := newClient()
	if err != nil {
		job.fail(err)
		return
	}
	siteBase, rootPath, err := bootstrap(client, rawURL)
	if err != nil {
		job.fail(err)
		return
	}
	children, err := listRecursive(client, siteBase, rootPath, rootPath)
	if err != nil {
		job.fail(err)
		return
	}
	filtered := filterChildren(children, selected)
	if len(filtered) == 0 {
		job.fail(fmt.Errorf("pasta do OneDrive vazia ou sem arquivos selecionados"))
		return
	}
	job.setTotal(totalChildBytes(filtered))
	if err := os.MkdirAll(destPath, 0o755); err != nil {
		job.fail(fmt.Errorf("falha ao criar a pasta de destino: %w", err))
		return
	}
	for _, c := range filtered {
		if err := downloadOneFile(client, siteBase, destPath, c, job); err != nil {
			job.fail(err)
			return
		}
	}
	job.finish()
}

// filterChildren mantém só os filhos cujo SourceURL está em selected; com
// seleção vazia devolve a lista inteira. A seleção compara por SourceURL
// porque é o caminho server-relative estável que a interface devolve.
func filterChildren(children []ChildInfo, selected map[string]bool) []ChildInfo {
	if len(selected) == 0 {
		return children
	}
	var filtered []ChildInfo
	for _, c := range children {
		if selected[c.SourceURL] {
			filtered = append(filtered, c)
		}
	}
	return filtered
}

// totalChildBytes soma os tamanhos dos filhos escolhidos em int64 para o
// TotalBytes do job (o progresso e a UI trabalham com inteiro assinado).
func totalChildBytes(children []ChildInfo) int64 {
	var total int64
	for _, c := range children {
		total += int64(c.Size)
	}
	return total
}

// prepareDownloadTarget cria as subpastas do destino, mede o arquivo já
// existente para permitir retomada, avisa o job qual é o arquivo atual e
// sinaliza done=true (somando os bytes ao progresso) quando o arquivo no disco
// já tem o tamanho esperado.
func prepareDownloadTarget(destPath string, c ChildInfo, job *Job) (target string, existing int64, done bool, err error) {
	target = filepath.Join(destPath, filepath.FromSlash(c.Path))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", 0, false, fmt.Errorf("falha ao criar subpasta: %w", err)
	}
	if fi, err := os.Stat(target); err == nil {
		existing = fi.Size()
	}
	job.setCurrentFile(c.Path, c.Filename, int64(c.Size))
	if c.Size > 0 && uint64(existing) >= c.Size {
		job.addBytes(existing)
		job.addCurrentBytes(existing)
		return target, existing, true, nil
	}
	return target, existing, false, nil
}

// requestFileDownload monta a requisição GET de download no endpoint
// _layouts/15/download.aspx (SourceUrl escapado como segmento de query) e
// envia a origem. Com arquivo parcial pede Range bytes=existing-; 206 confirma
// a retomada, 400/416 descartam o parcial para recomeçar do zero e demais
// status >=400 viram erro.
func requestFileDownload(client *http.Client, siteBase string, c ChildInfo, existing int64) (*http.Response, bool, int64, error) {
	downloadURL := fmt.Sprintf("%s/_layouts/15/download.aspx?SourceUrl=%s", siteBase, url.PathEscape(c.SourceURL))
	req, err := http.NewRequest("GET", downloadURL, nil)
	if err != nil {
		return nil, false, existing, err
	}
	req.Header.Set("User-Agent", userAgent)
	if existing > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existing))
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false, existing, fmt.Errorf("falha ao baixar %s: %w", c.Filename, err)
	}
	resumed := false
	switch {
	case existing > 0 && resp.StatusCode == http.StatusPartialContent:
		resumed = true
	case existing > 0 && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusRequestedRangeNotSatisfiable):
		existing = 0
	case resp.StatusCode >= 400:
		resp.Body.Close()
		return nil, false, 0, fmt.Errorf("OneDrive HTTP %d ao baixar %s", resp.StatusCode, c.Filename)
	}
	return resp, resumed, existing, nil
}

// openDownloadFile abre o destino em modo append quando a retomada foi
// aceita; senão cria/trunca o arquivo para baixar desde o início.
func openDownloadFile(target string, resumed bool) (*os.File, error) {
	if resumed {
		f, err := os.OpenFile(target, os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return nil, fmt.Errorf("falha ao abrir arquivo de destino: %w", err)
		}
		return f, nil
	}
	f, err := os.Create(target)
	if err != nil {
		return nil, fmt.Errorf("falha ao abrir arquivo de destino: %w", err)
	}
	return f, nil
}

// streamDownloadBody lê o corpo em blocos de 256 KiB, grava em disco e soma
// cada bloco ao progresso do job e do arquivo atual; devolve os mesmos erros
// de escrita/conexão interrompida com o nome do arquivo.
func streamDownloadBody(body io.Reader, f *os.File, job *Job, filename string) error {
	buf := make([]byte, 256*1024)
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return fmt.Errorf("falha ao escrever em disco: %w", werr)
			}
			job.addBytes(int64(n))
			job.addCurrentBytes(int64(n))
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("conexão interrompida baixando %s: %w", filename, readErr)
		}
	}
}

// downloadOneFile baixa um arquivo achatado da árvore: cria a subpasta, pula
// se o disco já tem o tamanho esperado, retoma via Range quando possível e
// grava o corpo em disco atualizando o job e o progresso do arquivo atual.
func downloadOneFile(client *http.Client, siteBase, destPath string, c ChildInfo, job *Job) error {
	target, existing, done, err := prepareDownloadTarget(destPath, c, job)
	if err != nil || done {
		return err
	}
	resp, resumed, existing, err := requestFileDownload(client, siteBase, c, existing)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	f, err := openDownloadFile(target, resumed)
	if err != nil {
		return err
	}
	defer f.Close()
	// Sem isto o progresso reportado zerava a cada resume; o arquivo em disco
	// continuava correto (append), mas a UI voltava para 0% a cada retomada.
	if resumed {
		job.addBytes(existing)
		job.addCurrentBytes(existing)
	}
	return streamDownloadBody(resp.Body, f, job, c.Filename)
}
