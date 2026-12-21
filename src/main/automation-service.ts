// Automação: o que o app faz sozinho ao CAPTURAR um link e depois de BAIXAR.
//
// Tudo aqui roda a mando do usuário e com a responsabilidade dele (a tela de Automação avisa):
//   - script de tratamento de link (JavaScript): recebe o link capturado e devolve o(s) link(s) que o
//     app deve usar no lugar. Roda num PROCESSO À PARTE (o próprio Electron em modo Node), com limite
//     de tempo, então um script travado não congela o app;
//   - comando no terminal: roda uma linha de comando (o link entra em {link} e na variável GDL_LINK);
//   - ação depois do download: desligar, hibernar/suspender ou rodar um comando.

import { spawn } from 'node:child_process'
import { homedir, tmpdir, userInfo } from 'node:os'

export type CaptureAction = 'none' | 'script' | 'command'
export type PostDownloadAction = 'none' | 'shutdown' | 'sleep' | 'custom_command'

export interface CaptureAutomationSettings {
  captureAction?: CaptureAction | string
  captureScript?: string
  captureCommand?: string
  /** No modo "comando": usar as URLs que o comando imprime como os novos links. */
  captureCommandUseOutput?: boolean
  outputDir?: string
}

/** Resultado do tratamento de UM link. `links: null` = manter o link original. */
export interface CaptureResult {
  links: string[] | null
  logs: string[]
  error?: string
}

const SCRIPT_TIMEOUT_MS = 60_000
const RESULT_MARK = '@@GDL_RESULT@@'
const LOG_MARK = '@@GDL_LOG@@'

/** Domínio de uma URL (vazio se não for uma URL válida). */
export function hostOfUrl(link: string): string {
  try {
    return new URL(link).hostname
  } catch {
    return ''
  }
}

