import { describe, expect, it } from 'vitest'
import { pickPythonAsset, pythonTriple } from '../python-runtime'

describe('python-runtime', () => {
  it('monta o triplo do alvo', () => {
    expect(pythonTriple('darwin', 'x64')).toBe('x86_64-apple-darwin')
    expect(pythonTriple('darwin', 'arm64')).toBe('aarch64-apple-darwin')
    expect(pythonTriple('win32', 'x64')).toBe('x86_64-pc-windows-msvc')
    expect(pythonTriple('linux', 'arm64')).toBe('aarch64-unknown-linux-gnu')
    expect(pythonTriple('freebsd', 'x64')).toBeNull()
  })

  it('escolhe o Python 3.12 install_only de maior patch do alvo', () => {
    const assets = [
      { name: 'cpython-3.12.9+20250101-x86_64-apple-darwin-install_only.tar.gz', browser_download_url: 'a' },
      { name: 'cpython-3.12.16+20261215-x86_64-apple-darwin-install_only.tar.gz', browser_download_url: 'b' },
      { name: 'cpython-3.12.16+20261215-x86_64-apple-darwin-install_only_stripped.tar.gz', browser_download_url: 'c' },
      { name: 'cpython-3.13.1+20261215-x86_64-apple-darwin-install_only.tar.gz', browser_download_url: 'd' },
      { name: 'cpython-3.12.16+20261215-aarch64-apple-darwin-install_only.tar.gz', browser_download_url: 'e' },
    ]
    expect(pickPythonAsset(assets, 'x86_64-apple-darwin')?.browser_download_url).toBe('b')
    expect(pickPythonAsset(assets, 'x86_64-pc-windows-msvc')).toBeNull()
  })
})
