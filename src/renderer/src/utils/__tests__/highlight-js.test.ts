import { describe, expect, it } from 'vitest'
import { highlightJs } from '../highlight-js'

describe('highlightJs', () => {
  it('escapa HTML e colore palavras-chave, textos, números e comentários', () => {
    const html = highlightJs(`const a = "<b>" // nota\nreturn 42`)
    expect(html).toContain('<span class="tok-keyword">const</span>')
    expect(html).toContain('<span class="tok-string">"&lt;b&gt;"</span>')
    expect(html).not.toContain('<b>')
    expect(html).toContain('<span class="tok-comment">// nota</span>')
    expect(html).toContain('<span class="tok-number">42</span>')
  })

  it('reconhece regex só onde faz sentido e divisão não vira regex', () => {
    expect(highlightJs(`link.match(/brupload\\.net\\/([a-z0-9]{12})/)`)).toContain('<span class="tok-regex">')
    expect(highlightJs(`const x = a / b / c`)).not.toContain('tok-regex')
  })

  it('destaca funções chamadas e as variáveis do app', () => {
    const html = highlightJs(`log(link); fetch(url)`)
    expect(html).toContain('<span class="tok-builtin">log</span>')
    expect(html).toContain('<span class="tok-builtin">link</span>')
    expect(highlightJs(`minhaFuncao(1)`)).toContain('<span class="tok-function">minhaFuncao</span>')
  })

  it('não perde nem repete texto', () => {
    const source = `function handle(link) {\n  return 'a' + /x\\/y/.source // fim\n}\n`
    const stripped = highlightJs(source).replace(/<[^>]+>/g, '').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&amp;/g, '&')
    expect(stripped).toBe(source)
  })
})
