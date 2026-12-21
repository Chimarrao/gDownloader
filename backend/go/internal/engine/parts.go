package engine

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"gdownloader-go/internal/providers/sites"
)

// transfer baixa a URL para dest. Com mais de uma parte e servidor que aceita
// Range, grava dest.part0, dest.part1... e junta no final. Sem Range, usa um
// fluxo só. Os nomes batem com o Rust para um parcial poder ser retomado.
func transfer(ctx context.Context, database *sql.DB, client *http.Client, rawURL, dest string, partCount uint32, headers http.Header, onProgress ProgressFunc, pace func(uint64)) (uint64, error) {
	if client == nil {
		client = &http.Client{Timeout: 0}
	}
	meta, err := probeTransfer(ctx, client, rawURL, headers)
	if err != nil || !meta.ranges || meta.size == 0 || partCount < 2 {
		return Fetch(ctx, client, rawURL, dest, onProgress, headers, pace)
	}
	parts := sites.BuildParts(meta.size, int(partCount))
	if len(parts) < 2 {
		return Fetch(ctx, client, rawURL, dest, onProgress, headers, pace)
	}
	key := sites.DirectHTTPProvider{}.DownloadKey(rawURL, dest)
	if err := dropStaleParts(ctx, database, key, dest, parts, meta.etag, meta.lastModified); err != nil {
		return 0, err
	}
	if err := runParts(ctx, database, client, rawURL, dest, key, meta, parts, headers, onProgress, pace); err != nil {
		return sumParts(dest, parts), err
	}
	paths := make([]string, len(parts))
	for i, part := range parts {
		paths[i] = partFile(dest, part.Index)
	}
	if err := sites.MergePartsInto(dest, paths, meta.size); err != nil {
		return sumParts(dest, parts), fmt.Errorf("juntar partes de %s: %w", dest, err)
	}
	clearParts(ctx, database, key)
	if onProgress != nil {
		onProgress(meta.size, meta.size)
	}
	return meta.size, nil
}

// runParts dispara uma goroutine por parte e cancela as demais no primeiro
// erro; depois do WaitGroup devolve esse erro para transfer decidir o retorno.
func runParts(ctx context.Context, database *sql.DB, client *http.Client, rawURL, dest, key string, meta probeResult, parts []sites.PartRange, headers http.Header, onProgress ProgressFunc, pace func(uint64)) error {
	partCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	progress := newPartsProgress(ctx, database, key, rawURL, meta, dest, parts, onProgress, pace)
	var once sync.Once
	var partErr error
	var group sync.WaitGroup
	for position, part := range parts {
		group.Add(1)
		go func(position int, part sites.PartRange) {
			defer group.Done()
			err := copyPart(partCtx, client, rawURL, partFile(dest, part.Index), part, headers, func(got uint64) {
				progress.update(position, got)
			})
			// Grava o ponto final da parte (inclusive quando parou por erro ou pausa).
			progress.flush(position)
			if err != nil {
				once.Do(func() {
					partErr = err
					cancel()
				})
			}
		}(position, part)
	}
	group.Wait()
	progress.report()
	return partErr
}

// Intervalos mínimos entre duas gravações no banco (por parte) e entre dois avisos de progresso.
// Antes cada bloco de 32 KiB gerava um UPSERT no SQLite, um stat() por parte e um evento para a
// interface: com vários downloads isso eram milhares de gravações por segundo.
const (
	partSaveInterval      = 2 * time.Second
	progressEventInterval = 150 * time.Millisecond
)

// partsProgress soma o avanço das partes na memória (um contador por parte) e só toca no banco e
// na interface de tempos em tempos.
type partsProgress struct {
	ctx        context.Context
	database   *sql.DB
	key        string
	rawURL     string
	meta       probeResult
	parts      []sites.PartRange
	onProgress ProgressFunc
	pace       func(uint64)

	got []atomic.Uint64

	mu         sync.Mutex
	lastReport time.Time
	lastSave   []time.Time
}

