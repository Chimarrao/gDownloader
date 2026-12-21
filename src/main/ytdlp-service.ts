import { execFile } from 'child_process'
import { chmodSync, existsSync, mkdirSync, renameSync } from 'fs'
import { join } from 'path'

import { httpsDownloadFile, httpsGetText, seedFromBundled } from './managed-tools'

export interface YtdlpStatus {
  version: string | null
  updateAvailable: boolean
  state: 'ready' | 'downloading' | 'error'
  error?: string
}

export interface YtdlpProgressEvent {
  bytesDownloaded: number
  totalBytes: number
}

export function assetNameForPlatform(platform: string, arch: string): string {
  if (platform === 'win32') return 'yt-dlp.exe'
  if (platform === 'darwin') return 'yt-dlp_macos'
  if (arch === 'arm64') return 'yt-dlp_linux_aarch64'
  return 'yt-dlp'
}

function managedDir(userDataPath: string): string {
  return join(userDataPath, 'ytdlp')
}

function managedBinPath(userDataPath: string): string {
  const name = process.platform === 'win32' ? 'yt-dlp.exe' : 'yt-dlp'
  return join(managedDir(userDataPath), name)
}

function getLocalVersion(binPath: string): Promise<string | null> {
  return new Promise((resolve) => {
    execFile(binPath, ['--version'], { timeout: 10_000 }, (err, stdout) => {
      if (err) {
        resolve(null)
        return
      }
      resolve(stdout.trim() || null)
    })
  })
}

// eslint-disable-next-line @typescript-eslint/explicit-function-return-type
export function createYtdlpService(userDataPath: string, bundledDir: string | null = null) {
  let status: YtdlpStatus = { version: null, updateAvailable: false, state: 'downloading' }
  let cachedLatest: { version: string; fetchedAt: number } | null = null
  let onProgressCallback: ((e: YtdlpProgressEvent) => void) | null = null
  let activeEnsurePromise: Promise<void> | null = null

  function getStatus(): YtdlpStatus {
    return { ...status }
  }

  function onProgress(cb: (e: YtdlpProgressEvent) => void): void {
    onProgressCallback = cb
  }

  async function fetchLatestVersion(): Promise<string | null> {
    const now = Date.now()
    if (cachedLatest && now - cachedLatest.fetchedAt < 6 * 60 * 60 * 1000) {
      return cachedLatest.version
    }
    try {
      const resp = await httpsGetText(
        'https://api.github.com/repos/yt-dlp/yt-dlp/releases/latest',
      )
      if (resp.statusCode !== 200) return null
      const data = JSON.parse(resp.body) as { tag_name?: string }
      const version = data.tag_name?.trim() ?? null
      if (version) cachedLatest = { version, fetchedAt: now }
      return version
    } catch {
      return null
    }
  }

  async function downloadBin(version: string): Promise<void> {
    const asset = assetNameForPlatform(process.platform, process.arch)
    const url = `https://github.com/yt-dlp/yt-dlp/releases/download/${encodeURIComponent(version)}/${asset}`
    const dir = managedDir(userDataPath)
    mkdirSync(dir, { recursive: true })
    const tmpPath = join(dir, 'yt-dlp.tmp')
    await httpsDownloadFile(url, tmpPath, (e) => onProgressCallback?.(e))
    if (process.platform !== 'win32') chmodSync(tmpPath, 0o755)
    renameSync(tmpPath, managedBinPath(userDataPath))
  }

  // O app usa SÓ o yt-dlp dele (pasta userData/ytdlp), nunca o do sistema nem um caminho escolhido
  // pelo usuário. Ordem: já instalado → cópia que veio no instalador → baixa do GitHub. Depois,
  // a cada abertura, confere se há versão nova e atualiza.
  async function install(): Promise<void> {
    const latest = await fetchLatestVersion()
    if (!latest) throw new Error('Não foi possível obter a versão mais recente do GitHub')
    await downloadBin(latest)
    status = { version: latest, updateAvailable: false, state: 'ready' }
  }

  async function _doEnsureReady(): Promise<void> {
    const managed = managedBinPath(userDataPath)
    const fileName = process.platform === 'win32' ? 'yt-dlp.exe' : 'yt-dlp'
    try {
      seedFromBundled(bundledDir, fileName, managed)
    } catch {
      // se a cópia embutida falhar, baixa normalmente
    }

    let localVersion = existsSync(managed) ? await getLocalVersion(managed) : null
    if (!localVersion) {
      status = { version: null, updateAvailable: false, state: 'downloading' }
      try {
        await install()
      } catch (err) {
        status = { version: null, updateAvailable: false, state: 'error', error: String(err) }
      }
      return
    }

    status = { version: localVersion, updateAvailable: false, state: 'ready' }
    const latest = await fetchLatestVersion()
    if (!latest || latest === localVersion) return

    status = { ...status, updateAvailable: true }
    try {
      await downloadBin(latest)
      localVersion = latest
      status = { version: latest, updateAvailable: false, state: 'ready' }
    } catch {
      // mantém a versão atual; tenta de novo na próxima abertura
    }
  }

  async function ensureReady(): Promise<void> {
    if (activeEnsurePromise) return activeEnsurePromise
    activeEnsurePromise = _doEnsureReady().finally(() => {
      activeEnsurePromise = null
    })
    return activeEnsurePromise
  }

  /** Caminho do yt-dlp do app (sempre o gerenciado, mesmo antes de terminar de baixar). */
  function effectiveBinPath(): string {
    return managedBinPath(userDataPath)
  }

  return { getStatus, onProgress, ensureReady, effectiveBinPath }
}
