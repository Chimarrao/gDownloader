package sites

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"gdownloader-go/internal/models"
)

// MegaFilePlan é o que o motor precisa para baixar UM arquivo: nome seguro, tamanho, o endereço
// temporário dos bytes cifrados e a chave para decifrá-los.
type MegaFilePlan struct {
	Name     string
	Size     uint64
	FetchURL string
	Key      []byte
	// Quota vem preenchido (com o texto RATE_LIMIT: que o motor entende) quando a cota de
	// transferência acabou: nome e tamanho existem, o endereço não.
	Quota error
}

// megaFileReply é a resposta do comando "g" (pegar arquivo): at = nome cifrado, g = endereço
// temporário do conteúdo, s = tamanho em bytes.
type megaFileReply struct {
	Attr string `json:"at"`
	URL  string `json:"g"`
	Size uint64 `json:"s"`
}

// FileInfo descreve o link para o Capturador. Pasta: um filho por arquivo (com o caminho e o link
// individual de cada um, para a interface marcar um a um). Arquivo: nome e tamanho. apiBase vazio
// usa a API real.
func (p MegaProvider) FileInfo(ctx context.Context, client *http.Client, rawURL, apiBase string) (models.FileInfo, error) {
	target := p.ParseTarget(rawURL)
	if target == nil {
		return models.FileInfo{}, fmt.Errorf("URL do Mega inválida: %s", rawURL)
	}
	if target.Folder {
		return p.folderInfo(ctx, client, *target, apiBase)
	}
	plan, err := p.PlanFile(ctx, client, rawURL, apiBase)
	if err != nil {
		return models.FileInfo{}, megaHumanError(err)
	}
	return models.FileInfo{Filename: plan.Name, Size: plan.Size, IsFolder: false}, nil
}

// folderInfo lista a pasta e a converte no formato do /file-info.
func (p MegaProvider) folderInfo(ctx context.Context, client *http.Client, target MegaTarget, apiBase string) (models.FileInfo, error) {
	folder, err := p.ListFolder(ctx, client, target, apiBase)
	if err != nil {
		return models.FileInfo{}, err
	}
	children := make([]models.FileChildInfo, 0, len(folder.Files))
	var total uint64
	for _, file := range folder.Files {
		path, source := file.Path, file.SourceURL
		children = append(children, models.FileChildInfo{
			Filename: file.Name, Size: file.Size, Path: &path, SourceURL: &source,
		})
		total += file.Size
	}
	return models.FileInfo{Filename: folder.Name, Size: total, IsFolder: true, Children: &children}, nil
}

// PlanFile resolve um link de arquivo: pergunta à API o nome, o tamanho e o endereço dos bytes.
// O endereço expira em poucas horas, então o motor chama isto a cada tentativa. Se a cota de
// transferência do IP acabou (-17), o endereço não sai, mas nome e tamanho ainda saem (comando sem
// "g"): o plano volta com Quota preenchido e o link continua visível e adicionável. Erros: link
// inválido, código da API (mensagem do Rust) e API sem endereço de download.
func (p MegaProvider) PlanFile(ctx context.Context, client *http.Client, rawURL, apiBase string) (MegaFilePlan, error) {
	target := p.ParseTarget(rawURL)
	if target == nil || target.Folder {
		return MegaFilePlan{}, fmt.Errorf("URL do Mega inválida: %s", rawURL)
	}
	base := megaAPIBase(apiBase)
	command := map[string]any{"a": "g", "p": target.Handle, "g": 1, "ssl": 2}
	result, err := megaCall(ctx, client, base, "", command)
	var quota error
	if apiErr, ok := err.(*MegaAPIError); ok && apiErr.Code == -17 {
		quota = megaQuotaOr(apiErr.Code, nil)
		result, err = megaCall(ctx, client, base, "", map[string]any{"a": "g", "p": target.Handle})
	}
	if err != nil {
		if apiErr, ok := err.(*MegaAPIError); ok {
			return MegaFilePlan{}, fmt.Errorf("Mega retornou erro %d. O arquivo pode não existir ou ser privado.", apiErr.Code)
		}
		return MegaFilePlan{}, err
	}
	var reply megaFileReply
	if json.Unmarshal(result, &reply) != nil || (reply.URL == "" && quota == nil) {
		return MegaFilePlan{}, fmt.Errorf("API do Mega não retornou URL de download")
	}
	aesKey, _ := MegaFileKey(target.Key)
	return MegaFilePlan{
		Name:     safeDiskName(MegaDecryptName(reply.Attr, aesKey[:]), "mega_"+target.Handle),
		Size:     reply.Size,
		FetchURL: reply.URL,
		Key:      target.Key,
		Quota:    quota,
	}, nil
}

// ChildDownload pede o endereço temporário de UM arquivo de uma pasta pública. É chamado na hora
// de gravar cada arquivo: o endereço expira, então guardá-lo desde a listagem falharia nas pastas
// grandes, que levam horas.
func (p MegaProvider) ChildDownload(ctx context.Context, client *http.Client, folderHandle, fileHandle, apiBase string) (string, error) {
	result, err := megaCall(ctx, client, megaAPIBase(apiBase), folderHandle, map[string]any{"a": "g", "n": fileHandle, "g": 1, "ssl": 2})
	if err != nil {
		if apiErr, ok := err.(*MegaAPIError); ok {
			return "", megaQuotaOr(apiErr.Code, fmt.Errorf("Mega retornou erro %d ao obter um arquivo da pasta pública", apiErr.Code))
		}
		return "", err
	}
	var reply megaFileReply
	if json.Unmarshal(result, &reply) != nil || reply.URL == "" {
		return "", fmt.Errorf("Mega não retornou a URL do arquivo da pasta")
	}
	return reply.URL, nil
}

// megaQuotaOr devolve o erro de limite quando o código é -17 (cota de transferência estourada).
// O motor lê o prefixo RATE_LIMIT: e tenta de novo sozinho depois do tempo informado, em vez de
// marcar o download como falho. Qualquer outro código volta como `other`.
func megaQuotaOr(code int, other error) error {
	if code == -17 {
		return fmt.Errorf("RATE_LIMIT:3600:Mega: a cota de transferência deste IP acabou. Vamos tentar de novo em 1 hora (a cota do Mega volta sozinha).")
	}
	return other
}

// megaHumanError tira o prefixo RATE_LIMIT:<segundos>: da mensagem, que só o motor entende. O
// Capturador mostra o texto direto ao usuário, e "RATE_LIMIT:3600:" ali seria ruído.
func megaHumanError(err error) error {
	message := err.Error()
	if !strings.HasPrefix(message, "RATE_LIMIT:") {
		return err
	}
	parts := strings.SplitN(strings.TrimPrefix(message, "RATE_LIMIT:"), ":", 2)
	if len(parts) == 2 {
		return errors.New(parts[1])
	}
	return err
}
