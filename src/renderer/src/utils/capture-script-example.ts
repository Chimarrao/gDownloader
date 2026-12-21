// Exemplo mostrado no editor da Automação (tela Configurações → Automação → "Ao capturar um link").
// Baseado no juba-get.py: transforma links do BRupload (arquivo ou pasta) em links diretos do
// JubaGet, que o app baixa bem mais rápido.
export const CAPTURE_SCRIPT_EXAMPLE = `// ═══════════════════════════════════════════════════════════════════════════════
//  Script de tratamento de link  ·  exemplo: BRupload → JubaGet (link direto, mais rápido)
// ═══════════════════════════════════════════════════════════════════════════════
//  O app chama handle(link, ctx) UMA VEZ para cada link capturado. O que a função devolver vira o
//  link usado no lugar dele:
//      "https://..."        → troca o link por este
//      ["https://...", ...] → troca por vários (ex.: uma pasta vira vários arquivos)
//      null / undefined     → mantém o link original
//      false                → descarta o link
//
//  VARIÁVEIS DISPONÍVEIS
//      link              a URL capturada
//      host              o domínio dela (ex.: "brupload.net")
//      ctx               { link, host, env } (os mesmos valores, passados à função)
//      env               variáveis do sistema:
//          env.OUTPUT_DIR   pasta de downloads configurada no app
//          env.HOME · env.USER · env.PLATFORM ("darwin" | "win32" | "linux") · env.ARCH · env.TMPDIR
//          env.PATH e as demais variáveis do seu terminal
//          env.LINK · env.HOST (iguais a link e host)
//
//  FUNÇÕES
//      log(...)              escreve na caixa "Saída" do teste
//      sleep(ms)             espera
//      fetch(url, opções)    requisição HTTP (igual ao fetch do navegador)
//      exec(cmd, [args])     roda um programa → { code, stdout, stderr }
//      require("node:https" | "node:fs" | "node:path" | "node:os" | "node:crypto" | "node:tls" ...)
//
//  REGEX: use normalmente, ex.: link.match(/brupload\\.net\\/([a-z0-9]{12})/)
//
//  ⚠ O script roda no SEU computador, com as SUAS permissões. Use só código em que você confia.
//  Limite: 60 s por link. Se der erro, o link original é mantido.
// ═══════════════════════════════════════════════════════════════════════════════

const https = require('node:https')
const tls = require('node:tls')

const API = 'https://jubaget.com/api/generate_no_account'
const BRUPLOAD = /^https?:\\/\\/(?:www\\.)?brupload\\.net\\//
// Links de arquivo dentro de uma pasta: brupload.net/<id de 12 letras/números>
const FILE_LINK = /https?:\\/\\/(?:www\\.)?brupload\\.net\\/[a-z0-9]{12}(?![a-z0-9.])/g
// O link de download direto aparece na página de "ads" do JubaGet:
const DIRECT_LINK = /https?:\\/\\/dl\\d*\\.jubaget\\.com\\/download\\/[^\\s"'<>\\\\]+/

// O brupload.net só negocia TLS 1.2 e não envia o certificado intermediário (Let's Encrypt YR1,
// válido até 2028-09-02). Por isso as páginas DELE são lidas com este certificado a mais.
const LE_YR1_PEM = \`-----BEGIN CERTIFICATE-----
MIIE2zCCAsOgAwIBAgIRAKICU/FfJpHAXcHOE7m8yk4wDQYJKoZIhvcNAQELBQAw
LjELMAkGA1UEBhMCVVMxDTALBgNVBAoTBElTUkcxEDAOBgNVBAMTB1Jvb3QgWVIw
HhcNMjUwOTAzMDAwMDAwWhcNMjgwOTAyMjM1OTU5WjAzMQswCQYDVQQGEwJVUzEW
MBQGA1UEChMNTGV0J3MgRW5jcnlwdDEMMAoGA1UEAxMDWVIxMIIBIjANBgkqhkiG
9w0BAQEFAAOCAQ8AMIIBCgKCAQEAoVi8X2xCYgMXvJxNPKp/oF13UMgmPABB07VC
LNDtoXmt9luEZNJSBV10VyT1Pz6LD8Zq1d2gc43WNl1AdRrj4sEnazbOiz0nPpmG
Bp2hui49oZtDIY6wdKeZAi5BbNU20CH6RSBBMLSQ9cXrH8dxdv4PAJ45ssGML68U
SE3BsjC2a6cAN9L5CgXVIQi5tfNiTPoFZZ3S0OlXqLmmtdV95udWAb5b6e/F49Di
CsH0Y00Ag72BVIb1hzynmKe+X0mERBTtsb3BwmpV9ipeBjMLoR/D9cHxHQCWoi5l
TmXwY015J5rGelz1nZjJuxc2kioaX29XJBnhMkP531rSdG5uMwIDAQABo4HuMIHr
MA4GA1UdDwEB/wQEAwIBhjATBgNVHSUEDDAKBggrBgEFBQcDATASBgNVHRMBAf8E
CDAGAQH/AgEAMB0GA1UdDgQWBBQfLzW+RhSCzUCxrnksVXj699Ro+zAfBgNVHSME
GDAWgBTe51tg0CJtQCh9Pw0B/qS1UrRRlDAyBggrBgEFBQcBAQQmMCQwIgYIKwYB
BQUHMAKGFmh0dHA6Ly95ci5pLmxlbmNyLm9yZy8wEwYDVR0gBAwwCjAIBgZngQwB
AgEwJwYDVR0fBCAwHjAcoBqgGIYWaHR0cDovL3lyLmMubGVuY3Iub3JnLzANBgkq
hkiG9w0BAQsFAAOCAgEA0+zvMq3kHig1ddTmmm+RibTr9/RpX7k4buanMMRqbV/y
IvP82zAHN3mvaw+cASuVsdpd0ikjhr4hnhJQLQOzOp2ccKrsdGOAgo0vddeISFAq
EWEV4lmUM3vFF796up+bSgmJ1u6RupDCMxDgF8M3eLvGuj6L0lu3zkQ0KuQLnKxL
tB0oQqn1Idg5CuuGpMvQzk29Pa3D/qHurc0EIM9SxukQuJqq63lxsYyRQFU8yMBO
hq1w5LbfaWNRrz1uklOfI/pYkAb2E2MTZrAMQkBIE2S8Jt1F8gRc96o/xOsrgvSk
a84AisX6xq1lz1Z7jGvrnXc4TMcjxZTjiTaihcYI1JIXZiLtEMSCa5l3cu8YWd6z
dLRQlqRdclVjuQfNHawRJ6GWlkK0QJosivTKwdBw3KxEtzGo8yMHERbsy57gP1UX
HOMcmZYQC0gtyR3SxfenIM/MxC3Ia2Ypab/kQ/CTnlIn2KQ5JUC6NYrGCbhFN9bp
5lKJStEwCUnLpntcrXk5XVDCNv/5RyWpRThkGOV7GetKkQ0qAY8hCzWK6oqnAhDZ
cjlYVdWfqOw3DIOX6EDNBgAqHarRVxyF9QZdOaXSyPJ0ueD2BYJEBgaCGQ8rAaU/
Qc123V5LTXDZW4CcsPBDyhy4v+c8hClAyw/IkJlfBqxB9D+/wvIMHgECZ4ptP6o=
-----END CERTIFICATE-----\`

// GET em páginas do brupload.net aceitando o intermediário acima.
function getBrupload(url) {
  return new Promise((resolve, reject) => {
    const request = https.get(url, { ca: [...tls.rootCertificates, LE_YR1_PEM], timeout: 20000 }, (res) => {
      let body = ''
      res.on('data', (chunk) => { body += chunk })
      res.on('end', () => resolve(body))
    })
    request.on('error', reject)
    request.on('timeout', () => request.destroy(new Error('tempo esgotado em ' + url)))
  })
}

// Pasta de usuário (brupload.net/users/...): devolve os links dos arquivos, sem repetir.
async function listFolder(folderUrl) {
  const html = await getBrupload(folderUrl)
  return [...new Set(html.match(FILE_LINK) ?? [])]
}

// Link de um arquivo do BRupload → link direto dl*.jubaget.com (ou null se não achar).
async function toDirect(fileUrl) {
  const api = await fetch(API, { method: 'POST', body: new URLSearchParams({ url: fileUrl }) })
  const data = await api.json()
  if (data.error) { log('JubaGet recusou', fileUrl, JSON.stringify(data)); return null }

  const b64 = (value) => Buffer.from(String(value)).toString('base64')
  const adsUrl = \`https://jubaget.com/ads/\${b64(data.log_id)}/\${b64(data.filesize)}\`
  const page = await (await fetch(adsUrl, { redirect: 'follow' })).text()
  const direct = page.match(DIRECT_LINK)?.[0]
  if (!direct) log('link direto não encontrado para', fileUrl)
  return direct ?? null
}

async function handle(link, ctx) {
  if (!BRUPLOAD.test(link)) return null // outros sites: não mexe

  const files = link.includes('/users/') ? await listFolder(link) : [link]
  log(\`\${files.length} arquivo(s) em \${ctx.host}\`)

  const direct = []
  for (const file of files) {
    const url = await toDirect(file)
    if (url) direct.push(url)
  }
  return direct.length > 0 ? direct : null
}
`

// Esqueleto mínimo para começar do zero.
export const CAPTURE_SCRIPT_BLANK = `// Chamado uma vez para cada link capturado. Devolva o link novo, uma lista, null (manter) ou false (descartar).
// Variáveis: link, host, env (env.OUTPUT_DIR, env.HOME, env.PLATFORM...). Funções: log, sleep, fetch, exec, require.
async function handle(link, ctx) {
  // exemplo com regex: pega o id de 12 caracteres de um link do BRupload
  const id = link.match(/brupload\\.net\\/([a-z0-9]{12})/)?.[1]
  if (!id) return null
  log('id do arquivo:', id)
  return link
}
`
