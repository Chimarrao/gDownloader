import { type ChildProcess, spawn } from 'child_process'
import { backendSpawnOptions, killProcessTree } from './process-tree'
import { existsSync, lstatSync, mkdirSync, watch, type FSWatcher } from 'fs'
import { basename, dirname, join } from 'path'

import { app } from 'electron'
import { logMain } from './debug-log'

export interface BackendRuntimeOptions {
  dbPath: string
  startupTimeoutMs?: number
  createEnv: (dbPath: string) => NodeJS.ProcessEnv
  onStdErr?: (message: string) => void
  onRestarted?: (port: number) => Promise<void> | void
  /** Chamado quando o processo morre sozinho (não quando o app o encerra). */
  onExited?: () => void
}

function getBinaryName(): string {
  return process.platform === 'win32' ? 'gdownloader-go.exe' : 'gdownloader-go'
}

export function getBinaryPath(): string {
  const binaryName = getBinaryName()
  if (!app.isPackaged) {
    const localCandidates = [
      join(__dirname, '../../backend/go/bin', binaryName),
      join(__dirname, '../../backend/go', binaryName),
      join(__dirname, '../backend/go/bin', binaryName),
      join(__dirname, '../../out', binaryName),
      join(__dirname, '../out', binaryName),
    ]
      .filter((candidate) => existsSync(candidate))
      .sort((left, right) => lstatSync(right).mtimeMs - lstatSync(left).mtimeMs)

    if (localCandidates.length > 0) {
      return localCandidates[0]
    }
  }

  return join(process.resourcesPath, binaryName)
}

function spawnBackend(binaryPath: string, dbPath: string, env: NodeJS.ProcessEnv): ChildProcess {
  return spawn(binaryPath, [dbPath], backendSpawnOptions(env))
}

function watchBinary(binaryPath: string, onChange: () => void): () => void {
  const dir = dirname(binaryPath)
  const name = basename(binaryPath)
  let last = existsSync(binaryPath) ? lstatSync(binaryPath).mtimeMs : 0
  let timer: ReturnType<typeof setTimeout> | null = null
  let watcher: FSWatcher
  try {
    watcher = watch(dir, (_event, file) => {
      if (file && file !== name) return
      if (timer) clearTimeout(timer)
      timer = setTimeout(() => {
        if (!existsSync(binaryPath)) return
        const mtime = lstatSync(binaryPath).mtimeMs
        if (mtime <= last) return
        last = mtime
        onChange()
      }, 400)
    })
  } catch {
    return () => undefined
  }
  return () => {
    if (timer) clearTimeout(timer)
    watcher.close()
  }
}

async function waitForBinary(binaryPath: string, timeoutMs: number): Promise<void> {
  const started = Date.now()
  while (!existsSync(binaryPath)) {
    if (Date.now() - started > timeoutMs) {
      throw new Error(
        `Binário não encontrado em ${binaryPath}. Em dev o watcher compila; espere o primeiro build ou rode npm run build:go / cargo build.`,
      )
    }
    await new Promise((resolve) => setTimeout(resolve, 300))
  }
}

export function parseReadyPort(chunk: string): number | null {
  const readyMatch = chunk.match(/READY:(\{.+\})/)
  if (readyMatch) {
    try {
      const payload = JSON.parse(readyMatch[1]) as { port?: number }
      if (typeof payload.port === 'number' && payload.port > 0) {
        return payload.port
      }
    } catch {
      // fallback abaixo
    }
  }

  const portMatch = chunk.match(/PORT:(\d+)/)
  if (portMatch) {
    return Number.parseInt(portMatch[1], 10)
  }

  return null
}

