// Mede o Capturador com MUITOS links (servidor local rápido). Mostra links/s e a CPU da interface.
//   node tools/ui/capturador-many.mjs [N=1000] [timeoutSeg=180]
import http from 'node:http'
import { launchApp, sleep } from './harness.mjs'

const N = Number(process.argv[2] ?? 1000)
const TIMEOUT = Number(process.argv[3] ?? 180) * 1000
const server = http.createServer((req, res) => {
  res.writeHead(200, { 'Content-Length': '1048576', 'Content-Type': 'application/octet-stream', 'Accept-Ranges': 'bytes' })
  res.end(req.method === 'HEAD' ? undefined : Buffer.alloc(1024))
})
await new Promise((ok) => server.listen(0, '127.0.0.1', ok))
const base = `http://127.0.0.1:${server.address().port}`

const app = await launchApp({ port: 9388 })
try {
  await sleep(6000)
  await app.cdp.send('Emulation.setDeviceMetricsOverride', { width: 1600, height: 900, deviceScaleFactor: 1, mobile: false })
  await app.click('button', 'Pular').catch(() => null)
  await app.click('button, a, li', 'Capturador de Links')
  await sleep(500)
  const links = Array.from({ length: N }, (_, i) => `${base}/serie-s${String(1 + Math.floor(i / 30)).padStart(2, '0')}e${String(i % 30).padStart(2, '0')}.mkv`).join('\n')
  const before = await app.metrics()
  const start = Date.now()
  // PROFILE_MS: perfila a CPU da interface durante a leitura dos links (use a build sem minificação)
  const profiling = process.env.PROFILE_MS ? app.profile(Number(process.env.PROFILE_MS), 16) : null
  await app.eval(`(() => {
    const area = document.querySelector('textarea')
    area.value = ${JSON.stringify(links)}
    area.dispatchEvent(new Event('input', { bubbles: true }))
  })()`)
  let done = 0
  while (Date.now() - start < TIMEOUT) {
    await sleep(1000)
    done = await app.eval(`(() => { const c = [...document.querySelectorAll('.status-chip strong')]; return Number(c[1]?.textContent ?? 0) + Number(c[2]?.textContent ?? 0) + Number(c[6]?.textContent ?? 0) })()`)
    if (done >= N) break
  }
  const secs = (Date.now() - start) / 1000
  const after = await app.metrics()
  const t0 = Date.now()
  await app.click('button, a, li', 'Downloads')
  await sleep(100)
  const tabMs = Date.now() - t0
  console.log(`N=${N}  resolvidos=${done}  tempo=${secs.toFixed(1)}s  ${(done / secs).toFixed(1)} links/s  CPU=${((after.TaskDuration - before.TaskDuration) / secs).toFixed(2)} núcleo  nós DOM=${after.Nodes}  heap=${(after.JSHeapUsedSize / 1e6).toFixed(0)}MB  troca de aba=${tabMs}ms`)
  if (profiling) console.log((await profiling).join('\n'))
} finally {
  await app.stop()
  server.close()
}