/** Coloca um valor entre aspas simples para o shell (sh), mesmo com aspas dentro dele. */
export function shellQuote(value: string): string {
  return `'${value.replace(/'/g, `'\\''`)}'`
}

/** Variáveis do sistema oferecidas ao script/comando, além das do terminal. */
export function automationEnv(link: string, outputDir: string): Record<string, string> {
  const info = userInfo()
  return {
    ...(process.env as Record<string, string>),
    LINK: link,
    HOST: hostOfUrl(link),
    OUTPUT_DIR: outputDir,
    HOME: homedir(),
    USER: info.username,
    PLATFORM: process.platform,
    ARCH: process.arch,
    TMPDIR: tmpdir(),
    GDL_LINK: link,
    GDL_HOST: hostOfUrl(link),
    GDL_OUTPUT_DIR: outputDir,
  }
}

/** Padroniza o retorno do script: texto = 1 link; lista = vários; false = descartar; vazio = manter. */
export function normalizeScriptResult(value: unknown): string[] | null {
  if (value === false) return []
  if (typeof value === 'string') return value.trim() ? [value.trim()] : null
  if (Array.isArray(value)) {
    return value.filter((item): item is string => typeof item === 'string' && item.trim() !== '').map((item) => item.trim())
  }
  return null
}

// Código do processo-filho do script. Fica como texto para não precisar de um arquivo à parte no
// pacote do app. Lê { script, link, env } do stdin e escreve o resultado numa linha com marcador.
const RUNNER_SOURCE = String.raw`
const vm = require('node:vm')
const { spawn } = require('node:child_process')
let raw = ''
process.stdin.on('data', (chunk) => { raw += chunk })
process.stdin.on('end', async () => {
  const { script, link, env } = JSON.parse(raw)
  const log = (...parts) => console.log('${LOG_MARK}' + parts.map((part) => typeof part === 'string' ? part : JSON.stringify(part)).join(' '))
  const allowed = new Set(['https', 'http', 'fs', 'path', 'os', 'crypto', 'url', 'util', 'tls', 'child_process'])
  const safeRequire = (name) => {
    const bare = String(name).replace(/^node:/, '')
    if (!allowed.has(bare)) throw new Error('módulo não permitido: ' + name)
    return require('node:' + bare)
  }
  const exec = (command, args = [], options = {}) => new Promise((resolve, reject) => {
    const child = spawn(command, args, { env: { ...process.env, ...env }, ...options })
    let stdout = ''
    let stderr = ''
    child.stdout.on('data', (data) => { stdout += data })
    child.stderr.on('data', (data) => { stderr += data })
    child.on('error', reject)
    child.on('close', (code) => resolve({ code, stdout, stderr }))
  })
  let host = ''
  try { host = new URL(link).hostname } catch {}
  const context = vm.createContext({
    link, host, env, log, exec, fetch,
    sleep: (ms) => new Promise((done) => setTimeout(done, ms)),
    require: safeRequire,
    URL, URLSearchParams, Buffer, TextEncoder, TextDecoder, setTimeout, clearTimeout,
    console: { log, error: log, warn: log },
  })
  try {
    const wrapped = script + '\n;(typeof handle === "function") ? handle(link, { link, host, env }) : undefined'
    const value = await new vm.Script(wrapped, { filename: 'script-de-captura.js' }).runInContext(context)
    console.log('${RESULT_MARK}' + JSON.stringify({ ok: true, value: value === undefined ? null : value }))
  } catch (error) {
    console.log('${RESULT_MARK}' + JSON.stringify({ ok: false, error: error && error.message ? error.message : String(error) }))
  }
  process.exit(0)
})
`

/** Roda o script do usuário para UM link, num processo à parte com limite de tempo. */
export async function runCaptureScript(
  script: string,
  link: string,
  outputDir: string,
  timeoutMs = SCRIPT_TIMEOUT_MS,
): Promise<CaptureResult> {
  return new Promise((resolve) => {
    const logs: string[] = []
    let stdout = ''
    let settled = false
    const finish = (result: CaptureResult): void => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      resolve(result)
    }
    // O próprio executável do Electron roda como Node puro com ELECTRON_RUN_AS_NODE.
    const child = spawn(process.execPath, ['-e', RUNNER_SOURCE], {
      env: { ...process.env, ELECTRON_RUN_AS_NODE: '1' },
      stdio: ['pipe', 'pipe', 'pipe'],
    })
    const timer = setTimeout(() => {
      child.kill('SIGKILL')
      finish({ links: null, logs, error: `O script passou de ${Math.round(timeoutMs / 1000)} s e foi interrompido.` })
    }, timeoutMs)
    child.stdout.on('data', (data: Buffer) => {
      stdout += data.toString()
    })
    child.stderr.on('data', (data: Buffer) => {
      logs.push(data.toString().trim())
    })
    child.on('error', (error) => finish({ links: null, logs, error: error.message }))
    child.on('close', () => {
      let outcome: { ok: boolean; value?: unknown; error?: string } | null = null
      for (const line of stdout.split('\n')) {
        if (line.startsWith(LOG_MARK)) logs.push(line.slice(LOG_MARK.length))
        else if (line.startsWith(RESULT_MARK)) outcome = JSON.parse(line.slice(RESULT_MARK.length))
      }
      if (!outcome) return finish({ links: null, logs, error: 'O script terminou sem devolver resultado.' })
      if (!outcome.ok) return finish({ links: null, logs, error: outcome.error })
      finish({ links: normalizeScriptResult(outcome.value), logs })
    })
    child.stdin.end(JSON.stringify({ script, link, env: automationEnv(link, outputDir) }))
  })
}

/** Roda a linha de comando do usuário para UM link ({link} e GDL_LINK recebem o link). */
export async function runCaptureCommand(
  command: string,
  link: string,
  outputDir: string,
  useOutput: boolean,
  timeoutMs = SCRIPT_TIMEOUT_MS,
): Promise<CaptureResult> {
  return new Promise((resolve) => {
    const line = command.replace(/\{link\}/g, process.platform === 'win32' ? `"${link}"` : shellQuote(link))
    const child =
      process.platform === 'win32'
        ? spawn('cmd.exe', ['/d', '/s', '/c', line], { env: automationEnv(link, outputDir) })
        : spawn('/bin/sh', ['-c', line], { env: automationEnv(link, outputDir) })
    let stdout = ''
    const logs: string[] = []
    const timer = setTimeout(() => {
      child.kill('SIGKILL')
      resolve({ links: null, logs, error: `O comando passou de ${Math.round(timeoutMs / 1000)} s e foi interrompido.` })
    }, timeoutMs)
    child.stdout.on('data', (data: Buffer) => {
      stdout += data.toString()
    })
    child.stderr.on('data', (data: Buffer) => logs.push(data.toString().trim()))
    child.on('error', (error) => {
      clearTimeout(timer)
      resolve({ links: null, logs, error: error.message })
    })
    child.on('close', (code) => {
      clearTimeout(timer)
      logs.push(...stdout.split('\n').filter(Boolean))
      if (code !== 0) return resolve({ links: null, logs, error: `O comando terminou com código ${code}.` })
      if (!useOutput) return resolve({ links: null, logs })
      const urls = stdout.split(/\s+/).filter((part) => /^https?:\/\//i.test(part))
      resolve({ links: urls.length > 0 ? urls : null, logs })
    })
  })
}

/**
 * Aplica a automação de captura a uma lista de links. Devolve a lista final (cada link original
 * pode virar 0, 1 ou vários) e os avisos. Erros de um link não derrubam os outros: ele é mantido.
 */
export async function processCapturedLinks(
  links: string[],
  settings: CaptureAutomationSettings,
  concurrency = 4,
): Promise<{ links: string[]; messages: string[]; mapping: Array<[string, string[]]> }> {
  const action = settings.captureAction ?? 'none'
  if (action === 'none' || links.length === 0) return { links, messages: [], mapping: links.map((link) => [link, [link]]) }
  const outputDir = settings.outputDir ?? ''
  const results: Array<string[]> = new Array(links.length)
  const messages: string[] = []
  let next = 0

  const worker = async (): Promise<void> => {
    while (next < links.length) {
      const index = next++
      const link = links[index]
      const result =
        action === 'script'
          ? await runCaptureScript(settings.captureScript ?? '', link, outputDir)
          : await runCaptureCommand(settings.captureCommand ?? '', link, outputDir, settings.captureCommandUseOutput === true)
      if (result.error) messages.push(`${link}: ${result.error}`)
      // null = manter o link; lista vazia = o script descartou; lista = substituir
      results[index] = result.links ?? [link]
    }
  }
  await Promise.all(Array.from({ length: Math.min(concurrency, links.length) }, () => worker()))
  const seen = new Set<string>()
  const finalLinks: string[] = []
  for (const group of results) {
    for (const url of group) {
      if (!seen.has(url)) {
        seen.add(url)
        finalLinks.push(url)
      }
    }
  }
  // mapping: o que cada link original virou (a tela guarda isso para não rodar o script de novo)
  return { links: finalLinks, messages, mapping: links.map((link, index): [string, string[]] => [link, results[index]]) }
}

/** Executa a ação escolhida para depois do download. Devolve uma mensagem de erro, se houver. */
export async function runPostDownloadAction(action: PostDownloadAction, command: string): Promise<string | null> {
  const run = (cmd: string, args: string[]): Promise<string | null> =>
    new Promise((resolve) => {
      const child = spawn(cmd, args, { stdio: 'ignore', detached: true })
      child.on('error', (error) => resolve(error.message))
      child.on('close', (code) => resolve(code === 0 ? null : `${cmd} terminou com código ${code}`))
    })
  switch (action) {
    case 'shutdown':
      if (process.platform === 'darwin') return run('osascript', ['-e', 'tell app "System Events" to shut down'])
      if (process.platform === 'win32') return run('shutdown', ['/s', '/t', '5'])
      return run('shutdown', ['-h', 'now'])
    case 'sleep':
      // O macOS não tem "hibernar" por comando: suspende (modo repouso), que retoma na hora.
      if (process.platform === 'darwin') return run('pmset', ['sleepnow'])
      if (process.platform === 'win32') return run('shutdown', ['/h'])
      return run('systemctl', ['hibernate'])
    case 'custom_command':
      if (!command.trim()) return null
      return process.platform === 'win32'
        ? run('cmd.exe', ['/d', '/s', '/c', command])
        : run('/bin/sh', ['-c', command])
    default:
      return null
  }
}
