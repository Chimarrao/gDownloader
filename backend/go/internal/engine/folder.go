package engine

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// applySelection ajusta o plano quando o pedido traz arquivos marcados.
// Gofile tem regra própria (um arquivo marcado ainda vai para uma pasta).
// Pasta do MediaFire filtra pelo source_url. Pasta do PixelDrain passa pelo
// filtro e ganha identidade ::folder::. Arquivo solto só muda a identidade
// se houver seleção, para bater com download_identity_key do Rust.
func applySelection(planned downloadPlan, req AddRequest) (downloadPlan, error) {
	if planned.provider == "Gofile" {
		return shapeGofile(planned, req)
	}
	if planned.provider == "MediaFire" && planned.folder {
		return shapeMediaFire(planned, req)
	}
	if planned.provider == "Google Drive" && planned.folder {
		return shapeGoogleDrive(planned, req)
	}
	if planned.provider == "OneDrive" && planned.folder {
		return shapeOneDrive(planned, req)
	}
	if planned.provider == "pCloud" && planned.folder {
		return shapePCloud(planned, req)
	}
	if planned.provider == "Mega" && planned.folder {
		return shapeMega(planned, req)
	}
	if planned.provider == "Terabox" && planned.folder {
		return shapeTerabox(planned, req)
	}
	if planned.provider == "YouTube" {
		return shapeYouTube(planned, req)
	}
	if planned.provider == "Send.now" && planned.folder {
		return shapeSendNow(planned, req)
	}
	if planned.provider == "1Fichier" && planned.folder {
		return shapeFichier(planned, req)
	}
	if planned.provider == "Transfer.it" && planned.folder {
		return shapeTransferIt(planned, req)
	}
	if planned.provider == "BRFiles" && planned.folder {
		return shapeBrfiles(planned, req)
	}
	if planned.provider == "BRUpload" && planned.folder {
		return shapeBrupload(planned, req)
	}
	if planned.provider == "Drime" && planned.folder {
		return shapeDrime(planned, req)
	}
	if planned.provider == "Internet Archive" && planned.folder {
		return shapeArchive(planned, req)
	}
	if !planned.folder {
		if len(req.SelectedChildren) > 0 {
			planned.identity = identityWith(planned.provider, req.URL, false, req.SelectedChildren)
		}
		return planned, nil
	}
	return prepareFolder(planned, req.URL, req.SelectedChildren)
}

// prepareFolder deixa no plano só os arquivos que vão para o disco, soma o
// tamanho e troca a identidade para pasta. A identidade temporária do plan()
// ainda diz ::file::, e gravar isso faria a fila tratar a lista como arquivo.
func prepareFolder(planned downloadPlan, rawURL string, selected []string) (downloadPlan, error) {
	files, err := keepPixelFiles(planned.files, selected)
	if err != nil {
		return downloadPlan{}, err
	}
	planned.files = files
	planned.size = 0
	for _, file := range files {
		planned.size += file.size
	}
	planned.identity = identityWith(planned.provider, rawURL, true, selected)
	planned.folder = true
	return planned, nil
}

// keepPixelFiles aplica selected_children. Vazio mantém a lista inteira.
// Com marcas, fica só quem tem pageURL igual a uma delas (o Rust compara
// https://pixeldrain.com/u/<id>). Lista que fica vazia, ou arquivo sem id,
// devolve o mesmo texto que o provider Rust mostrava na interface.
func keepPixelFiles(files []plannedFile, selected []string) ([]plannedFile, error) {
	kept := files
	if len(selected) > 0 {
		want := make(map[string]bool, len(selected))
		for _, page := range selected {
			want[page] = true
		}
		kept = nil
		for _, file := range files {
			if file.pageURL != "" && want[file.pageURL] {
				kept = append(kept, file)
			}
		}
	}
	if len(kept) == 0 {
		return nil, fmt.Errorf("Lista do PixelDrain vazia")
	}
	for _, file := range kept {
		if file.fetchURL == "" {
			return nil, fmt.Errorf("Arquivo da lista do PixelDrain sem ID")
		}
	}
	return kept, nil
}

// transferItem baixa o plano de uma tentativa. Arquivo único segue o caminho
// de partes paralelas. Pasta baixa um arquivo de cada vez, em fluxo único,
// para não abrir várias conexões nem juntar partes no disco.
func (s *Service) transferItem(ctx context.Context, client *http.Client, snapshot Item) (uint64, error) {
	if snapshot.Provider == "YouTube" {
		return s.transferYouTube(ctx, snapshot)
	}
	planned, err := s.plan(ctx, withCaptchaToken(snapshot.URL, snapshot.CaptchaToken))
	if err != nil {
		return snapshot.BytesDownloaded, err
	}
	planned, err = applySelection(planned, AddRequest{URL: snapshot.URL, SelectedChildren: snapshot.SelectedChildren})
	if err != nil {
		return snapshot.BytesDownloaded, err
	}
	if planned.provider == "Google Drive" {
		ctx = withDriveCheck(ctx)
	}
	if planned.failure != nil {
		return snapshot.BytesDownloaded, planned.failure
	}
	if !planned.folder {
		if planned.provider == "Google Drive" {
			snapshot.ParallelParts = 1
			removeHTMLPartial(snapshot.DestPath)
		}
		if planned.job != nil {
			return s.transferHelperJob(ctx, snapshot, planned.job)
		}
		if planned.acquire != nil {
			// Um fluxo só: o TeraBox limita a banda por conta, e mais conexões não aceleram.
			snapshot.ParallelParts = 1
			got, err := planned.acquire(ctx, client)
			if err != nil {
				return snapshot.BytesDownloaded, err
			}
			defer got.release()
			planned.fetchURL, planned.header = got.url, got.header
		}
		return s.transferOne(ctx, client, snapshot, planned)
	}
	s.rememberFolder(snapshot.ID, planned)
	return s.transferFolder(ctx, client, snapshot.ID, snapshot.DestPath, planned)
}

