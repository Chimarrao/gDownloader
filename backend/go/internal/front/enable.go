package front

import (
	"context"
	"database/sql"
	"log"
	"strings"

	"github.com/gorilla/mux"

	"gdownloader-go/internal/engine"
)

// EnableEngine liga o motor de download em Go, mas só se a lista de providers
// vier preenchida (ex.: "PixelDrain,Gofile"). Com a lista vazia, que é o
// padrão, nada muda: o motor nem é criado e o Rust baixa tudo.
//
// Um host só deve entrar na lista quando o motor baixar tão bem quanto o Rust.
// Devolve true se o motor foi ligado.
//
// Isto fica aqui, e não no main.go, de propósito: o main.go nunca menciona o
// motor, e um teste do pacote engine garante isso. Assim ninguém sobe uma
// segunda fila por engano e baixa o mesmo arquivo duas vezes.
func (f *Front) EnableEngine(router *mux.Router, database *sql.DB, providerList string) bool {
	names := splitProviders(providerList)
	if len(names) == 0 {
		return false
	}
	motor := engine.New(database, 0)
	motor.SetProviders(names)
	f.motor = motor
	if err := motor.Restore(context.Background()); err != nil {
		log.Printf("motor Go: falha ao restaurar a fila: %v", err)
	}
	f.RegisterDownloads(router, motor)
	log.Printf("motor Go: assumiu os providers %v", names)
	return true
}

// ApplyLimits repassa o teto de downloads e a banda total ao motor, quando
// ele está ligado. Sem motor, não faz nada: o Rust continua dono da fila.
// globalBytesPerSec 0 não limita a banda.
func (f *Front) ApplyLimits(maxConcurrent int, globalBytesPerSec uint64) {
	if f.motor == nil {
		return
	}
	f.motor.SetLimits(maxConcurrent, globalBytesPerSec)
}

// SetTorPort repassa a porta SOCKS que o usuário já abriu. Não inicia o Tor.
func (f *Front) SetTorPort(port uint16) {
	if f.motor == nil {
		return
	}
	f.motor.SetTorPort(port)
}

// ApplyMaxConcurrent muda só o máximo de downloads. Não zera a banda.
func (f *Front) ApplyMaxConcurrent(maxConcurrent int) {
	if f.motor == nil {
		return
	}
	f.motor.SetMaxConcurrent(maxConcurrent)
}

// ApplySpeedLimit muda só o teto total de banda (bytes/s; 0 = livre).
func (f *Front) ApplySpeedLimit(bytesPerSec uint64) {
	if f.motor == nil {
		return
	}
	f.motor.SetGlobalSpeedLimit(bytesPerSec)
}

// splitProviders separa a lista de hosts de ENGINE_PROVIDERS ("PixelDrain,
// Gofile") em nomes aparados, ignorando espaços e itens vazios. Lista vazia
// devolve nil, e é isso que mantém o motor Go desligado.
func splitProviders(raw string) []string {
	var names []string
	for _, name := range strings.Split(raw, ",") {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	return names
}
