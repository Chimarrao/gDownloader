import { describe, expect, it } from 'vitest'
import { assetNameForPlatform } from '../ytdlp-service'

describe('assetNameForPlatform', () => {
  it('retorna yt-dlp_macos para darwin arm64', () => {
    expect(assetNameForPlatform('darwin', 'arm64')).toBe('yt-dlp_macos')
  })

  it('retorna yt-dlp_macos para darwin x64', () => {
    expect(assetNameForPlatform('darwin', 'x64')).toBe('yt-dlp_macos')
  })

  it('retorna yt-dlp.exe para win32', () => {
    expect(assetNameForPlatform('win32', 'x64')).toBe('yt-dlp.exe')
  })

  it('retorna yt-dlp para linux x64', () => {
    expect(assetNameForPlatform('linux', 'x64')).toBe('yt-dlp')
  })

  it('retorna yt-dlp_linux_aarch64 para linux arm64', () => {
    expect(assetNameForPlatform('linux', 'arm64')).toBe('yt-dlp_linux_aarch64')
  })
})
