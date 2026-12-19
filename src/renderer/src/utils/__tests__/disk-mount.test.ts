import { describe, expect, it } from 'vitest'

import { diskLabel, findMountFor, normalizePath, pickFocusMount, queuedBytesByMount } from '../disk-mount'

const mounts = ['/', '/Volumes/YUMI', '/Volumes/YUMI2', '/Volumes/Untitled']

describe('findMountFor', () => {
  it('usa o disco mais específico, não o raiz', () => {
    expect(findMountFor('/Volumes/YUMI/Família Soprano/ep1.mkv', mounts)).toBe('/Volumes/YUMI')
  })

  it('cai no disco raiz para pastas do sistema', () => {
    expect(findMountFor('/Users/lucas/Downloads/gDownloader', mounts)).toBe('/')
  })

  it('não confunde /Volumes/YUMI2 com /Volumes/YUMI (compara pasta inteira)', () => {
    expect(findMountFor('/Volumes/YUMI2/filme.mkv', mounts)).toBe('/Volumes/YUMI2')
  })

  it('aceita o ponto de montagem exato e barra final', () => {
    expect(findMountFor('/Volumes/YUMI/', mounts)).toBe('/Volumes/YUMI')
  })

  it('ignora diferença de acentos entre NFC e NFD (macOS)', () => {
    const nfd = '/Volumes/Untitled/Família'
    expect(findMountFor(nfd, mounts)).toBe('/Volumes/Untitled')
    expect(normalizePath(nfd)).toBe('/Volumes/Untitled/Família')
  })

  it('devolve null se nenhum disco contém o caminho', () => {
    expect(findMountFor('/Volumes/Outro/x', ['/Volumes/YUMI'])).toBeNull()
  })
})

describe('queuedBytesByMount', () => {
  it('soma por disco e ignora bytes negativos', () => {
    const totals = queuedBytesByMount(
      [
        { path: '/Volumes/YUMI/a', bytes: 100 },
        { path: '/Volumes/YUMI/b', bytes: 50 },
        { path: '/Users/x/Downloads', bytes: 30 },
        { path: '/Volumes/YUMI/c', bytes: -5 },
      ],
      mounts,
    )
    expect(totals.get('/Volumes/YUMI')).toBe(150)
    expect(totals.get('/')).toBe(30)
  })
})

describe('pickFocusMount', () => {
  it('mostra o disco com mais bytes na fila', () => {
    const queued = new Map([['/', 10], ['/Volumes/YUMI', 900]])
    expect(pickFocusMount(queued, mounts, '/')).toBe('/Volumes/YUMI')
  })

  it('sem fila, mostra o disco da pasta padrão', () => {
    expect(pickFocusMount(new Map(), mounts, '/Volumes/Untitled')).toBe('/Volumes/Untitled')
  })

  it('sem fila e sem pasta padrão conhecida, usa o primeiro disco', () => {
    expect(pickFocusMount(new Map(), mounts, null)).toBe('/')
  })

  it('devolve null se não há discos', () => {
    expect(pickFocusMount(new Map(), [], null)).toBeNull()
  })
})

describe('diskLabel', () => {
  it('troca o nome "/" por um rótulo legível', () => {
    expect(diskLabel({ name: '/', mount: '/' })).toBe('Disco do sistema')
    expect(diskLabel({ name: 'YUMI', mount: '/Volumes/YUMI' })).toBe('YUMI')
  })
})
