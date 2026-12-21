import { execFile } from 'child_process'
import { chmodSync, existsSync, mkdirSync, readdirSync, renameSync, rmSync, statSync, unlinkSync } from 'fs'
import { join } from 'path'

import { ageInDays, httpsDownloadFile, seedFromBundled } from './managed-tools'

export interface FfmpegStatus {
  version: string | null
  // 'ready'      = o ffmpeg do app está instalado e funciona
  // 'downloading'= baixando/instalando
  // 'absent'     = ainda não instalado (o app instala sozinho)
  // 'error'      = falha ao baixar/instalar
  state: 'ready' | 'downloading' | 'absent' | 'error'
  source: 'managed' | 'none'
  path: string | null
  error?: string
}

export interface FfmpegProgressEvent {
  bytesDownloaded: number
  totalBytes: number
}

/** Fonte de download do build estático de ffmpeg para a plataforma atual. */
export function downloadSourceFor(
  platform: string,
  arch: string,
): { url: string; kind: 'zip' | 'tarxz' } {
  if (platform === 'win32') {
    return {
      url: 'https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip',
      kind: 'zip',
    }
  }
  if (platform === 'darwin') {
    // Zip contendo apenas o binário `ffmpeg` (x86_64; roda via Rosetta em Apple Silicon).
    return { url: 'https://evermeet.cx/ffmpeg/getrelease/ffmpeg/zip', kind: 'zip' }
  }
  const slug = arch === 'arm64' ? 'linuxarm64' : 'linux64'
  return {
    url: `https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-${slug}-gpl.tar.xz`,
    kind: 'tarxz',
  }
}

function managedDir(userDataPath: string): string {
  return join(userDataPath, 'ffmpeg')
}

function managedBinPath(userDataPath: string): string {
  const name = process.platform === 'win32' ? 'ffmpeg.exe' : 'ffmpeg'
  return join(managedDir(userDataPath), name)
}

function run(cmd: string, args: string[]): Promise<void> {
  return new Promise((resolve, reject) => {
    execFile(cmd, args, { timeout: 120_000 }, (err) => {
      if (err) reject(err)
      else resolve()
    })
  })
}

/** Roda `ffmpeg -version` e devolve a versão (ou null se não for um ffmpeg válido). */
export function probeFfmpegVersion(binPath: string): Promise<string | null> {
  return new Promise((resolve) => {
    execFile(binPath, ['-version'], { timeout: 10_000 }, (err, stdout) => {
      if (err) {
        resolve(null)
        return
      }
      // Primeira linha: "ffmpeg version 6.1.1 Copyright ..."
      const match = /ffmpeg version (\S+)/i.exec(stdout)
      resolve(match ? match[1] : stdout.trim().split('\n')[0] || null)
    })
  })
}

/** Procura recursivamente por um binário `ffmpeg`/`ffmpeg.exe` dentro de um diretório. */
function findFfmpegBinary(dir: string): string | null {
  const target = process.platform === 'win32' ? 'ffmpeg.exe' : 'ffmpeg'
  let entries: string[]
  try {
    entries = readdirSync(dir)
  } catch {
    return null
  }
  for (const entry of entries) {
    const full = join(dir, entry)
    let isDir = false
    try {
      isDir = statSync(full).isDirectory()
    } catch {
      continue
    }
    if (isDir) {
      const nested = findFfmpegBinary(full)
      if (nested) return nested
    } else if (entry === target) {
      return full
    }
  }
  return null
}

