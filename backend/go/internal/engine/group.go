package engine

import (
	"context"
	"regexp"

	"github.com/google/uuid"

	"gdownloader-go/internal/providers/sites"
)

var (
	archivePartPattern    = regexp.MustCompile(`^(.*)\.part\d+(\.(?:rar|zip|7z))$`)
	archiveRLegacyPattern = regexp.MustCompile(`^(.*)\.(?:rar|r\d{2,3})$`)
	archiveZLegacyPattern = regexp.MustCompile(`^(.*)\.(?:zip|z\d{2,3})$`)
	archiveNumberPattern  = regexp.MustCompile(`^(.*)\.\d{3}$`)
)

// groupNew junta o download recém-criado com outros da mesma pasta ou do
// mesmo arquivo dividido (.part1.rar, .r00, .z01, .001). Um item sozinho
// não ganha pacote.
func (s *Service) groupNew(id string) Item {
	s.mu.Lock()
	item := s.items[id]
	if item == nil {
		s.mu.Unlock()
		return Item{}
	}
	keys := groupKeys(item.Provider, item.URL, item.Filename)
	name := item.Filename
	packageID := ""
	if item.PackageID != nil {
		packageID = *item.PackageID
	}
	matches, packageID := s.collectGroupMatchesLocked(keys, id, packageID)
	s.mu.Unlock()
	if len(matches) == 0 {
		return *item
	}
	ids := append(matches, id)
	if packageID == "" {
		packageID = s.createGroupPackage(name)
	}
	s.assignGroupPackage(ids, packageID)
	return s.groupedItem(id)
}

// collectGroupMatchesLocked percorre s.items sob s.mu procurando outros ids
// com alguma chave de grupo em comum; aproveita um PackageID já existente de
// qualquer membro quando o item ainda não tem um.
func (s *Service) collectGroupMatchesLocked(keys []string, id, packageID string) ([]string, string) {
	var matches []string
	for _, other := range s.items {
		if other.ID == id || !sharesGroup(keys, groupKeys(other.Provider, other.URL, other.Filename)) {
			continue
		}
		matches = append(matches, other.ID)
		if packageID == "" && other.PackageID != nil {
			packageID = *other.PackageID
		}
	}
	return matches, packageID
}

// createGroupPackage cria uma linha em packages com a cor padrão e devolve o
// uuid usado também nos downloads; falha de banco é ignorada como no Rust.
func (s *Service) createGroupPackage(name string) string {
	packageID := uuid.NewString()
	_, _ = s.db.ExecContext(context.Background(), `
		INSERT INTO packages (id, name, color, comment, dest_dir_override, priority, created_at)
		VALUES (?, ?, '#7c6fff', NULL, NULL, 0, ?)`,
		packageID, name, nowUnix())
	return packageID
}

// assignGroupPackage aponta os itens em memória para packageID e atualiza a
// coluna package_id de cada linha no SQLite; a gravação em disco ocorre fora
// de s.mu para não segurar o lock durante I/O.
func (s *Service) assignGroupPackage(ids []string, packageID string) {
	s.mu.Lock()
	for _, memberID := range ids {
		if member := s.items[memberID]; member != nil {
			value := packageID
			member.PackageID = &value
		}
	}
	s.mu.Unlock()
	for _, memberID := range ids {
		_, _ = s.db.ExecContext(context.Background(),
			`UPDATE downloads SET package_id = ? WHERE id = ?`, packageID, memberID)
	}
}

// groupedItem devolve uma cópia do item atualizado ou Item{} se ele já tiver
// sido removido durante o agrupamento.
func (s *Service) groupedItem(id string) Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current := s.items[id]; current != nil {
		return *current
	}
	return Item{}
}

func groupKeys(provider, rawURL, filename string) []string {
	keys := []string{sourceGroupKey(provider, rawURL)}
	if base := archivePartBase(filename); base != "" {
		keys = append(keys, sites.ProviderID(provider)+"::archive::"+base)
	}
	return keys
}

// sourceGroupKey identifica a origem do download como provider::URL sem
// fragmento, para reconhecer o mesmo link com ângulos/âncoras diferentes.
func sourceGroupKey(provider, rawURL string) string {
	page := rawURL
	if cut := len(page); cut > 0 {
		if hash := indexByte(page, '#'); hash >= 0 {
			page = page[:hash]
		}
	}
	return sites.ProviderID(provider) + "::" + trimSpace(page)
}

// archivePartBase reduz nomes de conjuntos de arquivos (.partN.rar/.zip/.7z,
// .r00, .z01 e .001) a uma chave base comum; vazio quando não é parte de um.
func archivePartBase(filename string) string {
	lower := lowerASCII(filename)
	if m := archivePartPattern.FindStringSubmatch(lower); m != nil {
		return m[1] + m[2]
	}
	if m := archiveRLegacyPattern.FindStringSubmatch(lower); m != nil {
		return m[1] + ".rar-set"
	}
	if m := archiveZLegacyPattern.FindStringSubmatch(lower); m != nil {
		return m[1] + ".zip-set"
	}
	if m := archiveNumberPattern.FindStringSubmatch(lower); m != nil {
		return m[1] + ".numbered-set"
	}
	return ""
}

// sharesGroup informa se as duas listas de chaves têm pelo menos um valor em
// comum, base do agrupamento por origem ou por conjunto de arquivos.
func sharesGroup(left, right []string) bool {
	for _, key := range left {
		for _, other := range right {
			if key == other {
				return true
			}
		}
	}
	return false
}

// indexByte devolve o índice da primeira ocorrência de ch em value ou -1;
// equivale a strings.IndexByte, mantendo o comportamento da porta do Rust.
func indexByte(value string, ch byte) int {
	for i := 0; i < len(value); i++ {
		if value[i] == ch {
			return i
		}
	}
	return -1
}

// trimSpace corta espaços, tabs e quebras de linha nas duas pontas; não trata
// outros caracteres Unicode, diferente de strings.TrimSpace.
func trimSpace(value string) string {
	start, end := 0, len(value)
	for start < end && (value[start] == ' ' || value[start] == '\t' || value[start] == '\n') {
		start++
	}
	for end > start && (value[end-1] == ' ' || value[end-1] == '\t' || value[end-1] == '\n') {
		end--
	}
	return value[start:end]
}

// lowerASCII converte apenas letras A-Z em a-z e preserva os demais bytes
// (inclusive acentos), como o to_ascii_lowercase usado no agrupamento.
func lowerASCII(value string) string {
	buf := []byte(value)
	for i, ch := range buf {
		if ch >= 'A' && ch <= 'Z' {
			buf[i] = ch + ('a' - 'A')
		}
	}
	return string(buf)
}

// SyncPackage espelha na memória do motor o pacote de um download. As rotas /packages gravam
// package_id só no banco; sem este espelho, a lista (GET /downloads) continuava sem o grupo até
// reiniciar o app. packageID vazio tira o item do pacote. Não grava no banco: quem chama já gravou.
func (s *Service) SyncPackage(id, packageID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.items[id]
	if item == nil {
		return
	}
	if packageID == "" {
		item.PackageID = nil
		return
	}
	value := packageID
	item.PackageID = &value
}

// ReleasePackage solta da memória todos os itens de um pacote apagado (o banco já foi atualizado
// por db.DeletePackage); eles continuam na fila, sem grupo.
func (s *Service) ReleasePackage(packageID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.items {
		if item.PackageID != nil && *item.PackageID == packageID {
			item.PackageID = nil
		}
	}
}
