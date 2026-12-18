package engine

import (
	"errors"
	"fmt"
	"strings"

	"gdownloader-go/internal/helpers/hashverify"
	"gdownloader-go/internal/models"
	"gdownloader-go/internal/tools/integrity"
)

// checkError é uma falha de integridade ou de hash. Não entra na retentativa:
// baixar de novo o mesmo arquivo produziria o mesmo resultado.
type checkError struct {
	msg string
}

// Error devolve o motivo da falha de integridade ou hash exatamente como veio
// da checagem, para ser exibido no item e no evento.
func (e *checkError) Error() string { return e.msg }

// checkCompleted olha o arquivo depois da cópia. Sem hash esperado, só a
// checagem leve (vazio, tamanho, HTML de erro). Com hash, compara o conteúdo.
func checkCompleted(path string, size uint64, hash *ExpectedHash) error {
	checked := integrity.CheckFile(path, size)
	if !checked.Ok {
		return &checkError{msg: checked.Reason}
	}
	if hash == nil || strings.TrimSpace(hash.Value) == "" {
		return nil
	}
	result, err := hashverify.VerifyFile(path, models.ExpectedHash{
		Algorithm: models.HashAlgorithm(strings.ToLower(hash.Algorithm)),
		Value:     hash.Value,
	}, nil)
	if err != nil {
		return &checkError{msg: err.Error()}
	}
	if result.Matched {
		return nil
	}
	return &checkError{msg: fmt.Sprintf("Hash inválido (%s): esperado %s, obtido %s", strings.ToUpper(hash.Algorithm), result.Expected, result.Actual)}
}

// corruptedStatus trata apenas erros de checkError: marca o item como
// corrompido, guarda o motivo com tipo integrity e a hora de término, e devolve
// o evento de mudança. Para outros erros devolve ok=false e o retry decide.
func corruptedStatus(current *Item, err error) (*Event, bool, bool) {
	var bad *checkError
	if !errors.As(err, &bad) {
		return nil, false, false
	}
	now := nowUnix()
	current.Status = "corrupted"
	current.SpeedBps = 0
	current.EtaSecs = 0
	current.Error = &bad.msg
	kind := "integrity"
	current.ErrorKind = &kind
	current.CompletedAt = &now
	event := newStatusChanged(current.ID, "corrupted", &bad.msg, nil)
	return &event, false, true
}

// hashFromFragment lê #sha256=... (também md5, sha1 e crc32) da URL.
func hashFromFragment(rawURL string) *ExpectedHash {
	_, fragment, found := strings.Cut(rawURL, "#")
	if !found || fragment == "" {
		return nil
	}
	for _, part := range strings.Split(fragment, "&") {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(key) {
		case "md5", "sha1", "sha256", "crc32":
			normalized := hashverify.NormalizeHash(value)
			if normalized == "" {
				continue
			}
			return &ExpectedHash{Algorithm: strings.ToLower(key), Value: normalized}
		}
	}
	return nil
}
