// Ferramentas gerenciadas pelo app (yt-dlp, ffmpeg, Python dos solvers de captcha).
//
// Regra do app: ele usa SÓ as cópias dele, numa pasta própria (userData), e ignora o que existir
// instalado no sistema. O usuário não precisa instalar nem configurar nada:
//   1) a cópia que vem junto do instalador (resources/bin) é copiada na primeira execução;
//   2) se não houver, o app baixa sozinho;
//   3) depois mantém atualizada (yt-dlp a cada abertura; os demais por idade).
// Este arquivo tem as peças comuns: HTTP com redirecionamento, cópia da versão embutida e a idade
// de um arquivo.

import { chmodSync, copyFileSync, createWriteStream, existsSync, mkdirSync, statSync, unlinkSync } from 'node:fs'
import * as https from 'node:https'
import { dirname, join } from 'node:path'

export interface DownloadProgress {
  bytesDownloaded: number
  totalBytes: number
}

const REDIRECTS = new Set([301, 302, 303, 307, 308])

/** GET que segue redirecionamentos e devolve o corpo como texto. */
export function httpsGetText(url: string, redirectsLeft = 5): Promise<{ statusCode: number; body: string }> {
  return new Promise((resolve, reject) => {
    https
      .get(url, { headers: { 'User-Agent': 'gDownloader' } }, (res) => {
        const location = res.headers.location
        if (REDIRECTS.has(res.statusCode ?? 0) && location && redirectsLeft > 0) {
          res.resume()
          resolve(httpsGetText(new URL(location, url).toString(), redirectsLeft - 1))
          return
        }
        let body = ''
        res.on('data', (chunk: Buffer) => {
          body += chunk.toString()
        })
        res.on('end', () => resolve({ statusCode: res.statusCode ?? 0, body }))
        res.on('error', reject)
      })
      .on('error', reject)
  })
}

/** Baixa `url` para `destPath` seguindo redirecionamentos; avisa o progresso. */
export function httpsDownloadFile(
  url: string,
  destPath: string,
  onProgress?: (progress: DownloadProgress) => void,
  redirectsLeft = 5,
): Promise<void> {
  return new Promise((resolve, reject) => {
    https
      .get(url, { headers: { 'User-Agent': 'gDownloader' } }, (res) => {
        const location = res.headers.location
        if (REDIRECTS.has(res.statusCode ?? 0) && location && redirectsLeft > 0) {
          res.resume()
          resolve(httpsDownloadFile(new URL(location, url).toString(), destPath, onProgress, redirectsLeft - 1))
          return
        }
        if ((res.statusCode ?? 0) < 200 || (res.statusCode ?? 0) >= 300) {
          res.resume()
          reject(new Error(`HTTP ${res.statusCode ?? 'desconhecido'} ao baixar ${url}`))
          return
        }
        mkdirSync(dirname(destPath), { recursive: true })
        const total = Number(res.headers['content-length'] ?? 0)
        let received = 0
        const file = createWriteStream(destPath)
        res.on('data', (chunk: Buffer) => {
          received += chunk.length
          onProgress?.({ bytesDownloaded: received, totalBytes: total })
        })
        res.pipe(file)
        file.on('finish', () => file.close(() => resolve()))
        file.on('error', (error) => {
          file.close()
          try {
            unlinkSync(destPath)
          } catch {
            /* melhor esforço */
          }
          reject(error)
        })
        res.on('error', reject)
      })
      .on('error', reject)
  })
}

/**
 * Copia a versão que veio no instalador (pasta resources/bin) para a pasta gerenciada, se existir.
 * Devolve true se copiou. Não sobrescreve nada que já esteja lá.
 */
export function seedFromBundled(bundledDir: string | null, fileName: string, managedPath: string): boolean {
  if (!bundledDir || existsSync(managedPath)) return false
  const source = join(bundledDir, fileName)
  if (!existsSync(source)) return false
  mkdirSync(dirname(managedPath), { recursive: true })
  copyFileSync(source, managedPath)
  if (process.platform !== 'win32') chmodSync(managedPath, 0o755)
  return true
}

/** Há quantos dias o arquivo foi modificado pela última vez (Infinity se não existir). */
export function ageInDays(path: string): number {
  try {
    return (Date.now() - statSync(path).mtimeMs) / 86_400_000
  } catch {
    return Infinity
  }
}
