import { join } from 'node:path'

import { app } from 'electron'

/**
 * Pasta com as cópias que vêm no instalador (resources/bin). No app instalado fica em
 * `<resources>/bin`; em desenvolvimento, em `<projeto>/resources/bin` (vazia até rodar
 * `node tools/fetch-binaries.mjs`, e tudo bem: nesse caso o app baixa sozinho).
 */
export function bundledBinDir(): string {
  return app.isPackaged ? join(process.resourcesPath, 'bin') : join(app.getAppPath(), 'resources', 'bin')
}
