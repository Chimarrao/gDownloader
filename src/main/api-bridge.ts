import { randomBytes, timingSafeEqual } from 'crypto'
import { existsSync, readFileSync, writeFileSync } from 'fs'
import { createServer, request as httpRequest, type IncomingMessage, type Server } from 'http'
import { join } from 'path'

import { logMain } from './debug-log'

/**
 * Ponte de API para agentes externos (ex.: Claude) quando o app roda na GUI.
 *
 * O backend Rust da GUI escuta só em 127.0.0.1 numa porta aleatória e sem token,
 * então nada fora do Electron consegue usá-lo. Esta ponte abre uma porta fixa
 * (padrão 9788) protegida por token e repassa as requisições para o backend.
 * Também registra os IDs de downloads criados por ela (POST /downloads), para a
 * interface poder destacar o que veio do Claude/API. Quem chama informa o "via"
 * (?via=claude | grok | chatgpt… ou header X-Via) e a lista mostra só uma tag com esse nome.
 *
 * Variáveis de ambiente (opcionais):
 *   GDL_API_HOST (padrão 0.0.0.0)  GDL_API_PORT (padrão 9788)  GDL_API_DISABLE=1 desliga
 *
 * Descoberta para scripts: <pasta do banco>/api-bridge.json  { host, port, token }
 */

export interface ApiBridgeOptions {
  dataDir: string
  getBackendPort: () => number | null
  onIdsChanged?: (ids: Record<string, string>) => void
}

export interface ApiBridgeInfo {
  port: number
  token: string
  host: string
}

function safeEqual(a: string, b: string): boolean {
  const ba = Buffer.from(a)
  const bb = Buffer.from(b)
  return ba.length === bb.length && timingSafeEqual(ba, bb)
}

// eslint-disable-next-line @typescript-eslint/explicit-function-return-type
export function createApiBridge(options: ApiBridgeOptions) {
  const infoPath = join(options.dataDir, 'api-bridge.json')
  const idsPath = join(options.dataDir, 'api-downloads.json')
  let server: Server | null = null
  let info: ApiBridgeInfo | null = null
  const ids = new Map<string, string>() // id do download -> "via" (claude, grok, ...)

  try {
    if (existsSync(idsPath)) {
      const parsed = JSON.parse(readFileSync(idsPath, 'utf8')) as unknown
      if (Array.isArray(parsed)) {
        for (const id of parsed) if (typeof id === 'string') ids.set(id, 'claude')
      } else if (parsed && typeof parsed === 'object') {
        for (const [id, via] of Object.entries(parsed as Record<string, string>)) ids.set(id, String(via))
      }
    }
  } catch {
    /* arquivo corrompido: recomeça vazio */
  }

  function persistIds(): void {
    try {
      writeFileSync(idsPath, JSON.stringify(Object.fromEntries(ids)))
    } catch {
      /* best effort */
    }
    options.onIdsChanged?.(Object.fromEntries(ids))
  }

  function loadOrCreateToken(): string {
    try {
      if (existsSync(infoPath)) {
        const prev = JSON.parse(readFileSync(infoPath, 'utf8')) as { token?: string }
        if (prev.token && prev.token.length >= 32) return prev.token
      }
    } catch {
      /* gera um novo */
    }
    return randomBytes(24).toString('hex')
  }

  function authorized(req: IncomingMessage, token: string): boolean {
    if (req.method === 'OPTIONS') return true
    const header = req.headers.authorization ?? ''
    const bearer = header.startsWith('Bearer ') ? header.slice(7) : header
    if (bearer && safeEqual(bearer, token)) return true
    const query = (req.url ?? '').split('?')[1] ?? ''
    return query.split('&').some((kv) => kv.startsWith('token=') && safeEqual(kv.slice(6), token))
  }

  function stripToken(url: string): string {
    const [path, query] = url.split('?')
    if (!query) return url
    const kept = query.split('&').filter((kv) => !kv.startsWith('token=') && !kv.startsWith('via='))
    return kept.length ? `${path}?${kept.join('&')}` : path
  }

  async function start(): Promise<ApiBridgeInfo | null> {
    if (process.env.GDL_API_DISABLE === '1' || server) return info
    const token = loadOrCreateToken()
    const host = process.env.GDL_API_HOST || '0.0.0.0'
    const port = Number.parseInt(process.env.GDL_API_PORT ?? '9788', 10) || 9788

    server = createServer((req, res) => {
      if (!authorized(req, token)) {
        res.writeHead(401, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify({ error: 'unauthorized' }))
        return
      }
      const backendPort = options.getBackendPort()
      if (!backendPort) {
        res.writeHead(503, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify({ error: 'backend indisponível' }))
        return
      }
      const url = stripToken(req.url ?? '/')
      const viaRaw =
        (req.url ?? '').split('?')[1]?.split('&').find((kv) => kv.startsWith('via='))?.slice(4) ??
        String(req.headers['x-via'] ?? '')
      const via = decodeURIComponent(viaRaw).toLowerCase().replace(/[^a-z0-9._-]/g, '').slice(0, 20) || 'api'
      const isCreate = req.method === 'POST' && url.split('?')[0] === '/downloads'
      const headers = { ...req.headers }
      delete headers.authorization
      delete headers['x-via']
      delete headers.host
      const upstream = httpRequest(
        { host: '127.0.0.1', port: backendPort, method: req.method, path: url, headers },
        (up) => {
          res.writeHead(up.statusCode ?? 502, up.headers)
          if (!isCreate) {
            up.pipe(res)
            return
          }
          const chunks: Buffer[] = []
          up.on('data', (c: Buffer) => {
            chunks.push(c)
            res.write(c)
          })
          up.on('end', () => {
            res.end()
            if ((up.statusCode ?? 500) >= 200 && (up.statusCode ?? 500) < 300) {
              try {
                const body = JSON.parse(Buffer.concat(chunks).toString('utf8')) as { id?: string }
                if (body.id && !ids.has(body.id)) {
                  ids.set(body.id, via)
                  persistIds()
                }
              } catch {
                /* resposta sem JSON: ignora */
              }
            }
          })
        },
      )
      upstream.on('error', (err) => {
        if (!res.headersSent) res.writeHead(502, { 'Content-Type': 'application/json' })
        res.end(JSON.stringify({ error: String(err) }))
      })
      req.pipe(upstream)
    })

    await new Promise<void>((resolve) => {
      server!.once('error', (err) => {
        logMain('api-bridge', 'Falha ao abrir a ponte de API', err)
        server = null
        resolve()
      })
      server!.listen(port, host, () => resolve())
    })
    if (!server) return null

    info = { host, port, token }
    try {
      writeFileSync(infoPath, JSON.stringify(info))
    } catch {
      /* best effort */
    }
    logMain('api-bridge', `Ponte de API em ${host}:${port} (token em api-bridge.json)`)
    return info
  }

  function stop(): void {
    server?.close()
    server = null
  }

  return {
    start,
    stop,
    getInfo: (): ApiBridgeInfo | null => info,
    getIds: (): Record<string, string> => Object.fromEntries(ids),
  }
}
