import { existsSync, readFileSync, statSync } from 'fs'
import { join } from 'path'

/**
 * Painel "Claude" (controle remoto). O Claude grava <pasta do banco>/claude-activity.json
 * e o app mostra em tela, ao vivo, o que ele está fazendo.
 * Formato: { updatedAt, task, status, items: [{ id, title, status, percent, speed, note }], log: [string] }
 */
export function createClaudeActivityFeed(options: { dataDir: string; onChange: (data: unknown) => void }) {
  const file = join(options.dataDir, 'claude-activity.json')
  let timer: NodeJS.Timeout | null = null
  let lastMtime = 0
  let current: unknown = null

  function read(): void {
    try {
      if (!existsSync(file)) {
        if (current !== null) { current = null; options.onChange(null) }
        return
      }
      const m = statSync(file).mtimeMs
      if (m === lastMtime) return
      lastMtime = m
      current = JSON.parse(readFileSync(file, 'utf8'))
      options.onChange(current)
    } catch {
      /* arquivo sendo gravado: tenta no próximo ciclo */
    }
  }

  return {
    get: (): unknown => { read(); return current },
    start: (): void => { if (!timer) { read(); timer = setInterval(read, 1000) } },
    stop: (): void => { if (timer) { clearInterval(timer); timer = null } },
  }
}