// newPartsProgress parte dos bytes que cada .partN já tem no disco (um stat por parte, uma vez só).
func newPartsProgress(ctx context.Context, database *sql.DB, key, rawURL string, meta probeResult, dest string, parts []sites.PartRange, onProgress ProgressFunc, pace func(uint64)) *partsProgress {
	progress := &partsProgress{
		ctx: ctx, database: database, key: key, rawURL: rawURL, meta: meta, parts: parts,
		onProgress: onProgress, pace: pace,
		got: make([]atomic.Uint64, len(parts)), lastSave: make([]time.Time, len(parts)),
	}
	for position, part := range parts {
		progress.got[position].Store(existingPartSize(partFile(dest, part.Index)))
	}
	return progress
}

// total soma os bytes de todas as partes, sem tocar no disco.
func (p *partsProgress) total() uint64 {
	var sum uint64
	for position := range p.got {
		sum += p.got[position].Load()
	}
	return sum
}

// update é chamado a cada bloco gravado de uma parte: atualiza o contador, aplica o limite de
// velocidade e, no máximo a cada intervalo, persiste a parte e avisa a interface.
func (p *partsProgress) update(position int, got uint64) {
	p.got[position].Store(got)
	total := p.total()
	if p.pace != nil {
		p.pace(total)
	}
	now := time.Now()
	p.mu.Lock()
	reportDue := now.Sub(p.lastReport) >= progressEventInterval
	if reportDue {
		p.lastReport = now
	}
	saveDue := now.Sub(p.lastSave[position]) >= partSaveInterval
	if saveDue {
		p.lastSave[position] = now
	}
	p.mu.Unlock()
	if saveDue {
		savePart(p.ctx, p.database, p.key, p.rawURL, p.meta, p.parts[position], got)
	}
	if reportDue && p.onProgress != nil {
		p.onProgress(total, p.meta.size)
	}
}

// flush grava no banco o valor atual da parte (usado quando a parte termina ou para).
func (p *partsProgress) flush(position int) {
	savePart(p.ctx, p.database, p.key, p.rawURL, p.meta, p.parts[position], p.got[position].Load())
}

// report avisa a interface do total atual, sem esperar o intervalo.
func (p *partsProgress) report() {
	if p.onProgress != nil {
		p.onProgress(p.total(), p.meta.size)
	}
}

// copyPart baixa a faixa de uma parte para path: se o arquivo já tem bytes,
// pede o restante via Range e continua com append; parte completa só reporta
// onChunk(partLen) sem tocar na rede.
func copyPart(ctx context.Context, client *http.Client, rawURL, path string, part sites.PartRange, headers http.Header, onChunk func(uint64)) error {
	already := existingPartSize(path)
	partLen := part.End - part.Start + 1
	if already >= partLen {
		onChunk(partLen)
		return nil
	}
	resp, err := requestPart(ctx, client, rawURL, path, part, already, headers)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	file, err := openPartFile(path, part.Index, already)
	if err != nil {
		return err
	}
	defer file.Close()
	// Grava em blocos grandes (menos chamadas ao disco) e descarrega tudo ao terminar, pausar ou falhar,
	// para a retomada continuar do tamanho real do arquivo.
	buffered := bufio.NewWriterSize(file, writeBufferSize)
	copyErr := copyPartBody(buffered, resp.Body, part.Index, already, onChunk)
	if flushErr := buffered.Flush(); copyErr == nil && flushErr != nil {
		copyErr = fmt.Errorf("gravar parte %d: %w", part.Index, flushErr)
	}
	return copyErr
}

// existingPartSize devolve o tamanho de um arquivo de parte regular já no
// disco, ou 0 se ele não existir ou for diretório.
func existingPartSize(path string) uint64 {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return 0
	}
	return uint64(info.Size())
}

// requestPart cria a pasta da parte, monta o GET com Range a partir de already
// e exige 206 Partial Content; qualquer falha preserva as mensagens usadas
// pelo retry e fecha o corpo quando o status não é o esperado.
func requestPart(ctx context.Context, client *http.Client, rawURL, path string, part sites.PartRange, already uint64, headers http.Header) (*http.Response, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("criar pasta da parte: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("montar parte: %w", err)
	}
	copyHeaders(req.Header, headers)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", part.Start+already, part.End))
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("baixar parte %d: %w", part.Index, err)
	}
	if resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		return nil, fmt.Errorf("parte %d respondeu %s", part.Index, resp.Status)
	}
	return resp, nil
}

