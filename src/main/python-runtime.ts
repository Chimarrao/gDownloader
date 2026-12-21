// Python gerenciado pelo app, usado pelos solvers de captcha (que são scripts Python).
//
// Em vez de exigir que o usuário instale Python, o app baixa um Python portátil
// (python-build-standalone, build "install_only") para a pasta dele e cria os ambientes
// virtuais (venv) a partir dele. Nunca usa o Python do sistema.

import { execFile } from 'node:child_process'
import { existsSync, mkdirSync, renameSync, rmSync, unlinkSync } from 'node:fs'
import { join } from 'node:path'

import { type DownloadProgress, httpsDownloadFile, httpsGetText } from './managed-tools'

const RELEASES_API = 'https://api.github.com/repos/astral-sh/python-build-standalone/releases/latest'
// 3.12 é a versão que o nodriver (usado pelos solvers) já provou funcionar.
const PYTHON_SERIES = '3.12'

/** Triplo do alvo no nome dos arquivos do python-build-standalone. */
export function pythonTriple(platform: string, arch: string): string | null {
  if (platform === 'darwin') return arch === 'arm64' ? 'aarch64-apple-darwin' : 'x86_64-apple-darwin'
  if (platform === 'win32') return arch === 'arm64' ? 'aarch64-pc-windows-msvc' : 'x86_64-pc-windows-msvc'
  if (platform === 'linux') return arch === 'arm64' ? 'aarch64-unknown-linux-gnu' : 'x86_64-unknown-linux-gnu'
  return null
}

/** Escolhe, entre os arquivos de uma release, o Python 3.12 "install_only" do alvo (o de maior patch). */
export function pickPythonAsset(
  assets: Array<{ name: string; browser_download_url: string }>,
  triple: string,
): { name: string; browser_download_url: string } | null {
  const pattern = new RegExp(`^cpython-${PYTHON_SERIES.replace('.', '\\.')}\\.(\\d+)\\+\\d+-${triple}-install_only\\.tar\\.gz$`)
  let best: { asset: { name: string; browser_download_url: string }; patch: number } | null = null
  for (const asset of assets) {
    const match = pattern.exec(asset.name)
    if (match && (!best || Number(match[1]) > best.patch)) best = { asset, patch: Number(match[1]) }
  }
  return best?.asset ?? null
}

function runtimeDir(userDataPath: string): string {
  return join(userDataPath, 'python')
}

/** Caminho do executável do Python gerenciado (existe ou não). */
export function managedPythonPath(userDataPath: string): string {
  const root = join(runtimeDir(userDataPath), 'python')
  return process.platform === 'win32' ? join(root, 'python.exe') : join(root, 'bin', 'python3')
}

function run(cmd: string, args: string[], timeoutMs = 300_000): Promise<string> {
  return new Promise((resolve, reject) => {
    execFile(cmd, args, { timeout: timeoutMs }, (error, stdout) => (error ? reject(error) : resolve(String(stdout))))
  })
}

async function works(python: string): Promise<boolean> {
  try {
    return (await run(python, ['--version'], 10_000)).includes('Python 3.')
  } catch {
    return false
  }
}

let ensuring: Promise<string> | null = null

/**
 * Garante o Python gerenciado: se não estiver na pasta do app, baixa e extrai. Devolve o caminho.
 * Chamadas simultâneas esperam a mesma instalação.
 */
export function ensureManagedPython(
  userDataPath: string,
  onProgress?: (progress: DownloadProgress) => void,
): Promise<string> {
  if (!ensuring) {
    ensuring = install(userDataPath, onProgress).finally(() => {
      ensuring = null
    })
  }
  return ensuring
}

async function install(userDataPath: string, onProgress?: (progress: DownloadProgress) => void): Promise<string> {
  const python = managedPythonPath(userDataPath)
  if (existsSync(python) && (await works(python))) return python

  const triple = pythonTriple(process.platform, process.arch)
  if (!triple) throw new Error(`Python gerenciado indisponível para ${process.platform}/${process.arch}`)
  const release = await httpsGetText(RELEASES_API)
  if (release.statusCode !== 200) throw new Error(`Não foi possível consultar o Python portátil (HTTP ${release.statusCode})`)
  const asset = pickPythonAsset(
    (JSON.parse(release.body) as { assets?: Array<{ name: string; browser_download_url: string }> }).assets ?? [],
    triple,
  )
  if (!asset) throw new Error(`Nenhum Python ${PYTHON_SERIES} portátil para ${triple}`)

  const dir = runtimeDir(userDataPath)
  const archive = join(dir, 'python.tar.gz')
  const extractDir = join(dir, 'extract')
  rmSync(extractDir, { recursive: true, force: true })
  mkdirSync(extractDir, { recursive: true })
  await httpsDownloadFile(asset.browser_download_url, archive, onProgress)
  // bsdtar (Windows 10+) e tar (macOS/Linux) leem .tar.gz sem dependências extras.
  await run('tar', ['-xzf', archive, '-C', extractDir])
  rmSync(join(dir, 'python'), { recursive: true, force: true })
  renameSync(join(extractDir, 'python'), join(dir, 'python'))
  rmSync(extractDir, { recursive: true, force: true })
  try {
    unlinkSync(archive)
  } catch {
    /* melhor esforço */
  }
  if (!(await works(python))) throw new Error('O Python portátil baixado não executou')
  return python
}
