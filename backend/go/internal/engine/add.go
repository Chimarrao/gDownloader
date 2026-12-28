package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gdownloader-go/internal/providers/sites"
)

// DuplicateError é a resposta de um link que já foi baixado (HTTP 409): a interface pergunta se
// baixa mesmo assim, abre o existente ou salva com sufixo. Existing descreve o arquivo que já existe.
type DuplicateError struct{ Existing DuplicateDownload }

// Error é o texto que a interface já conhece para este caso.
func (e *DuplicateError) Error() string { return "Arquivo já baixado anteriormente" }

// InfoError marca a falha de ler o link (nome, tamanho, pasta) na hora de adicionar. O texto fica
// cru para o motor e os testes; o handler HTTP o apresenta legível.
type InfoError struct{ err error }

// Error devolve o texto cru do site.
func (e *InfoError) Error() string { return e.err.Error() }

// Unwrap deixa errors.Is/As alcançarem o erro original.
func (e *InfoError) Unwrap() error { return e.err }

// Add cria um download e o põe na fila. Passos, como no Rust: valida o link, prepara a pasta de
// destino, lê o link (nome, tamanho, pasta), aplica o nome escolhido, evita colidir com outro
// download no mesmo caminho, devolve o download que já existe com a mesma origem e destino, trata o
// arquivo já baixado (duplicate_action) e só então grava e agenda.
func (s *Service) Add(ctx context.Context, req AddRequest) (Item, error) {
	if req.URL == "" || req.DestDir == "" {
		return Item{}, fmt.Errorf("url e dest_dir são obrigatórios")
	}
	if sites.DetectProviderName(req.URL) == "" {
		return Item{}, errors.New(unrecognizedURLMessage(req.URL))
	}
	destDir := expandHome(strings.TrimSpace(req.DestDir))
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return Item{}, fmt.Errorf("Falha ao preparar a pasta de destino: %w", err)
	}
	planned, err := s.plan(ctx, req.URL)
	if err != nil {
		return Item{}, &InfoError{err}
	}
	planned, err = applySelection(planned, req)
	if err != nil {
		return Item{}, err
	}
	item := newItem(req, planned)
	item.DestPath = filepath.Join(destDir, item.Filename)
	if existing, found := s.settleDestination(&item, destDir); found {
		return existing, nil
	}
	skipped, err := s.handleDuplicate(&item, req, destDir)
	if err != nil || skipped != nil {
		if skipped != nil {
			return *skipped, nil
		}
		return Item{}, err
	}
	if err := Save(ctx, s.db, item); err != nil {
		return Item{}, err
	}
	stored := item
	s.mu.Lock()
	s.items[item.ID] = &stored
	s.mu.Unlock()
	updated := s.groupNew(item.ID)
	s.publish(newStatus(item.ID, "pending"))
	s.record(item.ID, "created", "Adicionado à fila")
	if item.ThumbnailURL != nil {
		go s.cacheThumbnail(item.ID, *item.ThumbnailURL)
	}
	s.schedule()
	return updated, nil
}

// settleDestination resolve o caminho do novo download. Outro download de ORIGEM diferente no mesmo
// caminho (pastas com o mesmo título vindas de links diferentes) faz o novo ganhar um sufixo _2, _3...
// que evita o disco e a fila inteira. Se já existe um download da MESMA origem nesse caminho, devolve
// esse (adicionar o mesmo link duas vezes não cria uma segunda cópia).
func (s *Service) settleDestination(item *Item, destDir string) (Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	taken := func(path string) bool {
		for _, other := range s.items {
			if other.DestPath == path && other.IdentityKey != item.IdentityKey {
				return true
			}
		}
		return false
	}
	if taken(item.DestPath) {
		item.Filename, item.DestPath = uniqueDestination(destDir, item.Filename, taken)
	}
	for _, other := range s.items {
		if other.DestPath == item.DestPath && other.IdentityKey == item.IdentityKey {
			return *other, true
		}
	}
	return Item{}, false
}

// uniqueDestination procura "nome_2.ext", "nome_3.ext"... até um caminho que não exista no disco e
// que a função `taken` (downloads da fila) não use.
func uniqueDestination(destDir, filename string, taken func(string) bool) (string, string) {
	name, path := filename, filepath.Join(destDir, filename)
	for index := 2; ; index++ {
		if _, err := os.Stat(path); err != nil && !(taken != nil && taken(path)) {
			return name, path
		}
		name = suffixFilename(filename, "_"+strconv.Itoa(index))
		path = filepath.Join(destDir, name)
	}
}

// suffixFilename põe o sufixo antes da extensão: ("filme.mkv", "_2") dá "filme_2.mkv".
func suffixFilename(filename, suffix string) string {
	ext := filepath.Ext(filename)
	return strings.TrimSuffix(filename, ext) + suffix + ext
}

