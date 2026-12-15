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
}

function getRustBinaryName(): string {
  return process.platform === 'win32' ? 'gdownloader-backend.exe' : 'gdownloader-backend'
}

function getGoBinaryName(): string {
  return process.platform === 'win32' ? 'gdownloader-go.exe' : 'gdownloader-go'
}

export function getRustBinaryPath(): string {
  const binaryName = getRustBinaryName()
  if (!app.isPackaged) {
    const localCandidates = [
      join(__dirname, '../../backend/rust/target/debug', binaryName),
      join(__dirname, '../../backend/rust/target/release', binaryName),
    ]
      .filter((candidate) => existsSync(candidate))
      .sort((left, right) => lstatSync(right).mtimeMs - lstatSync(left).mtimeMs)

    if (localCandidates.length > 0) {
      return localCandidates[0]
    }
  }

  return join(process.resourcesPath, binaryName)
}

export function getGoBinaryPath(): string {
  const binaryName = getGoBinaryName()
  if (!app.isPackaged) {
    const localCandidates = [
      join(__dirname, '../../backend/go/bin', binaryName),
      join(__dirname, '../../backend/go', binaryName),
      join(__dirname, '../backend/go/bin', binaryName),
      join(__dirname, '../../out', binaryName),
      join(__dirname, '../out', binaryName),
      '/tmp/gdownloader-go',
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

export function parseRustReadyPort(chunk: string): number | null {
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

// eslint-disable-next-line @typescript-eslint/explicit-function-return-type
export function createBackendRuntime(options: BackendRuntimeOptions) {
  let backend: ChildProcess | null = null
  let port: number | null = null
  let restartTimer: ReturnType<typeof setTimeout> | null = null
  let restartAttempts = 0
  let appIsQuitting = false
  let startPromise: Promise<number> | null = null
  let stopWatching: (() => void) | null = null

  function getPort(): number | null {
    return port
  }

  function getPid(): number | null {
    return backend?.pid ?? null
  }

  function markQuitting(): void {
    appIsQuitting = true
  }

  function clearRestartTimer(): void {
    if (restartTimer !== null) {
      clearTimeout(restartTimer)
      restartTimer = null
    }
  }

  function stop(): void {
    clearRestartTimer()
    startPromise = null
    stopWatching?.()
    stopWatching = null
    if (backend) {
      logMain('backend-runtime', 'Encerrando processo backend ativo')
      const child = backend
      backend = null
      killProcessTree(child)
    }
    port = null
  }

  function scheduleRestart(): void {
    if (appIsQuitting || restartTimer !== null) {
      return
    }

    const delayMs = Math.min(15_000, 1000 * 2 ** Math.min(restartAttempts, 4))
    restartAttempts += 1
    logMain('backend-runtime', 'Agendando reinício do backend', { delayMs, restartAttempts })
    restartTimer = setTimeout(() => {
      restartTimer = null
      void restart()
    }, delayMs)
  }

  async function restart(): Promise<void> {
    if (appIsQuitting || backend) {
      return
    }

    try {
      logMain('backend-runtime', 'Tentando reiniciar backend')
      const nextPort = await start()
      await options.onRestarted?.(nextPort)
    } catch (error) {
      logMain('backend-runtime', 'Falha no reinício do backend', error)
      options.onStdErr?.(`[Electron] Falha ao reiniciar backend Rust: ${String(error)}`)
      scheduleRestart()
    }
  }

  async function start(): Promise<number> {
    if (port && backend) {
      return port
    }

    if (startPromise) {
      return startPromise
    }

    const binaryPath = getRustBinaryPath()
    mkdirSync(dirname(options.dbPath), { recursive: true })
    if (!app.isPackaged) {
      await waitForBinary(binaryPath, options.startupTimeoutMs ?? 60_000)
    }
    startPromise = new Promise((resolve, reject) => {
      logMain('backend-runtime', 'Iniciando backend Rust', {
        binaryPath,
        dbPath: options.dbPath,
      })
      const child = spawnBackend(binaryPath, options.dbPath, options.createEnv(options.dbPath))
      backend = child

      let settled = false
      let stdoutBuffer = ''
      const startupTimeout = setTimeout(() => {
        if (settled) {
          return
        }
        settled = true
        reject(new Error(`Timeout: backend Rust não iniciou em ${(options.startupTimeoutMs ?? 15_000) / 1000} segundos`))
      }, options.startupTimeoutMs ?? 15_000)

      child.stdout?.on('data', (data: Buffer) => {
        stdoutBuffer += data.toString()
        const readyPort = parseRustReadyPort(stdoutBuffer)
        if (readyPort && !settled) {
          settled = true
          port = readyPort
          restartAttempts = 0
          clearRestartTimer()
          clearTimeout(startupTimeout)
          logMain('backend-runtime', 'Backend sinalizou prontidão', { port: readyPort })
          if (!app.isPackaged) {
            stopWatching?.()
            stopWatching = watchBinary(binaryPath, () => {
              if (appIsQuitting) return
              logMain('backend-runtime', 'Binário Rust recompilado, reiniciando')
              void forceRestart()
            })
          }
          resolve(readyPort)
        }
      })

      child.stderr?.on('data', (data: Buffer) => {
        logMain('backend-runtime', 'stderr do backend', data.toString().trim())
        options.onStdErr?.(data.toString().trim())
      })

      child.on('error', (error) => {
        clearTimeout(startupTimeout)
        startPromise = null
        logMain('backend-runtime', 'Processo backend emitiu erro', error)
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
        logMain('backend-runtime', 'Processo backend encerrou', { code, settled })
        if (!settled) {
          settled = true
          reject(new Error(`Backend Rust encerrou antes de sinalizar prontidão (código ${code})`))
          return
        }
        scheduleRestart()
      })
    })

    return startPromise.finally(() => {
      startPromise = null
    })
  }

  // Reinício forçado (a pedido, ex.: após instalar ffmpeg para reinjetar a env):
  // encerra o processo atual e sobe outro com o ambiente novo.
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

// Go sidecar para os 6 módulos migrados (migrations, models, config, captcha, health, history)
// Build: cd backend/go && go build -o ../../out/gdownloader-go .  (ou ../rust/target/debug/gdownloader-go)
// O Go compartilha o mesmo SQLite em WAL, então Rust+Go podem coexistir no mesmo arquivo.
export function createGoRuntime(options: BackendRuntimeOptions) {
  let backend: ChildProcess | null = null
  let port: number | null = null
  let startPromise: Promise<number> | null = null
  let appIsQuitting = false
  let stopWatching: (() => void) | null = null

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
    startPromise = null
    stopWatching?.()
    stopWatching = null
    if (backend) {
      logMain('go-runtime', 'Encerrando Go sidecar')
      const child = backend
      backend = null
      killProcessTree(child)
    }
    port = null
  }

  async function start(): Promise<number> {
    if (port && backend) return port
    if (startPromise) return startPromise
    const binaryPath = getGoBinaryPath()
    if (!app.isPackaged) {
      await waitForBinary(binaryPath, options.startupTimeoutMs ?? 60_000)
    } else if (!existsSync(binaryPath)) {
      throw new Error(`Binário Go não encontrado em ${binaryPath}`)
    }
    startPromise = new Promise((resolve, reject) => {
      logMain('go-runtime', 'Iniciando Go sidecar', { binaryPath, dbPath: options.dbPath })
      const child = spawnBackend(binaryPath, options.dbPath, options.createEnv(options.dbPath))
      backend = child
      let settled = false
      let stdoutBuffer = ''
      const startupTimeout = setTimeout(() => {
        if (!settled) {
          settled = true
          reject(new Error(`Timeout Go sidecar`))
        }
      }, options.startupTimeoutMs ?? 15000)
      child.stdout?.on('data', (data: Buffer) => {
        stdoutBuffer += data.toString()
        const readyPort = parseRustReadyPort(stdoutBuffer)
        if (readyPort && !settled) {
          settled = true
          port = readyPort
          clearTimeout(startupTimeout)
          logMain('go-runtime', 'Go sidecar pronto', { port: readyPort })
          if (!app.isPackaged) {
            stopWatching?.()
            stopWatching = watchBinary(binaryPath, () => {
              if (appIsQuitting) return
              logMain('go-runtime', 'Binário Go recompilado, reiniciando')
              void forceRestart()
            })
          }
          resolve(readyPort)
        }
      })
      child.stderr?.on('data', (data: Buffer) => {
        logMain('go-runtime', 'stderr Go', data.toString().trim())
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
          reject(new Error(`Go sidecar encerrou antes de pronto (código ${code})`))
          return
        }
        if (!appIsQuitting) {
          logMain('go-runtime', 'Go sidecar encerrou, não reinicia automático (Rust é primário)')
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
