//go:build windows

package engine

import (
	"os"
	"path/filepath"
	"strings"
)

// volumeOf no Windows usa a letra da unidade: tudo que não for a unidade do sistema é externo.
func volumeOf(path string) volume {
	abs, err := filepath.Abs(path)
	if err != nil {
		return volume{}
	}
	name := strings.ToUpper(filepath.VolumeName(abs))
	system := strings.ToUpper(os.Getenv("SystemDrive"))
	return volume{key: name, external: name != "" && name != system}
}