// Backend (Go): atende toda a API e a fila de downloads. A interface fala só com ele.
// Build: cd backend/go && go build -o ../../out/gdownloader-go .
// eslint-disable-next-line @typescript-eslint/explicit-function-return-type
export function createBackendRuntime(options: BackendRuntimeOptions) {
  let backend: ChildProcess | null = null
  let port: number | null = null
  let startPromise: Promise<number> | null = null
  let appIsQuitting = false
  let stopWatching: (() => void) | null = null
  let restartTimer: ReturnType<typeof setTimeout> | null = null
  let restartAttempts = 0

  function clearRestartTimer(): void {
    if (restartTimer !== null) {
      clearTimeout(restartTimer)
      restartTimer = null
    }
  }

  // O backend não pode ficar morto: tenta subir de novo com espera crescente (1s, 2s, 4s... até 15s).
  function scheduleRestart(): void {
    if (appIsQuitting || restartTimer !== null) return
    const delayMs = Math.min(15_000, 1000 * 2 ** Math.min(restartAttempts, 4))
    restartAttempts += 1
    logMain('backend-runtime', 'Agendando reinício do Go', { delayMs, restartAttempts })
    restartTimer = setTimeout(() => {
      restartTimer = null
      void restart()
    }, delayMs)
  }

  async function restart(): Promise<void> {
    if (appIsQuitting || backend) return
    try {
      const nextPort = await start()
      await options.onRestarted?.(nextPort)
    } catch (error) {
      logMain('backend-runtime', 'Falha no reinício do Go', error)
      scheduleRestart()
    }
  }

  function getPort(): number | null {
    return port
  }
  function getPid(): number | null {
    return backend?.pid ?? null
  }
  function markQuitting(): void {
    appIsQuitting = true
  }
  function stop(): void {
    clearRestartTimer()
    startPromise = null
    stopWatching?.()
    stopWatching = null
    if (backend) {
      logMain('backend-runtime', 'Encerrando backend')
      const child = backend
      backend = null
      killProcessTree(child)
    }
    port = null
  }

  async function start(): Promise<number> {
    if (port && backend) return port
    if (startPromise) return startPromise
    const binaryPath = getBinaryPath()
    mkdirSync(dirname(options.dbPath), { recursive: true })
    if (!app.isPackaged) {
      await waitForBinary(binaryPath, options.startupTimeoutMs ?? 60_000)
    } else if (!existsSync(binaryPath)) {
      throw new Error(`Binário do backend não encontrado em ${binaryPath}`)
    }
    startPromise = new Promise((resolve, reject) => {
      logMain('backend-runtime', 'Iniciando backend', { binaryPath, dbPath: options.dbPath })
      const child = spawnBackend(binaryPath, options.dbPath, options.createEnv(options.dbPath))
      backend = child
      let settled = false
      let stdoutBuffer = ''
      const startupTimeout = setTimeout(() => {
        if (!settled) {
          settled = true
          reject(new Error(`Timeout: backend não iniciou`))
        }
      }, options.startupTimeoutMs ?? 15000)
      child.stdout?.on('data', (data: Buffer) => {
        stdoutBuffer += data.toString()
        const readyPort = parseReadyPort(stdoutBuffer)
        if (readyPort && !settled) {
          settled = true
          port = readyPort
          restartAttempts = 0
          clearRestartTimer()
          clearTimeout(startupTimeout)
          logMain('backend-runtime', 'backend pronto', { port: readyPort })
          if (!app.isPackaged) {
            stopWatching?.()
            stopWatching = watchBinary(binaryPath, () => {
              if (appIsQuitting) return
              logMain('backend-runtime', 'Binário do backend recompilado, reiniciando')
              void forceRestart()
            })
          }
          resolve(readyPort)
        }
      })
      child.stderr?.on('data', (data: Buffer) => {
        logMain('backend-runtime', 'stderr Go', data.toString().trim())
        options.onStdErr?.(data.toString().trim())
      })
      child.on('error', (error) => {
        clearTimeout(startupTimeout)
        startPromise = null
        if (!settled) {
          settled = true
          reject(error)
        }
      })
      child.on('exit', (code) => {
        clearTimeout(startupTimeout)
        if (backend !== child) return
        backend = null
        port = null
        startPromise = null
        if (!settled) {
          settled = true
          reject(new Error(`backend encerrou antes de pronto (código ${code})`))
          return
        }
        if (!appIsQuitting) {
          logMain('backend-runtime', 'backend encerrou sozinho, vai reiniciar', { code })
          options.onExited?.()
          scheduleRestart()
        }
      })
    })
    return startPromise.finally(() => {
      startPromise = null
    })
  }

  async function forceRestart(): Promise<number> {
    stop()
    const nextPort = await start()
    await options.onRestarted?.(nextPort)
    return nextPort
  }

  return {
    getPort,
    getPid,
    markQuitting,
    start,
    stop,
    forceRestart,
  }
}