// eslint-disable-next-line @typescript-eslint/explicit-function-return-type
export function createFfmpegService(userDataPath: string, bundledDir: string | null = null) {
  let status: FfmpegStatus = { version: null, state: 'absent', source: 'none', path: null }
  let onProgressCallback: ((e: FfmpegProgressEvent) => void) | null = null
  let activeEnsurePromise: Promise<void> | null = null

  function getStatus(): FfmpegStatus {
    return { ...status }
  }

  function onProgress(cb: (e: FfmpegProgressEvent) => void): void {
    onProgressCallback = cb
  }

  // O ffmpeg usado é SEMPRE o do app (userData/ffmpeg): o do sistema é ignorado, e não existe
  // caminho personalizado. Ordem: já instalado → cópia que veio no instalador → baixa sozinho.
  // Uma cópia com mais de FRESH_DAYS dias é trocada por uma nova em segundo plano.
  const FRESH_DAYS = 45

  async function _doEnsureReady(): Promise<void> {
    const managed = managedBinPath(userDataPath)
    try {
      seedFromBundled(bundledDir, process.platform === 'win32' ? 'ffmpeg.exe' : 'ffmpeg', managed)
    } catch {
      // se a cópia embutida falhar, baixa normalmente
    }

    const version = existsSync(managed) ? await probeFfmpegVersion(managed) : null
    if (version) {
      status = { version, state: 'ready', source: 'managed', path: managed }
      // atualização silenciosa: o ffmpeg atual continua valendo enquanto baixa o novo
      if (ageInDays(managed) > FRESH_DAYS) void download(true)
      return
    }
    await download(false)
  }

  async function ensureReady(): Promise<void> {
    if (activeEnsurePromise) return activeEnsurePromise
    activeEnsurePromise = _doEnsureReady().finally(() => {
      activeEnsurePromise = null
    })
    return activeEnsurePromise
  }

  /** Baixa e instala o build gerenciado do ffmpeg para a plataforma atual. */
  async function download(keepWorking = false): Promise<FfmpegStatus> {
    const previous = status
    if (!keepWorking) status = { version: null, state: 'downloading', source: 'managed', path: null }
    const dir = managedDir(userDataPath)
    try {
      mkdirSync(dir, { recursive: true })
      const source = downloadSourceFor(process.platform, process.arch)
      const archivePath = join(dir, source.kind === 'zip' ? 'ffmpeg-dl.zip' : 'ffmpeg-dl.tar.xz')
      const extractDir = join(dir, 'extract')
      try { rmSync(extractDir, { recursive: true, force: true }) } catch { /* ok */ }
      mkdirSync(extractDir, { recursive: true })

      await httpsDownloadFile(source.url, archivePath, (e) => onProgressCallback?.(e))

      // Extrai usando ferramentas do sistema (unzip/tar), sem dependências extras.
      if (source.kind === 'zip') {
        if (process.platform === 'win32') {
          await run('tar', ['-xf', archivePath, '-C', extractDir]) // bsdtar do Windows lê zip
        } else {
          await run('unzip', ['-o', archivePath, '-d', extractDir])
        }
      } else {
        await run('tar', ['-xf', archivePath, '-C', extractDir])
      }

      const extracted = findFfmpegBinary(extractDir)
      if (!extracted) throw new Error('binário ffmpeg não encontrado no pacote baixado')

      const finalPath = managedBinPath(userDataPath)
      try { rmSync(finalPath, { force: true }) } catch { /* ok */ }
      renameSync(extracted, finalPath)
      if (process.platform !== 'win32') chmodSync(finalPath, 0o755)
      try { rmSync(extractDir, { recursive: true, force: true }) } catch { /* ok */ }
      try { unlinkSync(archivePath) } catch { /* ok */ }

      const version = await probeFfmpegVersion(finalPath)
      status = { version, state: 'ready', source: 'managed', path: finalPath }
    } catch (err) {
      // numa atualização silenciosa que falhou, o ffmpeg anterior continua valendo
      status = keepWorking ? previous : { version: null, state: 'error', source: 'managed', path: null, error: String(err) }
    }
    return getStatus()
  }

  /** Caminho do ffmpeg do app (sempre o gerenciado), passado ao yt-dlp com --ffmpeg-location. */
  function effectiveBinPath(): string {
    return managedBinPath(userDataPath)
  }

  return { getStatus, onProgress, ensureReady, download, effectiveBinPath }
}
