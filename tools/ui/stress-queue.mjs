// Reproduz "muitos downloads na fila": sobe um servidor local que entrega arquivos grandes devagar,
// coloca N downloads pela API e mede a CPU da interface (e perfila, se PROFILE_MS vier).
//   node tools/ui/stress-queue.mjs [N=40] [segundos=20]
import http from 'node:http'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { launchApp, sleep } from './harness.mjs'

const N = Number(process.argv[2] ?? 40)
const SECONDS = Number(process.argv[3] ?? 20)

const server = http.createServer((req, res) => {
  // arquivo de 1 GiB, ~4 MiB/s por conexão, sem suporte a Range (fluxo único)
  res.writeHead(200, { 'Content-Length': String(1 << 30), 'Content-Type': 'application/octet-stream' })
  if (req.method === 'HEAD') return res.end() // a sondagem do motor usa HEAD
  const chunk = Buffer.alloc(64 * 1024, 7)
  const timer = setInterval(() => res.write(chunk), 16)
  res.on('close', () => clearInterval(timer))
})
await new Promise((ok) => server.listen(0, '127.0.0.1', ok))
const base = `http://127.0.0.1:${server.address().port}`

const app = await launchApp({ port: 9355 })
try {
  await sleep(6000)
  await app.cdp.send('Emulation.setDeviceMetricsOverride', { width: Number(process.env.W ?? 1600), height: Number(process.env.H ?? 900), deviceScaleFactor: 1, mobile: false })
  await app.click('button', 'Pular').catch(() => null) // fecha o tour de boas-vindas
  const port = readFileSync(join(app.root, 'backend', 'database', 'api-port'), 'utf8').trim()
  const dest = join(app.root, 'dl')
  for (let i = 0; i < N; i++) {
    await fetch(`http://127.0.0.1:${port}/downloads`, {
      method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ url: `${base}/serie-s01e${String(i).padStart(2, '0')}.mkv`, dest_dir: dest }),
    })
  }
  await sleep(8000)
  // conta mudanças no DOM: muita mudança sem necessidade = a lista "pisca"
  await app.eval(`(() => { window.__mut = 0; new MutationObserver((m) => { window.__mut += m.length }).observe(document.body, { subtree: true, childList: true, attributes: true, characterData: true }) })()`)
  const a = await app.metrics(); const t0 = Date.now()
  await sleep(SECONDS * 1000)
  const b = await app.metrics()
  const secs = (Date.now() - t0) / 1000
  const mutations = await app.eval('window.__mut')
  console.log(`mudanças no DOM: ${(mutations / secs).toFixed(0)}/s`)
  console.log(`N=${N}  CPU da interface: ${((b.TaskDuration - a.TaskDuration) / secs).toFixed(2)} núcleo(s)  nós DOM: ${b.Nodes}  JS heap: ${(b.JSHeapUsedSize / 1e6).toFixed(0)} MB`)
  if (process.env.SHOT) { await app.click('.sidebar-nav button, .nav-item', 'Downloads').catch(() => null); await sleep(500); await app.screenshot(process.env.SHOT); console.log('screenshot', process.env.SHOT) }
  if (process.env.PROFILE_MS) console.log((await app.profile(Number(process.env.PROFILE_MS), 14)).join('\n'))
} finally {
  await app.stop()
  server.close()
}
