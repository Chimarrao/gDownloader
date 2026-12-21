#!/usr/bin/env node
// Baixa o yt-dlp e o ffmpeg que vão DENTRO do instalador (resources/bin/<os>-<arch>/).
// Na primeira execução o app copia essas versões para a pasta dele e depois as mantém atualizadas
// sozinho, então o usuário nunca precisa instalar nada (e o app funciona offline logo ao abrir).
//
// Uso:
//   node tools/fetch-binaries.mjs                 # só o sistema atual
//   node tools/fetch-binaries.mjs --mac --win     # os sistemas pedidos (como no electron-builder)
//   node tools/fetch-binaries.mjs --all
//
// As URLs são as mesmas que o app usa para baixar sozinho (src/main/ytdlp-service.ts e
// ffmpeg-service.ts): se mudar lá, mude aqui.

import { execFileSync } from 'node:child_process'
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readdirSync, renameSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const ROOT = resolve(dirname(fileURLToPath(import.meta.url)), '..')
const OUT = join(ROOT, 'resources', 'bin')

// os do electron-builder: mac | win | linux
const TARGETS = {
  mac: ['x64', 'arm64'],
  win: ['x64', 'arm64'],
  linux: ['x64', 'arm64'],
}

function currentTarget() {
  return { darwin: 'mac', win32: 'win', linux: 'linux' }[process.platform]
}

function ytdlpAsset(os, arch) {
  if (os === 'win') return 'yt-dlp.exe'
  if (os === 'mac') return 'yt-dlp_macos'
  return arch === 'arm64' ? 'yt-dlp_linux_aarch64' : 'yt-dlp'
}

function ffmpegSource(os, arch) {
  if (os === 'win') return { url: 'https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-win64-gpl.zip', kind: 'zip' }
  if (os === 'mac') return { url: 'https://evermeet.cx/ffmpeg/getrelease/ffmpeg/zip', kind: 'zip' }
  const slug = arch === 'arm64' ? 'linuxarm64' : 'linux64'
  return { url: `https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/ffmpeg-master-latest-${slug}-gpl.tar.xz`, kind: 'tarxz' }
}

async function download(url, dest) {
  const response = await fetch(url, { redirect: 'follow', headers: { 'User-Agent': 'gDownloader-build' } })
  if (!response.ok) throw new Error(`HTTP ${response.status} em ${url}`)
  writeFileSync(dest, Buffer.from(await response.arrayBuffer()))
}

function findFile(dir, name) {
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry)
    if (statSync(full).isDirectory()) {
      const nested = findFile(full, name)
      if (nested) return nested
    } else if (entry === name) {
      return full
    }
  }
  return null
}

async function fetchFor(os, arch, cache) {
  const dir = join(OUT, `${os}-${arch}`)
  mkdirSync(dir, { recursive: true })
  const exe = os === 'win' ? '.exe' : ''

  const ytdlpTarget = join(dir, `yt-dlp${exe}`)
  if (!existsSync(ytdlpTarget)) {
    const asset = ytdlpAsset(os, arch)
    if (!cache.has(asset)) {
      const tmp = join(cache.dir, asset)
      console.log(`  yt-dlp (${asset})`)
      await download(`https://github.com/yt-dlp/yt-dlp/releases/latest/download/${asset}`, tmp)
      cache.set(asset, tmp)
    }
    renameCopy(cache.get(asset), ytdlpTarget)
  }

  const ffmpegTarget = join(dir, `ffmpeg${exe}`)
  if (!existsSync(ffmpegTarget)) {
    const source = ffmpegSource(os, arch)
    if (!cache.has(source.url)) {
      const archive = join(cache.dir, source.kind === 'zip' ? `ffmpeg-${cache.size}.zip` : `ffmpeg-${cache.size}.tar.xz`)
      const extract = join(cache.dir, `extract-${cache.size}`)
      mkdirSync(extract, { recursive: true })
      console.log(`  ffmpeg (${source.url})`)
      await download(source.url, archive)
      if (source.kind === 'zip' && process.platform !== 'win32') execFileSync('unzip', ['-o', '-q', archive, '-d', extract])
      else execFileSync('tar', ['-xf', archive, '-C', extract])
      const found = findFile(extract, `ffmpeg${exe}`)
      if (!found) throw new Error(`ffmpeg não encontrado em ${source.url}`)
      cache.set(source.url, found)
    }
    renameCopy(cache.get(source.url), ffmpegTarget)
  }
  if (os !== 'win') {
    chmodSync(ytdlpTarget, 0o755)
    chmodSync(ffmpegTarget, 0o755)
  }
}

import { copyFileSync } from 'node:fs'
function renameCopy(from, to) {
  copyFileSync(from, to)
}

const args = process.argv.slice(2)
const wanted = args.includes('--all')
  ? Object.keys(TARGETS)
  : Object.keys(TARGETS).filter((os) => args.includes(`--${os}`))
const targets = wanted.length > 0 ? wanted : [currentTarget()]

const cache = new Map()
cache.dir = mkdtempSync(join(tmpdir(), 'gdl-bin-'))
try {
  for (const os of targets) {
    for (const arch of TARGETS[os]) {
      console.log(`${os}-${arch}`)
      await fetchFor(os, arch, cache)
    }
  }
  console.log(`pronto: ${OUT}`)
} finally {
  rmSync(cache.dir, { recursive: true, force: true })
}
