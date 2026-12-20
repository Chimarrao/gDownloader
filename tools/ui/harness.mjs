// Harness de teste de interface do gDownloader.
//
// Abre o app (Electron) ESCONDIDO, com banco e pasta de dados temporários, e o controla pelo
// protocolo de depuração do Chromium (CDP): clicar, executar JavaScript na página, tirar screenshot
// só da janela dele e medir CPU e memória. Não precisa de nenhum pacote extra: usa o WebSocket que
// já vem no Node 22+.
//
// Ele roda AO LADO do app do usuário sem atrapalhar: não mostra janela nem ícone no Dock
// (GDL_TEST_HIDDEN=1), usa a própria pasta de dados e o próprio banco.
//
// Exemplo (de dentro do repositório):
//   import { launchApp } from './tools/ui/harness.mjs'
//   const app = await launchApp()
//   await app.screenshot('/tmp/home.png')
//   console.log(await app.eval('document.title'))
//   await app.stop()

import { spawn } from 'node:child_process'
import { mkdirSync, openSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const REPO = resolve(dirname(fileURLToPath(import.meta.url)), '..', '..')

/** Espera `ms` milissegundos. */
export const sleep = (ms) => new Promise((done) => setTimeout(done, ms))

/**
 * Sobe o app de teste e devolve um controle dele.
 * @param {object} [options]
 * @param {string} [options.root]  pasta temporária do teste (banco, dados e logs)
 * @param {number} [options.port]  porta do depurador do Chromium
 * @param {Record<string,string>} [options.env]  variáveis de ambiente extras
 */
export async function launchApp({ root = `/tmp/gdl-ui-${Date.now()}`, port = 9333, env = {} } = {}) {
  mkdirSync(join(root, 'backend', 'database'), { recursive: true })
  mkdirSync(join(root, 'ud'), { recursive: true })
  mkdirSync(join(root, 'shots'), { recursive: true })

  const log = openSync(join(root, 'electron.log'), 'a')
  const electron = join(REPO, 'node_modules', '.bin', 'electron')
  const child = spawn(
    electron,
    [REPO, `--user-data-dir=${join(root, 'ud')}`, `--remote-debugging-port=${port}`],
    { cwd: root, env: { ...process.env, GDL_TEST_HIDDEN: '1', ...env }, stdio: ['ignore', log, log] },
  )

  const page = await waitForPage(port)
  const cdp = await connectCdp(page.webSocketDebuggerUrl)
  await cdp.send('Page.enable')
  await cdp.send('Performance.enable')
  await cdp.send('Emulation.setFocusEmulationEnabled', { enabled: true }).catch(() => {})

  return {
    root,
    cdp,
    /** Executa JavaScript na página e devolve o valor (aguarda promessas). */
    async eval(expression) {
      const result = await cdp.send('Runtime.evaluate', {
        expression, awaitPromise: true, returnByValue: true,
      })
      if (result.exceptionDetails) {
        throw new Error(result.exceptionDetails.exception?.description ?? 'erro na página')
      }
      return result.result.value
    },
    /** Tira screenshot SÓ da janela do app de teste. */
    async screenshot(path) {
      const shot = await cdp.send('Page.captureScreenshot', { format: 'png' })
      writeFileSync(path, Buffer.from(shot.data, 'base64'))
      return path
    },
    /** Clica no primeiro elemento que casa com o seletor CSS (ou com o texto, se `text` vier). */
    async click(selector, text) {
      return this.eval(`(() => {
        const nodes = [...document.querySelectorAll(${JSON.stringify(selector)})]
        const el = ${text ? `nodes.find((n) => (n.textContent || '').includes(${JSON.stringify(text)}))` : 'nodes[0]'}
        if (!el) return false
        el.click()
        return true
      })()`)
    },
    /** Métricas do Chromium: tempo de CPU, memória de JS, número de nós do DOM. */
    async metrics() {
      const { metrics } = await cdp.send('Performance.getMetrics')
      return Object.fromEntries(metrics.map((m) => [m.name, m.value]))
    },
    /**
     * Perfila a CPU da página por `ms` milissegundos e devolve as funções que mais gastaram tempo
     * (tempo PRÓPRIO) e, no fim, as cadeias de chamadores da mais cara. Para nomes legíveis compile
     * com `electron-vite build --minify false` (ver electron.vite.profile.config.ts).
     */
    async profile(ms, top = 20) {
      await cdp.send('Profiler.enable')
      await cdp.send('Profiler.setSamplingInterval', { interval: 500 })
      await cdp.send('Profiler.start')
      await sleep(ms)
      const { profile } = await cdp.send('Profiler.stop')
      const byId = new Map(profile.nodes.map((n) => [n.id, n]))
      const keyOf = (id) => { const f = byId.get(id).callFrame; return `${f.functionName || '(anônima)'} ${f.url.split('/').pop()}:${f.lineNumber + 1}` }
      const self = new Map()
      profile.samples.forEach((id, i) => self.set(keyOf(id), (self.get(keyOf(id)) ?? 0) + (profile.timeDeltas[i] ?? 0)))
      const total = [...self.values()].reduce((a, b) => a + b, 0)
      const sorted = [...self].sort((a, b) => b[1] - a[1])
      const lines = sorted.slice(0, top).map(([name, us]) => `${((us / total) * 100).toFixed(1).padStart(5)}%  ${(us / 1000).toFixed(0).padStart(6)}ms  ${name}`)
      const parent = new Map()
      for (const node of profile.nodes) for (const child of node.children ?? []) parent.set(child, node.id)
      const chains = new Map()
      profile.samples.forEach((id, i) => {
        if (keyOf(id) !== sorted[0]?.[0]) return
        const chain = []
        for (let cur = parent.get(id); cur !== undefined && chain.length < 5; cur = parent.get(cur)) {
          if (byId.get(cur).callFrame.functionName) chain.push(keyOf(cur))
        }
        const key = chain.join('  <-  ')
        chains.set(key, (chains.get(key) ?? 0) + (profile.timeDeltas[i] ?? 0))
      })
      lines.push('', `chamadores de "${sorted[0]?.[0]}":`)
      for (const [chain, us] of [...chains].sort((a, b) => b[1] - a[1]).slice(0, 6)) lines.push(`  ${(us / 1000).toFixed(0).padStart(6)}ms  ${chain}`)
      return lines
    },
    /** Encerra o app com SIGTERM (ele mata Rust e Go junto) e espera sair. */
    async stop() {
      cdp.close()
      child.kill('SIGTERM')
      await Promise.race([new Promise((done) => child.once('exit', done)), sleep(8000)])
    },
  }
}

/** Espera a página do app aparecer na lista de alvos do depurador. */
async function waitForPage(port) {
  for (let attempt = 0; attempt < 120; attempt++) {
    try {
      const list = await (await fetch(`http://127.0.0.1:${port}/json/list`)).json()
      const page = list.find((t) => t.type === 'page' && t.webSocketDebuggerUrl)
      if (page) return page
    } catch {
      // o app ainda está subindo
    }
    await sleep(500)
  }
  throw new Error('o app de teste não abriu a página a tempo')
}

/** Cliente mínimo do protocolo CDP sobre WebSocket. */
function connectCdp(url) {
  return new Promise((resolveConnection, reject) => {
    const socket = new WebSocket(url)
    const pending = new Map()
    let nextId = 1
    socket.onopen = () =>
      resolveConnection({
        send(method, params = {}) {
          const id = nextId++
          socket.send(JSON.stringify({ id, method, params }))
          return new Promise((done, fail) => pending.set(id, { done, fail }))
        },
        close: () => socket.close(),
      })
    socket.onerror = (event) => reject(new Error(`falha ao conectar no depurador: ${event.message ?? ''}`))
    socket.onmessage = (event) => {
      const message = JSON.parse(event.data)
      const waiting = pending.get(message.id)
      if (!waiting) return
      pending.delete(message.id)
      if (message.error) waiting.fail(new Error(message.error.message))
      else waiting.done(message.result)
    }
  })
}
