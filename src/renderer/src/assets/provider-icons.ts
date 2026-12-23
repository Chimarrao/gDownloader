import megaSvg from './provider-icons/mega.svg?raw'
import mediafireSvg from './provider-icons/mediafire.svg?raw'
import googledriveSvg from './provider-icons/googledrive.svg?raw'
import anonfilesSvg from './provider-icons/anonfiles.svg?raw'
import onedriveSvg from './provider-icons/onedrive.svg?raw'
import drimeSvg from './provider-icons/drime.svg?raw'
import rapidgatorSvg from './provider-icons/rapidgator.svg?raw'
import teraboxSvg from './provider-icons/terabox.svg?raw'
import akiraboxSvg from './provider-icons/akirabox.svg?raw'
import brfilesSvg from './provider-icons/brfiles.svg?raw'
import katfileSvg from './provider-icons/katfile.svg?raw'
import pixeldrainSvg from './provider-icons/pixeldrain.svg?raw'
import transferitSvg from './provider-icons/transferit.svg?raw'
import youtubeSvg from './provider-icons/youtube.svg?raw'
import bruploadSvg from './provider-icons/brupload.svg?raw'
import pcloudSvg from './provider-icons/pcloud.svg?raw'
import gofileSvg from './provider-icons/gofile.svg?raw'
import moondlSvg from './provider-icons/moondl.svg?raw'
import fichierSvg from './provider-icons/1fichier.svg?raw'
import sendnowLogo from './provider-icons/sendnow.png'
import internetArchiveSvg from './provider-icons/internetarchive.svg?raw'

export interface ProviderIcon {
  svg: string
  color: string
}

const ICONS: Record<string, ProviderIcon> = {
  mega: {
    color: '#e8352c',
    svg: megaSvg,
  },
  mediafire: {
    color: '#0261CB',
    svg: mediafireSvg,
  },
  fichier: {
    color: '#ef7c14',
    svg: fichierSvg,
  },
  sendnow: {
    color: '#d9ecff',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 167 167" fill="none"><image href="${sendnowLogo}" width="167" height="167" preserveAspectRatio="xMidYMid meet" /></svg>`,
  },
  internetarchive: {
    color: '#5d6472',
    svg: internetArchiveSvg,
  },
  drime: {
    color: '#2ec4b6',
    svg: drimeSvg,
  },
  rapidgator: {
    color: '#23a2dc',
    svg: rapidgatorSvg,
  },
  brupload: {
    color: '#f97316',
    svg: bruploadSvg,
  },
  torrent: {
    // Ímã em ferradura (vermelho + pontas prateadas) — leitura instantânea de
    // "magnet link" pra quem já usou qualquer cliente de torrent (uTorrent,
    // qBittorrent, Transmission etc. usam o mesmo símbolo pra essa categoria).
    // O ícone antigo (3 bolinhas + linhas) não comunicava nada por si só.
    color: '#8b5cf6',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 36 36" fill="none">
      <rect width="36" height="36" rx="8" fill="#8b5cf6"/>
      <path d="M11 7h5v11.5a2.5 2.5 0 0 0 5 0V7h5v11.5a7.5 7.5 0 0 1-15 0V7z" fill="#e8352c" stroke="#5b21b6" stroke-width="0.6"/>
      <rect x="11" y="7" width="5" height="4.2" rx="0.6" fill="#f1f5f9"/>
      <rect x="20" y="7" width="5" height="4.2" rx="0.6" fill="#f1f5f9"/>
    </svg>`,
  },
  googledrive: {
    color: '#4285F4',
    svg: googledriveSvg,
  },
  onedrive: {
    color: '#0a66d9',
    svg: onedriveSvg,
  },
  pcloud: {
    color: '#4FC3D9',
    svg: pcloudSvg,
  },
  terabox: {
    color: '#0ea5e9',
    svg: teraboxSvg,
  },
  anonfiles: {
    color: '#00d4ff',
    svg: anonfilesSvg,
  },
  pixeldrain: {
    color: '#ff7b00',
    svg: pixeldrainSvg,
  },
  gofile: {
    color: '#7b5cff',
    svg: gofileSvg,
  },
  transferit: {
    color: '#1D81FF',
    svg: transferitSvg,
  },
  youtube: {
    color: '#FF0000',
    svg: youtubeSvg,
  },
  brfiles: {
    color: '#22c55e',
    svg: brfilesSvg,
  },
  moondl: {
    color: '#64748b',
    svg: moondlSvg,
  },
  akirabox: {
    color: '#0f172a',
    svg: akiraboxSvg,
  },
  katfile: {
    color: '#2563eb',
    svg: katfileSvg,
  },
  default: {
    color: '#7c6fff',
    svg: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32" fill="none">
      <circle cx="16" cy="16" r="14" fill="#7c6fff" opacity="0.15"/>
      <path d="M16 9 L16 19 M12 16 L16 21 L20 16" stroke="#7c6fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/>
      <path d="M10 23 H22" stroke="#7c6fff" stroke-width="2" stroke-linecap="round"/>
    </svg>`
  }
}

function normalizeProviderKey(moduleId: string): string {
  const raw = moduleId.toLowerCase().replace(/[^a-z]/g, '')
  const aliases: Record<string, string> = {
    googledrive: 'googledrive',
    googledrivecom: 'googledrive',
    gdrive: 'googledrive',
    drivegooglecom: 'googledrive',
    onedrive: 'onedrive',
    pcloud: 'pcloud',
    terabox: 'terabox',
    rapidgator: 'rapidgator',
    brupload: 'brupload',
    brfiles: 'brfiles',
    moondl: 'moondl',
    akirabox: 'akirabox',
    katfile: 'katfile',
    mediafire: 'mediafire',
    mega: 'mega',
    pixeldrain: 'pixeldrain',
    gofile: 'gofile',
    transferit: 'transferit',
    transferitt: 'transferit',
    youtube: 'youtube',
    youtu: 'youtube',
    youtubemusic: 'youtube',
    drime: 'drime',
    fichier: 'fichier',
    sendnow: 'sendnow',
    internetarchive: 'internetarchive',
    archiveorg: 'internetarchive',
  }
  return aliases[raw] ?? raw
}

export function getProviderIcon(moduleId: string): ProviderIcon {
  const key = normalizeProviderKey(moduleId)
  return ICONS[key] ?? ICONS.default
}

// Existe um ícone de marca específico para este provedor? (false para Direct HTTP e
// desconhecidos, onde preferimos mostrar um ícone por formato de arquivo.)
export function hasProviderIcon(moduleId: string): boolean {
  return normalizeProviderKey(moduleId) in ICONS
}

export function getProviderColor(moduleId: string): string {
  return getProviderIcon(moduleId).color
}

export { ICONS, normalizeProviderKey }