// openPartFile abre path em append quando já havia bytes ou truncando quando
// começa do zero; o erro identifica o índice da parte para diagnóstico.
func openPartFile(path string, index int, already uint64) (*os.File, error) {
	flags := os.O_CREATE | os.O_WRONLY
	if already > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	file, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return nil, fmt.Errorf("abrir parte %d: %w", index, err)
	}
	return file, nil
}

// copyPartBody copia o corpo da resposta para dst em blocos de 32 KiB,
// somando os bytes aos já existentes e chamando onChunk a cada bloco escrito;
// erros de gravação e leitura citam o índice da parte.
func copyPartBody(dst io.Writer, body io.Reader, index int, initial uint64, onChunk func(uint64)) error {
	buf := make([]byte, 128*1024)
	got := initial
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			if _, err := dst.Write(buf[:n]); err != nil {
				return fmt.Errorf("gravar parte %d: %w", index, err)
			}
			got += uint64(n)
			onChunk(got)
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("ler parte %d: %w", index, readErr)
		}
	}
}

// savePart grava ou atualiza em direct_http_parts o progresso de uma parte
// (chave download_key+part_index, etag, datas, faixa e bytes); database nil
// desliga a persistência sem afetar o download.
func savePart(ctx context.Context, database *sql.DB, key, rawURL string, meta probeResult, part sites.PartRange, got uint64) {
	if database == nil {
		return
	}
	_, _ = database.ExecContext(ctx, `
		INSERT INTO direct_http_parts (
			download_key, part_index, url, etag, last_modified, start_byte, end_byte, bytes_downloaded, updated_at
		) VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(download_key, part_index) DO UPDATE SET
			url = excluded.url, etag = excluded.etag, last_modified = excluded.last_modified,
			start_byte = excluded.start_byte, end_byte = excluded.end_byte,
			bytes_downloaded = excluded.bytes_downloaded, updated_at = excluded.updated_at`,
		key, part.Index, rawURL, nullText(meta.etag), nullText(meta.lastModified),
		part.Start, part.End, got, time.Now().Unix(),
	)
}

// dropStaleParts compara ETag e Last-Modified das partes salvas com os do
// servidor; se qualquer linha divergir, limpa o registro da chave e apaga os
// .partN em disco para a transferência recomeçar com metadados atuais.
func dropStaleParts(ctx context.Context, database *sql.DB, key, dest string, parts []sites.PartRange, etag, lastModified string) error {
	if database == nil {
		return nil
	}
	rows, err := database.QueryContext(ctx, `
		SELECT etag, last_modified FROM direct_http_parts WHERE download_key = ?`, key)
	if err != nil {
		return fmt.Errorf("ler partes de %s: %w", key, err)
	}
	defer rows.Close()
	stale := false
	for rows.Next() {
		var storedEtag, storedModified sql.NullString
		if err := rows.Scan(&storedEtag, &storedModified); err != nil {
			return fmt.Errorf("ler partes de %s: %w", key, err)
		}
		if storedEtag.String != etag || storedModified.String != lastModified {
			stale = true
		}
	}
	if !stale {
		return nil
	}
	clearParts(ctx, database, key)
	for _, part := range parts {
		_ = os.Remove(partFile(dest, part.Index))
	}
	return nil
}

func clearParts(ctx context.Context, database *sql.DB, key string) {
	if database == nil {
		return
	}
	_, _ = database.ExecContext(ctx, `DELETE FROM direct_http_parts WHERE download_key = ?`, key)
}

// sumParts soma os tamanhos dos arquivos .partN existentes no disco e ignora
// partes ainda ausentes ou diretórios, devolvendo o total já baixado.
func sumParts(dest string, parts []sites.PartRange) uint64 {
	var total uint64
	for _, part := range parts {
		info, err := os.Stat(partFile(dest, part.Index))
		if err == nil && !info.IsDir() {
			total += uint64(info.Size())
		}
	}
	return total
}

func partFile(dest string, index int) string {
	return fmt.Sprintf("%s.part%d", dest, index)
}

func copyHeaders(dst, src http.Header) {
	for key, values := range src {
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}

func nullText(value string) any {
	if value == "" {
		return nil
	}
	return value
}
