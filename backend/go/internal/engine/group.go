package engine

import (
	"context"
	"regexp"

	"github.com/google/uuid"

	"gdownloader-go/internal/providers"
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
	var matches []string
	var packageID string
	if item.PackageID != nil {
		packageID = *item.PackageID
	}
	for _, other := range s.items {
		if other.ID == id || !sharesGroup(keys, groupKeys(other.Provider, other.URL, other.Filename)) {
			continue
		}
		matches = append(matches, other.ID)
		if packageID == "" && other.PackageID != nil {
			packageID = *other.PackageID
		}
	}
	s.mu.Unlock()
	if len(matches) == 0 {
		return *item
	}
	if packageID == "" {
		packageID = uuid.NewString()
		_, _ = s.db.ExecContext(context.Background(), `
			INSERT INTO packages (id, name, color, comment, dest_dir_override, priority, created_at)
			VALUES (?, ?, '#7c6fff', NULL, NULL, 0, ?)`,
			packageID, name, nowUnix())
	}
	ids := append(matches, id)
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
		keys = append(keys, providers.ProviderID(provider)+"::archive::"+base)
	}
	return keys
}

// sourceGroupKey (9 linhas) implementa sourceGroupKey (9 linhas) no pacote engine, conforme o contrato de group.go.
func sourceGroupKey(provider, rawURL string) string {
	page := rawURL
	if cut := len(page); cut > 0 {
		if hash := indexByte(page, '#'); hash >= 0 {
			page = page[:hash]
		}
	}
	return providers.ProviderID(provider) + "::" + trimSpace(page)
}

// archivePartBase (16 linhas) implementa archivePartBase (16 linhas) no pacote engine, conforme o contrato de group.go.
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

// sharesGroup (10 linhas) implementa sharesGroup (10 linhas) no pacote engine, conforme o contrato de group.go.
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

// indexByte (8 linhas) implementa indexByte (8 linhas) no pacote engine, conforme o contrato de group.go.
func indexByte(value string, ch byte) int {
	for i := 0; i < len(value); i++ {
		if value[i] == ch {
			return i
		}
	}
	return -1
}

// trimSpace (10 linhas) implementa trimSpace (10 linhas) no pacote engine, conforme o contrato de group.go.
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

// lowerASCII (9 linhas) implementa lowerASCII (9 linhas) no pacote engine, conforme o contrato de group.go.
func lowerASCII(value string) string {
	buf := []byte(value)
	for i, ch := range buf {
		if ch >= 'A' && ch <= 'Z' {
			buf[i] = ch + ('a' - 'A')
		}
	}
	return string(buf)
}
