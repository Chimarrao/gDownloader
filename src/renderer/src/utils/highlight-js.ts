// Colorização simples de JavaScript para o editor de scripts da Automação (sem dependências).
// Devolve HTML já escapado, com <span class="tok-..."> em cada pedaço colorido. Não é um parser
// completo: cobre comentários, textos, regex, números, palavras-chave e chamadas de função, que é
// o que importa para ler um script curto.

const KEYWORDS = new Set([
  'async', 'await', 'break', 'case', 'catch', 'class', 'const', 'continue', 'default', 'delete', 'do',
  'else', 'export', 'extends', 'finally', 'for', 'function', 'if', 'import', 'in', 'instanceof', 'let',
  'new', 'of', 'return', 'switch', 'throw', 'try', 'typeof', 'var', 'void', 'while', 'yield',
])
const LITERALS = new Set(['true', 'false', 'null', 'undefined', 'NaN', 'Infinity'])
// Nomes que o app entrega ao script (link, host, env, log, exec, fetch, sleep, require).
const APP_GLOBALS = new Set(['link', 'host', 'env', 'log', 'exec', 'fetch', 'sleep', 'require', 'ctx'])

const TOKEN =
  /(\/\/[^\n]*|\/\*[\s\S]*?(?:\*\/|$))|("(?:\\.|[^"\\\n])*"?|'(?:\\.|[^'\\\n])*'?|`(?:\\[\s\S]|[^`\\])*`?)|(\b\d[\d_]*\.?\d*(?:e[+-]?\d+)?\b)|([A-Za-z_$][\w$]*)|(\/(?:\\.|\[(?:\\.|[^\]\\\n])*\]|[^/\\\n[])+\/[a-z]*)/g

export function escapeHtml(text: string): string {
  return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}

// Uma "/" começa uma regex (e não uma divisão) quando vem depois de um destes sinais ou palavras.
function regexAllowedAfter(before: string): boolean {
  const trimmed = before.replace(/\s+$/, '')
  if (trimmed === '') return true
  if (/[(,=:[!&|?{};+\-*%<>~^]$/.test(trimmed)) return true
  return /\b(?:return|typeof|case|of|in|delete|void|throw|new)$/.test(trimmed)
}

export function highlightJs(source: string): string {
  let html = ''
  let last = 0
  TOKEN.lastIndex = 0
  for (let match = TOKEN.exec(source); match; match = TOKEN.exec(source)) {
    const [text, comment, str, num, word, regex] = match
    let kind = ''
    if (comment) kind = 'comment'
    else if (str) kind = 'string'
    else if (num) kind = 'number'
    else if (regex) {
      // Parece regex mas veio depois de um valor (ex.: "a / b / c"): trata como texto comum.
      if (!regexAllowedAfter(source.slice(0, match.index))) {
        TOKEN.lastIndex = match.index + 1
        html += escapeHtml(source.slice(last, match.index + 1))
        last = match.index + 1
        continue
      }
      kind = 'regex'
    } else if (word) {
      if (KEYWORDS.has(word)) kind = 'keyword'
      else if (LITERALS.has(word)) kind = 'literal'
      else if (APP_GLOBALS.has(word)) kind = 'builtin'
      else if (source[match.index + text.length] === '(') kind = 'function'
    }
    html += escapeHtml(source.slice(last, match.index))
    html += kind ? `<span class="tok-${kind}">${escapeHtml(text)}</span>` : escapeHtml(text)
    last = match.index + text.length
  }
  return html + escapeHtml(source.slice(last))
}
