// Package links atende a importação de containers (.dlc, .ccf, .rsdf) em
// POST /links/import-container: o usuário envia um arquivo de gerenciador de
// downloads e a resposta é uma lista de links {url, filename, size} + source.
//
// O fluxo: aceita só upload multipart com um arquivo; se o conteúdo já tiver
// URLs em texto puro, devolve-as direto (source "plain-text"); senão envia o
// container para o serviço público de decriptação do DLC (source
// "dlc.piratejd.io"), tentando os endpoints em ordem. O JSON de resposta
// mantém as mesmas chaves do Rust.
//
// Arquivos:
//   - handler.go  rota, leitura do upload, validação e resposta
//   - extract.go  extração de links de texto puro e nome do arquivo pela URL
//   - remote.go   chamada ao serviço remoto e leitura da resposta (JSON/ texto)
package links

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// maxContainerBytes é o tamanho máximo aceito para o arquivo do container
// (8 MiB). Acima disso a rota responde 413.
const maxContainerBytes = 8 * 1024 * 1024

// ImportedContainerLink é um link extraído do container: a URL final, o nome
// do arquivo sugerido e o tamanho em bytes (0 quando não vem no container).
type ImportedContainerLink struct {
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Size     uint64 `json:"size"`
}

// ImportContainerResponse é a resposta da importação: a lista de links e a
// origem (Source) — "plain-text" quando as URLs já estavam no arquivo ou
// "dlc.piratejd.io" quando vieram do serviço remoto.
type ImportContainerResponse struct {
	Links  []ImportedContainerLink `json:"links"`
	Source string                  `json:"source"`
}

// apiError é o corpo de erro no formato {"error": "..."} das rotas Go, o
// mesmo que a interface lê nas respostas de erro do Rust.
type apiError struct {
	Error string `json:"error"`
}

// writeJSON escreve a resposta JSON com o status HTTP indicado; o erro do
// encoder é ignorado porque nesse ponto a conexão normalmente já terminou.
func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError responde no formato apiError com o status informado; é o atalho
// usado em todos os caminhos de erro da rota.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

// Handler atende POST /links/import-container. Lê o upload multipart (limite
// de 8 MiB + folga para o envelope), pega o primeiro arquivo com conteúdo
// (primeiro dos campos de arquivo; se nenhum, o campo "file") e valida a
// extensão (.dlc/.ccf/.rsdf). Se o arquivo já for texto com URLs, responde
// com source "plain-text"; senão decripta pelo serviço remoto. As mensagens de
// erro (400, 413 e 502) são as do Rust.
func Handler(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxContainerBytes + 1024); err != nil {
		writeError(w, http.StatusBadRequest, "Falha ao ler upload multipart: "+err.Error())
		return
	}
	filename, fileBytes, readErr, ok := firstContentFile(r)
	if !ok && readErr == nil {
		filename, fileBytes, readErr, ok = fileFromField(r)
	}
	if readErr != nil {
		writeError(w, http.StatusBadRequest, "Falha ao ler upload multipart: "+readErr.Error())
		return
	}
	if !ok || len(fileBytes) == 0 {
		writeError(w, http.StatusBadRequest, "Envie um arquivo .dlc, .ccf ou .rsdf no campo multipart.")
		return
	}
	if len(fileBytes) > maxContainerBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "Container muito grande. O limite atual é 8 MB.")
		return
	}
	if err := validateContainerFilename(filename); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if plain := extractPlainLinks(fileBytes); plain != nil {
		writeJSON(w, http.StatusOK, ImportContainerResponse{Links: *plain, Source: "plain-text"})
		return
	}
	respondDecrypted(w, filename, fileBytes)
}

// firstContentFile percorre todos os campos de arquivo do multipart e devolve
// o primeiro com conteúdo (campos vazios ou que falham ao abrir são pulados).
// O nome vazio vira "container.dlc". Se a leitura de um arquivo falhar, para e
// devolve erro (o handler responde 400); se nenhum campo tiver conteúdo, ok é
// false e o handler tenta o campo "file".
func firstContentFile(r *http.Request) (filename string, data []byte, readErr error, ok bool) {
	for _, fhs := range r.MultipartForm.File {
		for _, fh := range fhs {
			filename = fh.Filename
			if filename == "" {
				filename = "container.dlc"
			}
			f, err := fh.Open()
			if err != nil {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(f, maxContainerBytes+1))
			f.Close()
			if err != nil {
				return filename, nil, err, false
			}
			if len(b) == 0 {
				continue
			}
			return filename, b, nil, true
		}
	}
	return "", nil, nil, false
}

// fileFromField é o fallback do upload: busca o arquivo no campo "file" do
// formulário (r.FormFile). Devolve ok=false se o campo não existir; nome vazio
// vira "container.dlc"; erro de leitura sobe para o handler devolver 400.
func fileFromField(r *http.Request) (filename string, data []byte, readErr error, ok bool) {
	f, fh, err := r.FormFile("file")
	if err != nil {
		return "", nil, nil, false
	}
	defer f.Close()
	filename = fh.Filename
	if filename == "" {
		filename = "container.dlc"
	}
	b, err := io.ReadAll(io.LimitReader(f, maxContainerBytes+1))
	if err != nil {
		return filename, nil, err, false
	}
	return filename, b, nil, true
}

// respondDecrypted envia o container ao serviço remoto e monta a resposta:
// 200 com os links quando o serviço devolve algum; 502 com a mensagem
// "decifrado mas nenhum link" quando o serviço respondeu sem links
// reconhecíveis; e 502 com o motivo do último erro quando nenhum endpoint
// funcionou. É chamada só quando o arquivo não tinha URLs em texto puro.
func respondDecrypted(w http.ResponseWriter, filename string, fileBytes []byte) {
	links, err := decryptWithRemoteService(filename, fileBytes)
	if err != nil {
		if strings.Contains(err.Error(), "nenhum link") || strings.Contains(err.Error(), "não retornou links") {
			writeError(w, http.StatusBadGateway, "O container foi decifrado, mas nenhum link foi encontrado na resposta.")
			return
		}
		writeError(w, http.StatusBadGateway, "Falha ao decifrar o container. O serviço remoto dlc.piratejd.io não respondeu ou rejeitou o arquivo: "+err.Error())
		return
	}
	if len(links) == 0 {
		writeError(w, http.StatusBadGateway, "O container foi decifrado, mas nenhum link foi encontrado na resposta.")
		return
	}
	writeJSON(w, http.StatusOK, ImportContainerResponse{Links: links, Source: "dlc.piratejd.io"})
}

// validateContainerFilename recusa qualquer nome que não termine em .dlc, .ccf
// ou .rsdf (sem diferenciar maiúsculas). O erro é um validationError com a
// mensagem que o handler devolve em JSON como 400.
func validateContainerFilename(filename string) error {
	lower := strings.ToLower(filename)
	if strings.HasSuffix(lower, ".dlc") || strings.HasSuffix(lower, ".ccf") || strings.HasSuffix(lower, ".rsdf") {
		return nil
	}
	return &validationError{"Formato não suportado. Envie um arquivo .dlc, .ccf ou .rsdf."}
}

// validationError é um erro com mensagem pronta para chegar ao usuário; o
// destino é o campo "error" da resposta JSON.
type validationError struct{ msg string }

// Error devolve a mensagem guardada no erro, para satisfazer a interface error.
func (e *validationError) Error() string { return e.msg }
