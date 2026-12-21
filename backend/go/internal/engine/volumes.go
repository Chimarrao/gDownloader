package engine

import (
	"bufio"
	"io"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// Política para volumes EXTERNOS (HD/SSD em USB, pendrive, cartão).
//
// Gravar vários arquivos grandes ao mesmo tempo num disco externo é o pior caso: em HD o cabeçote
// fica pulando entre as partes, o macOS (exFAT via FSKit, que roda fora do kernel) gasta CPU e
// memória a cada gravação pequena, e juntar as partes no fim lê e regrava o arquivo inteiro de
// novo. Já houve travamento total do computador nesse cenário. Por isso, em volume externo:
//   - cada download usa UMA conexão, gravando direto no arquivo final (sem partes e sem junção);
//   - no máximo externalMaxWriters downloads gravam no mesmo volume ao mesmo tempo.
//
// O disco interno não muda: continua com as partes paralelas e o limite geral.
const (
	externalMaxWriters = 2
	externalPartCount  = 1
	// maxPartScan é até que índice de .partN se procura no disco (o app usa no máximo 16 partes).
	maxPartScan = 64
	// writeBufferSize junta as gravações em blocos grandes antes de ir ao disco: muito menos
	// chamadas ao sistema de arquivos (o que mais pesa no exFAT do macOS e em disco USB).
	writeBufferSize = 4 << 20
)

// volume identifica o volume em que um caminho fica e se ele é externo.
type volume struct {
	key      string
	external bool
}

// locator descobre o volume de uma pasta. Fica num ponteiro atômico para os testes poderem trocá-lo
// enquanto goroutines de outros testes ainda consultam (setVolumeLocator).
var locator atomic.Pointer[func(string) volume]

func init() {
	locator.Store(&volumeOfFunc)
}

var volumeOfFunc = volumeOf

// setVolumeLocator troca a função que descobre o volume e devolve a que desfaz a troca (uso em testes).
func setVolumeLocator(next func(string) volume) (restore func()) {
	previous := locator.Swap(&next)
	clearVolumeCache()
	return func() {
		locator.Store(previous)
		clearVolumeCache()
	}
}

func clearVolumeCache() {
	volumeCache.Range(func(key, _ any) bool {
		volumeCache.Delete(key)
		return true
	})
}

var volumeCache sync.Map // pasta → volume (descobrir exige stat; a pasta quase nunca muda de volume)

// volumeFor devolve o volume do arquivo `path`, guardando a resposta por pasta.
func volumeFor(path string) volume {
	dir := filepath.Dir(path)
	if cached, ok := volumeCache.Load(dir); ok {
		return cached.(volume)
	}
	found := (*locator.Load())(dir)
	volumeCache.Store(dir, found)
	return found
}

// effectiveParts decide quantas conexões usar: em volume externo, uma só (ver acima), a menos que
// já existam partes de uma tentativa anterior, que precisam terminar do jeito que começaram.
func effectiveParts(dest string, requested uint32) uint32 {
	if requested <= externalPartCount {
		return requested
	}
	if !volumeFor(dest).external || hasPartFiles(dest) {
		return requested
	}
	return externalPartCount
}

// hasPartFiles diz se já há algum arquivo .partN deste destino no disco.
func hasPartFiles(dest string) bool {
	for index := 0; index < maxPartScan; index++ {
		if existingPartSize(partFile(dest, index)) > 0 {
			return true
		}
	}
	return false
}

// flushInterval é o máximo de tempo que bytes já recebidos ficam só na memória: se o processo for
// morto, no máximo ~1 s de download se perde (a retomada continua do tamanho real do arquivo).
const flushInterval = time.Second

// bufferedFile é um escritor em blocos grandes (writeBufferSize) que também descarrega para o disco
// a cada flushInterval. Flush() precisa ser chamado ao terminar, pausar ou falhar.
type bufferedFile struct {
	out  *bufio.Writer
	last time.Time
}

// newBufferedFile envolve `file` no escritor em blocos.
func newBufferedFile(file io.Writer) *bufferedFile {
	return &bufferedFile{out: bufio.NewWriterSize(file, writeBufferSize), last: time.Now()}
}

// Write guarda os bytes no buffer e descarrega se já passou flushInterval desde a última descarga.
func (b *bufferedFile) Write(data []byte) (int, error) {
	written, err := b.out.Write(data)
	if err == nil && time.Since(b.last) >= flushInterval {
		err = b.Flush()
	}
	return written, err
}

// Flush manda para o disco tudo o que está no buffer.
func (b *bufferedFile) Flush() error {
	b.last = time.Now()
	return b.out.Flush()
}

var (
	mergeLocksMu sync.Mutex
	mergeLocks   = map[string]*sync.Mutex{}
)

// acquireMergeSlot garante UMA junção de partes por vez em cada volume externo (juntar lê e regrava o
// arquivo inteiro: duas ao mesmo tempo no mesmo disco USB são o pior caso). Devolve a função que
// libera a vaga. No disco interno não espera nada.
func acquireMergeSlot(dest string) func() {
	vol := volumeFor(dest)
	if !vol.external {
		return func() {}
	}
	mergeLocksMu.Lock()
	lock := mergeLocks[vol.key]
	if lock == nil {
		lock = &sync.Mutex{}
		mergeLocks[vol.key] = lock
	}
	mergeLocksMu.Unlock()
	lock.Lock()
	return lock.Unlock
}