// transferOne baixa um arquivo para dest_path, com as partes que o volume
// permite e o aviso de "Lendo" na junção. É o caminho que já existia no run.
func (s *Service) transferOne(ctx context.Context, client *http.Client, snapshot Item, planned downloadPlan) (uint64, error) {
	started := time.Now()
	base := bytesOnDisk(snapshot.DestPath)
	pacer := s.newPacer(snapshot.ID, started, base)
	ctx = withBodyDecrypter(ctx, planned.decrypt)
	return transfer(ctx, s.db, client, planned.fetchURL, snapshot.DestPath, effectiveParts(snapshot.DestPath, snapshot.ParallelParts), planned.header, func(got, total uint64) {
		s.report(snapshot.ID, got, total, started, base)
	}, pacer.wait, func() func() {
		s.markReading(snapshot.ID)
		return acquireMergeSlot(snapshot.DestPath)
	})
}

// transferFolder cria a pasta e grava os arquivos em sequência. O pacer vê o
// total da pasta (o que já estava no disco mais o que esta tentativa gravou),
// não o tamanho de um arquivo só — senão cada arquivo reabria a cota de banda.
func (s *Service) transferFolder(ctx context.Context, client *http.Client, id, dir string, planned downloadPlan) (uint64, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, fmt.Errorf("criar a pasta do download: %w", err)
	}
	base := folderBytes(dir, planned.files)
	started := time.Now()
	pacer := s.newPacer(id, started, base)
	var downloaded uint64
	for index, file := range planned.files {
		next, err := s.transferChild(ctx, s.clientForChild(id, client, index), id, dir, file, downloaded, planned.size, started, base, pacer)
		downloaded = next
		if err != nil {
			return downloaded, err
		}
	}
	return downloaded, nil
}

// transferChild grava um arquivo da pasta. Se ele já está completo no disco,
// não pede a rede de novo (o Rust faz o mesmo na retomada da lista).
func (s *Service) transferChild(ctx context.Context, client *http.Client, id, dir string, file plannedFile, before, total uint64, started time.Time, base uint64, pacer *pacer) (uint64, error) {
	path, err := childDiskPath(dir, file)
	if err != nil {
		return before, err
	}
	if file.resetHTML {
		removeHTMLPartial(path)
	}
	if size, done := completeChild(path, file.size); done {
		s.reportFolder(id, before+size, total, file, size, file.size, started, started, base)
		return before + size, nil
	}
	fetchURL, err := fileFetchURL(ctx, client, file)
	if err != nil {
		return before, err
	}
	if file.acquire != nil {
		got, err := file.acquire(ctx, client)
		if err != nil {
			return before, err
		}
		defer got.release()
		fetchURL, file.header = got.url, got.header
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return before, fmt.Errorf("criar a pasta do download: %w", err)
	}
	childStarted := time.Now()
	got, err := Fetch(withBodyDecrypter(ctx, file.decrypt), client, fetchURL, path, func(childGot, childTotal uint64) {
		if childTotal == 0 {
			childTotal = file.size
		}
		s.reportFolder(id, before+childGot, total, file, childGot, childTotal, started, childStarted, base)
	}, file.header, func(childGot uint64) {
		pacer.wait(before + childGot)
	})
	if err != nil {
		return before + got, err
	}
	return before + got, nil
}

// completeChild diz se o arquivo no disco já cobre o tamanho declarado.
// Tamanho 0 não conta como pronto: a API pode ter omitido o campo e o arquivo
// vazio seria um download que nunca começou.
func completeChild(path string, size uint64) (uint64, bool) {
	if size == 0 {
		return 0, false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return 0, false
	}
	if uint64(info.Size()) < size {
		return 0, false
	}
	return size, true
}

// folderBytes soma o que já está no disco para os arquivos desta tentativa,
// limitado ao tamanho declarado de cada um. É a base da velocidade da pasta:
// bytes antigos não entram na conta de MB/s da retomada.
func folderBytes(dir string, files []plannedFile) uint64 {
	var total uint64
	for _, file := range files {
		path, err := childDiskPath(dir, file)
		if err != nil {
			continue
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			continue
		}
		n := uint64(info.Size())
		if file.size > 0 && n > file.size {
			n = file.size
		}
		total += n
	}
	return total
}

// childDiskPath junta a pasta do download com o nome ou com o caminho
// relativo. ".." e caminho absoluto são recusados: a subpasta do MediaFire
// não pode gravar fora do dest_path que o Add escolheu.
func childDiskPath(dir string, file plannedFile) (string, error) {
	rel := file.name
	if file.relPath != "" {
		rel = file.relPath
	}
	rel = filepath.Clean(rel)
	if rel == "." || rel == "" || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("caminho do arquivo inválido")
	}
	full := filepath.Join(dir, rel)
	base := filepath.Clean(dir)
	if full != base && !strings.HasPrefix(full, base+string(os.PathSeparator)) {
		return "", fmt.Errorf("caminho do arquivo inválido")
	}
	return full, nil
}

// fileFetchURL usa o href já resolvido. Se o plano trouxe open, a página é
// lida agora: a pasta do MediaFire não guarda o botão desde o Add.
func fileFetchURL(ctx context.Context, client *http.Client, file plannedFile) (string, error) {
	if file.open != nil {
		return file.open(ctx, client)
	}
	return file.fetchURL, nil
}
