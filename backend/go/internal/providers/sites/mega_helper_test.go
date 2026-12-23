package sites

import (
	"io"
	"net/http"
)

// httpClient é um cliente mínimo só dos testes do Mega.
type httpClient struct{}

// get devolve o corpo de uma URL; erro de rede volta como erro.
func (httpClient) get(url string) ([]byte, error) {
	resp, err := http.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}