// handleDuplicate trata um arquivo que já foi baixado (mesma identidade concluída no banco, ou o
// mesmo SHA-256 no histórico). Avisa a interface (duplicate_detected) e age pelo duplicate_action:
// "skip" devolve o download que já existe (primeiro resultado), "rename" salva com sufixo,
// "always_download" segue, e qualquer outro valor ("ask") recusa com DuplicateError para a
// interface perguntar.
func (s *Service) handleDuplicate(item *Item, req AddRequest, destDir string) (*Item, error) {
	existing := s.findDuplicate(item)
	if existing == nil {
		return nil, nil
	}
	s.publish(Event{body: duplicateBody{Type: "duplicate_detected", ID: item.ID, ExistingID: existing.ID, ExistingPath: existing.Path, Filename: existing.Filename}})
	switch strings.TrimSpace(deref(req.DuplicateAction, "ask")) {
	case "skip":
		if current, found := s.Item(existing.ID); found {
			return &current, nil
		}
		return nil, &DuplicateError{*existing}
	case "rename":
		item.Filename, item.DestPath = uniqueDestination(destDir, item.Filename, nil)
		return nil, nil
	case "always_download":
		return nil, nil
	}
	return nil, &DuplicateError{*existing}
}

// findDuplicate procura um arquivo igual já baixado: concluído no banco com a mesma identidade ou,
// se o pedido traz um SHA-256 esperado, uma linha do histórico com esse hash. nil se não há.
func (s *Service) findDuplicate(item *Item) *DuplicateDownload {
	existing, err := completedByIdentity(s.db, item.IdentityKey)
	if err == nil && existing != nil {
		return existing
	}
	if item.ExpectedHash != nil && strings.EqualFold(item.ExpectedHash.Algorithm, "sha256") {
		if found, err := historyBySHA(s.db, item.ExpectedHash.Value); err == nil {
			return found
		}
	}
	return nil
}

// completedByIdentity lê o download concluído mais recente com esta identidade.
func completedByIdentity(database *sql.DB, identity string) (*DuplicateDownload, error) {
	items, err := queueDuplicatesWhere(database, `identity_key = ? AND status = 'complete'`, "completed_at DESC, created_at DESC LIMIT 1", identity)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

// historyBySHA lê do histórico a entrada mais recente com este SHA-256.
func historyBySHA(database *sql.DB, hash string) (*DuplicateDownload, error) {
	items, err := historyDuplicates(database, hash)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

// expandHome troca "~" e "~/" pela pasta do usuário.
func expandHome(path string) string {
	home := os.Getenv("HOME")
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	switch {
	case path == "~" && home != "":
		return home
	case strings.HasPrefix(path, "~/") && home != "":
		return home + "/" + strings.TrimPrefix(path, "~/")
	}
	return path
}

// applyCustomFilename aplica o nome que a pessoa digitou: tira caracteres proibidos e, se ela não
// escreveu extensão, mantém a do arquivo original ("Meu Filme" + .mkv = "Meu Filme.mkv").
func applyCustomFilename(original, custom string) string {
	cleaned := strings.TrimSpace(strings.Map(func(r rune) rune {
		if strings.ContainsRune("/\\:\x00<>|\"?*", r) {
			return -1
		}
		return r
	}, custom))
	if cleaned == "" {
		return original
	}
	if ext := filepath.Ext(original); ext != "" && filepath.Ext(cleaned) == "" {
		return cleaned + ext
	}
	return cleaned
}

// deref lê o texto de um ponteiro opcional, com o padrão quando é nil ou vazio.
func deref(value *string, fallback string) string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return fallback
	}
	return *value
}

// unrecognizedURLMessage é o texto do Rust para um link que nenhum provider reconhece.
func unrecognizedURLMessage(rawURL string) string {
	switch {
	case strings.Contains(rawURL, "mega.nz/folder/"):
		return "❌ URL de pasta do Mega inválida. Formato suportado:\n• https://mega.nz/folder/HANDLE#KEY"
	case strings.Contains(rawURL, "mega.nz"):
		return "❌ URL do Mega inválida. Formatos suportados:\n• Novo: https://mega.nz/file/HANDLE#KEY\n• Pasta: https://mega.nz/folder/HANDLE#KEY\n• Antigo: https://mega.nz/#!HANDLE!KEY"
	case strings.Contains(rawURL, "mediafire.com"):
		return "⚠️ URL do MediaFire não foi reconhecida.\nVerifique se o link é válido e acessível.\nO link pode estar expirado ou protegido."
	}
	return "URL não reconhecida. Provedores suportados:\n• Mega (mega.nz) — arquivos /file/ e pastas /folder/\n• MediaFire (mediafire.com)\n• Google Drive (drive.google.com)\n• PixelDrain (pixeldrain.com)\n• 1Fichier (1fichier.com)\n• Drime (drime.cloud)\n• Rapidgator (rapidgator.net)\n• AkiraBox (akirabox.to)\n• BRFiles (brfiles.com)\n• MoonDL (moondl.com)\n• Katfile (katfile.com / katfile.ws)\n• Terabox (terabox.com)\n• YouTube (youtube.com / youtu.be)\n• OneDrive / SharePoint"
}

// duplicateBody é o evento duplicate_detected do WebSocket.
type duplicateBody struct {
	Type         string `json:"type"`
	ID           string `json:"id"`
	ExistingID   string `json:"existing_id"`
	ExistingPath string `json:"existing_path"`
	Filename     string `json:"filename"`
}
