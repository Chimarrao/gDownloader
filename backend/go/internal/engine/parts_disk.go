package engine

import (
	"os"

	"gdownloader-go/internal/providers/sites"
)

// bytesOnDisk soma o que o disco já tem deste destino: as partes (.partN) e/ou o arquivo parcial
// de fluxo único. É o ponto de partida real de uma tentativa (retomada): a velocidade e o limite de
// banda só contam o que passa disso.
func bytesOnDisk(dest string) uint64 {
	var total uint64
	for index := 0; index < maxPartScan; index++ {
		total += existingPartSize(partFile(dest, index))
	}
	if info, err := os.Stat(dest); err == nil && !info.IsDir() && uint64(info.Size()) > total {
		total = uint64(info.Size())
	}
	return total
}

// sumParts soma os tamanhos dos arquivos .partN existentes no disco e ignora
// partes ainda ausentes ou diretórios, devolvendo o total já baixado.
func sumParts(dest string, parts []sites.PartRange) uint64 {
	var total uint64
	for _, part := range parts {
		info, err := os.Stat(partFile(dest, part.Index))
		if err == nil && !info.IsDir() {
			total += uint64(info.Size())
		}
	}
	return total
}
