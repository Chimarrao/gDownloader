package sites

import (
	"context"

	"gdownloader-go/internal/models"
	"gdownloader-go/internal/providers/sites/engines/pcloudengine"
)

// PCloudFileInfo descreve a pasta pública para o Capturador. apiBase fica
// vazio de propósito: o teste de ponta aponta o host com GDL_PCLOUD_API, e
// sem essa variável a chamada vai ao pCloud. O nome passa pelo mesmo filtro
// de caracteres que o Rust aplicava em cima da resposta do sidecar.
func PCloudFileInfo(ctx context.Context, rawURL string) (models.FileInfo, error) {
	info, err := pcloudengine.Info(ctx, rawURL, "")
	if err != nil {
		return models.FileInfo{}, err
	}
	info.Filename = SanitizeFilename(info.Filename, "pCloud")
	return info, nil
}
