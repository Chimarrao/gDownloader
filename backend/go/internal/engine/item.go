package engine

import (
	"path/filepath"
	"time"

	"github.com/google/uuid"
)

// newItem monta o download que o Add grava. Pasta usa o nome do plano mesmo
// que o pedido traga filename: o Rust também ignora o nome customizado quando
// o link é pasta. Arquivo único deixa o nome do pedido vencer, se vier preenchido.
func newItem(req AddRequest, planned downloadPlan) Item {
	filename := filenameFromRequest(req)
	if planned.filename != "" {
		filename = planned.filename
		if custom := deref(req.Filename, ""); custom != "" && !planned.folder && !planned.fixedName {
			filename = applyCustomFilename(planned.filename, custom)
		}
	}
	retries := uint32(3)
	if req.MaxRetries != nil {
		retries = *req.MaxRetries
	}
	parts := uint32(1)
	if req.ParallelParts != nil && *req.ParallelParts > 0 {
		parts = *req.ParallelParts
	}
	return Item{
		ID:                  uuid.NewString(),
		URL:                 req.URL,
		Provider:            planned.provider,
		IdentityKey:         planned.identity,
		Filename:            filename,
		DestPath:            filepath.Join(req.DestDir, filename),
		SpeedLimitKib:       derefNumber(req.SpeedLimitKib),
		Priority:            derefNumber(req.Priority),
		AutoTorOnLimit:      req.AutoTorOnLimit != nil && *req.AutoTorOnLimit,
		Size:                planned.size,
		Status:              "pending",
		IsFolder:            planned.folder,
		Children:            plannedChildren(planned),
		DurationSecs:        planned.meta.durationSecs,
		ThumbnailURL:        planned.meta.thumbnailURL,
		ChannelName:         planned.meta.channelName,
		ChannelThumbnailURL: planned.meta.channelThumbnailURL,
		MaxRetries:          retries,
		ParallelParts:       parts,
		SelectedChildren:    copyStrings(req.SelectedChildren),
		CreatedAt:           uint64(time.Now().Unix()),
		TorRequired:         req.TorRequired != nil && *req.TorRequired,
		ExpectedHash:        expectedHashFor(req),
	}
}

// plannedChildren são os filhos que a lista mostra: os do plano (YouTube) ou um por arquivo.
func plannedChildren(planned downloadPlan) []FileChild {
	if planned.children != nil {
		return planned.children
	}
	return childrenOf(planned.files)
}

// childrenOf transforma os arquivos do plano nos filhos que a lista mostra.
// Cada ponteiro é novo: reaproveitar o mesmo *uint64 faria todos os filhos
// apontarem para o último valor gravado.
func childrenOf(files []plannedFile) []FileChild {
	if len(files) == 0 {
		return nil
	}
	out := make([]FileChild, 0, len(files))
	for _, file := range files {
		page := file.pageURL
		pending := "pending"
		child := FileChild{
			Filename:        file.name,
			Size:            file.size,
			SourceURL:       &page,
			BytesDownloaded: new(uint64),
			SpeedBps:        new(uint64),
			EtaSecs:         new(uint64),
			Status:          &pending,
		}
		if file.mime != "" {
			mime := file.mime
			child.MimeType = &mime
		}
		if file.relPath != "" {
			path := file.relPath
			child.Path = &path
		}
		out = append(out, child)
	}
	return out
}

// copyStrings devolve uma cópia da seleção. Nil continua nil, para o JSON
// do item sem seleção sair null, como o Option::None do Rust.
func copyStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	return append([]string(nil), values...)
}

// expectedHashFor escolhe o hash esperado: o do pedido, ou o do fragmento do link (#sha256=...).
func expectedHashFor(req AddRequest) *ExpectedHash {
	if req.ExpectedHash != nil && req.ExpectedHash.Value != "" {
		return req.ExpectedHash
	}
	return hashFromFragment(req.URL)
}

// derefNumber lê um número opcional do pedido (zero quando não veio).
func derefNumber[T ~int32 | ~uint64](value *T) T {
	if value == nil {
		return 0
	}
	return *value
}
