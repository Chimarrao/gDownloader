// Package system informa o uso e a lista de discos para as rotas
// /system/disk (uso de um caminho) e /system/disks (lista de volumes).
//
// O Rust usa a biblioteca sysinfo para enumerar discos; aqui a lista é
// montada de forma simples: o volume raiz sempre entra, em macOS entram
// também os volumes de /Volumes/* e no Linux os pontos de montagem de
// /proc/mounts (fora os virtuais). O resultado é ordenado pelo tamanho total,
// do maior para o menor, e mantém a mesma forma JSON do Rust.
//
// Arquivos:
//   - disk_usage.go  DiskUsage, uso de um caminho e leitura de espaço (Statfs)
//   - disks.go       DiskEntry, lista de volumes por sistema operacional
package system
