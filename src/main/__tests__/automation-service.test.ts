import { describe, expect, it } from 'vitest'
import {
  hostOfUrl,
  normalizeScriptResult,
  processCapturedLinks,
  runCaptureCommand,
  runCaptureScript,
  shellQuote,
} from '../automation-service'

describe('automation-service', () => {
  it('normaliza o retorno do script', () => {
    expect(normalizeScriptResult('https://a')).toEqual(['https://a'])
    expect(normalizeScriptResult(['https://a', '', 3, ' https://b '])).toEqual(['https://a', 'https://b'])
    expect(normalizeScriptResult(false)).toEqual([])
    expect(normalizeScriptResult(undefined)).toBeNull()
    expect(normalizeScriptResult(null)).toBeNull()
  })

  it('escapa aspas para o shell', () => {
    expect(shellQuote("a'b")).toBe(`'a'\\''b'`)
    expect(hostOfUrl('https://brupload.net/x')).toBe('brupload.net')
    expect(hostOfUrl('lixo')).toBe('')
  })

  it('script troca o link usando regex e as variáveis do sistema', async () => {
    const script = `
      function handle(link, ctx) {
        const m = link.match(/brupload\\.net\\/([a-z0-9]{12})/)
        if (!m) return null
        log('id', m[1], 'host', ctx.host, 'plataforma', env.PLATFORM)
        return 'https://dl.exemplo.com/' + m[1]
      }`
    const result = await runCaptureScript(script, 'https://brupload.net/abcdefghij12', '/tmp/saida')
    expect(result.error).toBeUndefined()
    expect(result.links).toEqual(['https://dl.exemplo.com/abcdefghij12'])
    expect(result.logs.join(' ')).toContain('abcdefghij12')
  })

  it('script pode devolver vários links, descartar ou ser assíncrono', async () => {
    const many = await runCaptureScript(`async function handle(link){ await sleep(5); return [link+'/1', link+'/2'] }`, 'https://x', '')
    expect(many.links).toEqual(['https://x/1', 'https://x/2'])
    const drop = await runCaptureScript(`function handle(){ return false }`, 'https://x', '')
    expect(drop.links).toEqual([])
    const keep = await runCaptureScript(`const x = 1`, 'https://x', '')
    expect(keep.links).toBeNull()
  })

  it('erro e tempo esgotado não travam: o link é mantido', async () => {
    const broken = await runCaptureScript(`function handle(){ throw new Error('quebrou') }`, 'https://x', '')
    expect(broken.error).toContain('quebrou')
    const slow = await runCaptureScript(`async function handle(){ await sleep(60000) }`, 'https://x', '', 300)
    expect(slow.error).toContain('interrompido')
    const blocked = await runCaptureScript(`function handle(){ require('node:net'); return 'x' }`, 'https://x', '')
    expect(blocked.error).toContain('não permitido')
  })

  it('comando recebe o link em {link} e GDL_LINK e pode devolver novos links', async () => {
    const result = await runCaptureCommand(`echo "https://novo.exemplo/$GDL_HOST" {link}`, 'https://a.com/x', '', true)
    expect(result.error).toBeUndefined()
    expect(result.links).toEqual(['https://novo.exemplo/a.com', 'https://a.com/x'])
    const kept = await runCaptureCommand('echo oi', 'https://a.com/x', '', false)
    expect(kept.links).toBeNull()
    const failed = await runCaptureCommand('exit 3', 'https://a.com/x', '', true)
    expect(failed.error).toContain('código 3')
  })

  it('processCapturedLinks mantém o link quando dá erro e remove duplicados', async () => {
    const out = await processCapturedLinks(
      ['https://a/1', 'https://a/2', 'https://b/1'],
      { captureAction: 'script', captureScript: `function handle(link){ if (link.includes('/2')) throw new Error('x'); return link.includes('a/1') ? ['https://z/1','https://z/1'] : null }` },
    )
    expect(out.links).toEqual(['https://z/1', 'https://a/2', 'https://b/1'])
    expect(out.messages).toHaveLength(1)
    expect(out.mapping).toEqual([
      ['https://a/1', ['https://z/1', 'https://z/1']],
      ['https://a/2', ['https://a/2']],
      ['https://b/1', ['https://b/1']],
    ])
    const none = await processCapturedLinks(['https://a'], { captureAction: 'none' })
    expect(none.links).toEqual(['https://a'])
  })
})
