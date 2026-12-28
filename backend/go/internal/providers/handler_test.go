package providers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"testing"

	"gdownloader-go/internal/db"
	"gdownloader-go/internal/db/migrations"
)

// Com o botão Tor (ou um proxy) ligado, a consulta do link também passa pelo proxy: o site não vê o
// IP real do usuário. Sem proxy configurado, a consulta vai direto (cliente nil).
func TestConsultaDeLinkUsaOProxyDasConfiguracoes(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "teste.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := migrations.Run(database); err != nil {
		t.Fatal(err)
	}
	if fileInfoClient(database) != nil {
		t.Fatal("sem proxy a consulta deve ir direto")
	}

	var seen []string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.String())
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(proxy.Close)
	address, _ := url.Parse(proxy.URL)
	port, _ := strconv.Atoi(address.Port())
	settings := `{"proxyMode":"http","proxyHost":"` + address.Hostname() + `","proxyPort":` + strconv.Itoa(port) + `}`
	if err := db.SaveRawSettings(database, "public_settings", []byte(settings)); err != nil {
		t.Fatal(err)
	}
	client := fileInfoClient(database)
	if client == nil {
		t.Fatal("com proxy configurado a consulta deve usá-lo")
	}
	response, err := client.Get("http://site-que-nao-existe.invalid/arquivo.bin")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if len(seen) != 1 || seen[0] != "http://site-que-nao-existe.invalid/arquivo.bin" {
		t.Fatalf("o proxy viu %v", seen)
	}
}
