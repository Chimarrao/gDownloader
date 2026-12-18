package links

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// remoteEndpoints são os endereços do serviço público que decripta containers
// DLC/CCF/RSDF, tentados em ordem até um responder links. É o mesmo serviço
// que o Rust usava (dlc.piratejd.io); se ele mudar, basta trocar aqui.
var remoteEndpoints = []string{
	"https://dlc.piratejd.io/decrypt",
	"https://dlc.piratejd.io/api/decrypt",
	"https://dlc.piratejd.io/api",
	"https://dlc.piratejd.io/",
}

// decryptWithRemoteService envia o container (como multipart, campos "file" e
// "filename") para cada endpoint de remoteEndpoints, dentro de um cliente com
// timeout de 35 segundos por tentativa. Um endpoint é aceito quando responde
// HTTP 2xx e normalizeRemoteResponse acha pelo menos um link. Se todos
// falharem, devolve um validationError com o último motivo (daí vêm os textos
// "nenhum link" e "não retornou links" que o handler traduz em 502). A
// resposta HTTP é lida até o fim e fechada em cada tentativa.
func decryptWithRemoteService(filename string, fileBytes []byte) ([]ImportedContainerLink, error) {
	client := &http.Client{Timeout: 35 * time.Second}
	var lastErr string = "nenhum endpoint testado"
	for _, endpoint := range remoteEndpoints {
		boundary, payload := buildMultipartPayload(filename, fileBytes)
		req, err := http.NewRequest("POST", endpoint, bytes.NewReader(payload))
		if err != nil {
			lastErr = err.Error()
			continue
		}
		req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = endpoint + " retornou HTTP " + resp.Status
			continue
		}
		links := normalizeRemoteResponse(string(data))
		if len(links) > 0 {
			return links, nil
		}
		lastErr = endpoint + " não retornou links reconhecíveis"
	}
	return nil, &validationError{lastErr}
}

// buildMultipartPayload monta à mão o corpo multipart/form-data com boundary
// fixo ("gdl-boundary-123456"), sem usar mime/multipart: uma parte "file" com
// os bytes do container e o nome escapado, e uma parte "filename" com o nome.
// Devolve o boundary (para o header Content-Type) e o corpo completo.
func buildMultipartPayload(filename string, fileBytes []byte) (string, []byte) {
	boundary := "gdl-boundary-123456"
	var buf bytes.Buffer
	// file part
	buf.WriteString("--" + boundary + "\r\n")
	buf.WriteString(`Content-Disposition: form-data; name="file"; filename="` + escapeQuotes(filename) + `"` + "\r\n")
	buf.WriteString("Content-Type: application/octet-stream\r\n\r\n")
	buf.Write(fileBytes)
	buf.WriteString("\r\n")
	// filename field
	buf.WriteString("--" + boundary + "\r\n")
	buf.WriteString(`Content-Disposition: form-data; name="filename"` + "\r\n\r\n")
	buf.WriteString(filename + "\r\n")
	buf.WriteString("--" + boundary + "--\r\n")
	return boundary, buf.Bytes()
}

// escapeQuotes escapa as aspas duplas do nome do arquivo para ele não quebrar
// o parâmetro filename do Content-Disposition.
func escapeQuotes(s string) string {
	return strings.ReplaceAll(s, `"`, `\"`)
}

// normalizeRemoteResponse transforma a resposta do serviço remoto em links:
// se o texto for JSON, percorre a estrutura com collectJSONLinks; em qualquer
// caso também aplica a varredura de URLs em texto (extractLinksFromText), que
// cobre resposta em JSON com URLs soltas ou resposta que não é JSON. O
// resultado é deduplicado; texto vazio devolve nil.
func normalizeRemoteResponse(text string) []ImportedContainerLink {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	var links []ImportedContainerLink
	var raw interface{}
	if err := json.Unmarshal([]byte(trimmed), &raw); err == nil {
		collectJSONLinks(raw, &links)
	}
	links = append(links, extractLinksFromText(trimmed)...)
	return dedupeLinks(links)
}

// collectJSONLinks percorre recursivamente uma estrutura decodificada de JSON
// e acrescenta à lista os links encontrados: arrays entram item por item;
// mapas procuram URL nas chaves "url", "link" ou "downloadUrl", nome do
// arquivo em "filename" ou "name" (se não houver, deriva da URL) e tamanho em
// "size" ou "bytes", e depois percorrem TODOS os valores aninhados; strings
// que já são URL viram link com nome derivado da URL. O tamanho fica 0 quando
// não vem ou não é número interpretável.
func collectJSONLinks(value interface{}, out *[]ImportedContainerLink) {
	switch v := value.(type) {
	case []interface{}:
		for _, item := range v {
			collectJSONLinks(item, out)
		}
	case map[string]interface{}:
		urlVal := firstURLField(v)
		if urlVal != "" {
			filename := firstStringField(v, "filename", "name")
			if filename == "" {
				filename = filenameFromURL(urlVal)
			}
			size := firstSizeField(v)
			*out = append(*out, ImportedContainerLink{URL: urlVal, Filename: filename, Size: size})
		}
		for _, nested := range v {
			collectJSONLinks(nested, out)
		}
	case string:
		if isSupportedURL(v) {
			*out = append(*out, linkFromURL(v))
		}
	}
}

// firstURLField procura no mapa a primeira chave de URL suportada, na ordem
// "url", "link", "downloadUrl"; devolve "" se nenhuma tiver valor http(s).
func firstURLField(v map[string]interface{}) string {
	for _, key := range []string{"url", "link", "downloadUrl"} {
		if s, ok := v[key].(string); ok && isSupportedURL(s) {
			return s
		}
	}
	return ""
}

// firstStringField percorre as chaves pedidas e devolve o primeiro valor de
// texto não vazio; serve para filename/name do JSON. Devolve "" se nenhum.
func firstStringField(v map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if s, ok := v[key].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// firstSizeField procura o tamanho nas chaves "size" ou "bytes" usando
// jsonSize; devolve 0 quando nenhuma tem valor numérico válido.
func firstSizeField(v map[string]interface{}) uint64 {
	for _, key := range []string{"size", "bytes"} {
		if s := jsonSize(v[key]); s != nil {
			return *s
		}
	}
	return 0
}

// jsonSize converte o valor de tamanho de um JSON em uint64. O encoding/json
// entrega números como float64; também aceita int/int64, json.Number e texto
// decimal (tenta fmt.Sscanf e, se falhar, parseUint). Devolve nil quando o
// valor não tem forma de número ou é texto não numérico.
func jsonSize(v interface{}) *uint64 {
	switch x := v.(type) {
	case float64:
		u := uint64(x)
		return &u
	case int:
		u := uint64(x)
		return &u
	case int64:
		u := uint64(x)
		return &u
	case string:
		s := strings.TrimSpace(x)
		var parsed uint64
		if _, err := fmt.Sscanf(s, "%d", &parsed); err == nil {
			return &parsed
		}
		if parsed2, err2 := parseUint(s); err2 == nil {
			return &parsed2
		}
	case json.Number:
		if n, err := x.Int64(); err == nil {
			u := uint64(n)
			return &u
		}
	}
	return nil
}

// parseUint converte texto composto só de dígitos em uint64; qualquer outro
// caractere (sinal, espaço, letra, ponto) devolve erro. Texto vazio devolve
// zero sem erro, como o laço original.
func parseUint(s string) (uint64, error) {
	var v uint64
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return 0, &validationError{"not uint"}
		}
		v = v*10 + uint64(ch-'0')
	}
	return v, nil
}
