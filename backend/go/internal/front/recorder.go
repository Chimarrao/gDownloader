package front

import (
	"bytes"
	"net/http"
)

// recorder guarda a resposta de um handler para decidir depois o que fazer
// com ela (devolver, descartar ou trocar pela do Rust). É um substituto
// pequeno do httptest.ResponseRecorder, que não deve ir no binário.
type recorder struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func newRecorder() *recorder {
	return &recorder{header: http.Header{}}
}

// Header devolve o mapa de cabeçalhos que o handler está montando. O recorder
// só o guarda; o cliente de verdade recebe tudo junto no replay.
func (r *recorder) Header() http.Header { return r.header }

// WriteHeader guarda o primeiro status informado, como o net/http faz:
// chamadas seguintes são ignoradas, e sem chamada o status vale 200.
func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

// Write anexa os bytes ao corpo guardado e, se nenhum status foi declarado,
// marca 200 — mesmo comportamento de http.ResponseWriter.
func (r *recorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.body.Write(data)
}

// statusCode devolve o status gravado; handler que não escreveu nada vale 200.
func (r *recorder) statusCode() int {
	if r.status == 0 {
		return http.StatusOK
	}
	return r.status
}

// replay devolve a resposta guardada ao cliente de verdade.
func (r *recorder) replay(w http.ResponseWriter) {
	for name, values := range r.header {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	w.WriteHeader(r.statusCode())
	_, _ = w.Write(r.body.Bytes())
}
