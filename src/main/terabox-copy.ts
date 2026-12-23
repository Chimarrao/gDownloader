// Cópias temporárias na conta do TeraBox.
//
// O TeraBox não deixa baixar direto de um link compartilhado: o arquivo precisa ser salvo na conta
// de quem baixa, e só então a API entrega o endereço de download. Este módulo guarda o que é
// preciso para fazer isso com segurança:
//   - scripts que rodam DENTRO da página do TeraBox (usam a sessão logada e os tokens da página);
//   - um registro em disco das cópias que o app criou, para apagar só elas (nunca um arquivo que o
//     usuário já tinha) e limpar as que sobraram se o app fechar no meio de um download.

import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'fs'
import { dirname, join } from 'path'

import { app } from 'electron'

/** Uma cópia que o app salvou na conta e ainda precisa apagar. */
export interface TempCopy {
  /** Id da tentativa de download que a pediu (o motor Go o gera): libera tudo dela de uma vez. */
  lease: string
  fsId: string
  path: string
  name: string
  size: number
  savedAt: string
}

/** Um item da raiz da conta, como a API de listagem devolve. */
export interface AccountEntry {
  fsId: string
  name: string
  path: string
  size: number
  isDir: boolean
}

export interface AccountSnapshot {
  entries: AccountEntry[]
  /** Espaço da conta em bytes; 0 quando a consulta falhou (aí não bloqueamos o download). */
  total: number
  used: number
}

function registryPath(): string {
  return join(app.getPath('userData'), 'terabox-temp-copies.json')
}

export function readTempCopies(): TempCopy[] {
  try {
    const parsed = JSON.parse(readFileSync(registryPath(), 'utf8')) as unknown
    return Array.isArray(parsed) ? (parsed as TempCopy[]).filter((copy) => copy && copy.fsId) : []
  } catch {
    return []
  }
}

function writeTempCopies(copies: TempCopy[]): void {
  const file = registryPath()
  if (!existsSync(dirname(file))) mkdirSync(dirname(file), { recursive: true })
  writeFileSync(file, JSON.stringify(copies, null, 2))
}

export function rememberTempCopy(copy: TempCopy): void {
  writeTempCopies([...readTempCopies().filter((item) => item.fsId !== copy.fsId), copy])
}

export function forgetTempCopy(fsId: string): void {
  writeTempCopies(readTempCopies().filter((item) => item.fsId !== fsId))
}

/**
 * Funções comuns dos scripts de página: lê os tokens da página (jsToken e bdstoken ficam no HTML)
 * e chama a API do TeraBox com a sessão do navegador.
 */
const PAGE_API_JS = String.raw`
  const tokens = () => {
    const html = document.documentElement.outerHTML
    return {
      jsToken: (html.match(/fn%28%22([A-F0-9]{32,})%22%29/i) || [])[1] || '',
      bdstoken: (html.match(/bdstoken":"([^"]+)"/) || [])[1] || '',
    }
  }
  const api = async (path, extra, init) => {
    const { jsToken, bdstoken } = tokens()
    const params = new URLSearchParams({
      app_id: '250528', web: '1', channel: 'dubox', clienttype: '0',
      jsToken, bdstoken, 'dp-logid': String(Date.now()), ...extra,
    })
    const response = await fetch(path + '?' + params.toString(), {
      credentials: 'include',
      headers: {
        Accept: 'application/json, text/plain, */*',
        'X-Requested-With': 'XMLHttpRequest',
        ...((init && init.headers) || {}),
      },
      method: (init && init.method) || 'GET',
      body: init && init.body,
    })
    return response.json()
  }
`

/** Lista a raiz da conta (todas as páginas) e lê o espaço usado. */
export const ACCOUNT_SNAPSHOT_JS = `(async () => {
  ${PAGE_API_JS}
  if (!tokens().jsToken || !tokens().bdstoken) return { ok: false, error: 'tokens ausentes' }
  const entries = []
  for (let page = 1; page <= 200; page++) {
    const result = await api('/api/list', { order: 'time', desc: '1', dir: '/', num: '100', page: String(page) })
    if (result.errno !== 0) return { ok: false, error: 'listagem errno ' + result.errno }
    const list = result.list || []
    for (const file of list) {
      entries.push({
        fsId: String(file.fs_id), name: String(file.server_filename || ''), path: String(file.path || ''),
        size: Number(file.size) || 0, isDir: Number(file.isdir) === 1,
      })
    }
    if (list.length < 100) break
  }
  let total = 0
  let used = 0
  try {
    const quota = await api('/api/quota', { checkfree: '1', checkexpire: '1' })
    if (quota.errno === 0) { total = Number(quota.total) || 0; used = Number(quota.used) || 0 }
  } catch (error) {}
  return { ok: true, entries, total, used }
})()`

/**
 * Pede o endereço de download de um arquivo da conta. A API exige uma assinatura calculada por uma
 * função que o próprio servidor manda (sign2); por isso ela é executada aqui, na página.
 */
export function dlinkScript(fsId: string, signHelper: string): string {
  return `(async () => {
    ${PAGE_API_JS}
    const customBase64 = ${signHelper}
    const home = await api('/api/home/info', {})
    const data = home.data || home
    const source = String(data.sign2 || '').trim().replace(/;\\s*$/, '')
    let signFn
    try { signFn = new Function('return ' + source)() } catch (error) { signFn = new Function('return (' + source + ')')() }
    const sign = customBase64(signFn(data.sign3, data.sign1))
    const result = await api('/api/download', {
      fidlist: JSON.stringify([${JSON.stringify(fsId)}]), type: 'dlink', vip: '2', sign,
      timestamp: String(data.timestamp), need_speed: '0',
    })
    const link = result && result.dlink && result.dlink[0] && result.dlink[0].dlink
    return link ? { ok: true, dlink: link } : { ok: false, error: 'errno ' + (result && result.errno) }
  })()`
}

/**
 * Apaga um arquivo da conta pelo caminho exato. O TeraBox recusa (errno 450016 "need verify") se
 * faltar o jsToken ou se o pedido for do modo assíncrono 2; com jsToken e async=1 ele aceita.
 */
export function deleteScript(path: string): string {
  return `(async () => {
    ${PAGE_API_JS}
    const result = await api('/api/filemanager', { async: '1', onnest: 'fail', opera: 'delete' }, {
      method: 'POST',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded; charset=UTF-8' },
      body: new URLSearchParams({ filelist: JSON.stringify([${JSON.stringify(path)}]) }).toString(),
    })
    return { ok: result.errno === 0, errno: result.errno, error: result.errmsg || '' }
  })()`
}
