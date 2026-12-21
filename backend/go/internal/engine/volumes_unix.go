//go:build !windows

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

var (
	internalOnce sync.Once
	internalDevs map[string]bool
)

// deviceOf devolve o identificador do dispositivo de um caminho que existe.
func deviceOf(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", false
	}
	return fmt.Sprint(stat.Dev), true
}

// internalDevices são os dispositivos "de casa": a raiz, a pasta do usuário e a pasta temporária.
// Qualquer outro volume (em /Volumes, /media, /mnt...) é tratado como externo.
func internalDevices() map[string]bool {
	internalOnce.Do(func() {
		internalDevs = map[string]bool{}
		candidates := []string{"/", os.TempDir()}
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates, home)
		}
		for _, path := range candidates {
			if dev, ok := deviceOf(path); ok {
				internalDevs[dev] = true
			}
		}
	})
	return internalDevs
}

// volumeOf acha o volume subindo até a pasta existente mais próxima.
func volumeOf(path string) volume {
	current := path
	for {
		if dev, ok := deviceOf(current); ok {
			return volume{key: dev, external: !internalDevices()[dev]}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return volume{}
		}
		current = parent
	}
}
