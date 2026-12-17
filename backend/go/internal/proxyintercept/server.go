package proxyintercept

import (
	"database/sql"
	"log"
	"net"
	"net/http"
	"time"
)

// SpawnInterceptProxyManager inicia uma goroutine que lê as configurações a
// cada 5 segundos e, na primeira vez que encontra InterceptMode igual a
// proxy_only, sobe o servidor do proxy em ProxyAddr. A subida acontece uma
// única vez por processo (não há desligamento em runtime) e falhas de bind são
// apenas registradas em log.
func SpawnInterceptProxyManager(database *sql.DB, dbPath string) {
	go func() {
		started := false
		for {
			settings := loadSettings(database)
			if settings.InterceptMode == "proxy_only" && !started {
				started = true
				go runInterceptProxy(database, dbPath)
			}
			time.Sleep(5 * time.Second)
		}
	}()
}

// runInterceptProxy garante a CA local, abre o listener TCP em ProxyAddr e
// serve o proxyHandler até o processo terminar; se o bind falhar, registra o
// motivo e retorna sem derrubar o app.
func runInterceptProxy(database *sql.DB, dbPath string) {
	_, _ = ensureCAFiles(dbPath)
	ln, err := net.Listen("tcp", ProxyAddr)
	if err != nil {
		log.Printf("Não foi possível abrir intercept proxy em %s: %v", ProxyAddr, err)
		return
	}
	log.Printf("Intercept proxy rodando em http://%s", ProxyAddr)
	mux := http.NewServeMux()
	mux.HandleFunc("/", proxyHandler(database, dbPath))
	if err := http.Serve(ln, mux); err != nil {
		log.Printf("Intercept proxy encerrou com erro: %v", err)
	}
}

// Handler devolve o proxy HTTP configurado para o banco e o caminho do SQLite
// informados, sem abrir porta nem iniciar a gerência em background; serve para
// testes exercitarem o proxy com httptest.
func Handler(database *sql.DB, dbPath string) http.Handler {
	return proxyHandler(database, dbPath)
}
