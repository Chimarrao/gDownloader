import { describe, expect, it } from 'vitest'

import { ENGINE_PROVIDERS, engineProvidersEnv } from '../engine-providers'

describe('engineProvidersEnv', () => {
  it('usa a lista do código quando a variável de ambiente não existe', () => {
    expect(engineProvidersEnv({})).toBe(ENGINE_PROVIDERS.join(','))
  })

  it('deixa a variável de ambiente vencer, para testar um host sem editar o código', () => {
    expect(engineProvidersEnv({ GDL_ENGINE_PROVIDERS: 'PixelDrain,Gofile' })).toBe('PixelDrain,Gofile')
  })

  it('aceita a variável vazia, que desliga o motor mesmo com a lista preenchida', () => {
    expect(engineProvidersEnv({ GDL_ENGINE_PROVIDERS: '' })).toBe('')
  })

  it('liga o Direct HTTP, o PixelDrain, o Gofile, o MediaFire, o Google Drive, o OneDrive, o pCloud, o Mega, o TeraBox, o YouTube e o Internet Archive o Drime, o MoonDL, o BRFiles, o Transfer.it, o Rapidgator, o 1Fichier, o Send.now, o AkiraBox, o Katfile e o BRUpload no motor Go', () => {
    expect(ENGINE_PROVIDERS).toEqual(['Direct HTTP', 'PixelDrain', 'Gofile', 'MediaFire', 'Google Drive', 'OneDrive', 'pCloud', 'Mega', 'Terabox', 'YouTube', 'Internet Archive', 'Drime', 'MoonDL', 'BRFiles', 'Transfer.it', 'Rapidgator', '1Fichier', 'Send.now', 'AkiraBox', 'Katfile', 'BRUpload'])
    expect(engineProvidersEnv({})).toBe('Direct HTTP,PixelDrain,Gofile,MediaFire,Google Drive,OneDrive,pCloud,Mega,Terabox,YouTube,Internet Archive,Drime,MoonDL,BRFiles,Transfer.it,Rapidgator,1Fichier,Send.now,AkiraBox,Katfile,BRUpload')
  })
})
