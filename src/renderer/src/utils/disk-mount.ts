/**
 * Descobre em qual disco (ponto de montagem) cada pasta de destino está e soma, por disco,
 * quanto a fila de downloads ainda vai ocupar.
 *
 * Por que existe: o painel de espaço em disco olhava só a pasta de saída padrão das configurações,
 * então um download mandado para outro disco (ex.: /Volumes/YUMI) mostrava o uso do disco do sistema.
 */

/** Quanto falta baixar em uma pasta de destino. */
export interface QueuedPath {
  path: string
  bytes: number
}

/** Normaliza um caminho para comparar: acentos em NFC (o macOS mistura NFC e NFD) e sem barra final. */
export function normalizePath(path: string): string {
  const trimmed = path.normalize('NFC').replace(/[\\/]+$/, '')
  return trimmed === '' ? '/' : trimmed
}

/**
 * Devolve o ponto de montagem mais específico que contém `path`, ou `null` se nenhum contém.
 * "/Volumes/YUMI/filmes" pertence a "/Volumes/YUMI" e não a "/"; "/Volumes/YUMI2" NÃO pertence a
 * "/Volumes/YUMI" (comparamos por pasta inteira, não por prefixo de texto).
 */
export function findMountFor(path: string, mounts: string[]): string | null {
  const target = normalizePath(path)
  let best: string | null = null
  for (const mount of mounts) {
    const base = normalizePath(mount)
    const contains = base === '/' || target === base || target.startsWith(`${base}/`)
    if (contains && (best === null || normalizePath(best).length < base.length)) best = mount
  }
  return best
}

/** Soma, por ponto de montagem, o que a fila ainda vai ocupar. Caminhos sem disco conhecido são ignorados. */
export function queuedBytesByMount(entries: QueuedPath[], mounts: string[]): Map<string, number> {
  const totals = new Map<string, number>()
  for (const entry of entries) {
    const mount = findMountFor(entry.path, mounts)
    if (mount === null) continue
    totals.set(mount, (totals.get(mount) ?? 0) + Math.max(0, entry.bytes))
  }
  return totals
}

/**
 * Escolhe qual disco o painel lateral mostra: o que tem mais bytes na fila; se a fila está vazia,
 * o disco da pasta padrão (`fallbackMount`). Devolve `null` se não há nenhum disco conhecido.
 */
export function pickFocusMount(
  queued: Map<string, number>,
  mounts: string[],
  fallbackMount: string | null,
): string | null {
  let best: string | null = null
  let bestBytes = 0
  for (const [mount, bytes] of queued) {
    if (bytes > bestBytes && mounts.includes(mount)) {
      best = mount
      bestBytes = bytes
    }
  }
  if (best !== null) return best
  if (fallbackMount !== null && mounts.includes(fallbackMount)) return fallbackMount
  return mounts[0] ?? null
}

/** Nome para mostrar: o volume raiz vira "Disco do sistema", os outros usam o nome do volume. */
export function diskLabel(disk: { name: string; mount: string }): string {
  return disk.mount === '/' ? 'Disco do sistema' : disk.name || disk.mount
}
