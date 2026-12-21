// Cola N links de um servidor local no Capturador e tira screenshot da tela.
//   node tools/ui/shot-capturador.mjs [N=8] [saída.png]
import http from 'node:http'
import { launchApp, sleep } from './harness.mjs'

const N = Number(process.argv[2] ?? 8)
const server = http.createServer((req, res) => {
  res.writeHead(200, { 'Content-Length': String(700_000_000), 'Content-Type': 'application/octet-stream', 'Accept-Ranges': 'bytes' })
  if (req.method === 'HEAD') return res.end()
  res.end(Buffer.alloc(1024))
})
await new Promise((ok) => server.listen(0, '127.0.0.1', ok))
const base = `http://127.0.0.1:${server.address().port}`

const app = await launchApp({ port: 9377 })
try {
  await sleep(6000)
  await app.cdp.send('Emulation.setDeviceMetricsOverride', { width: 1600, height: 900, deviceScaleFactor: 1, mobile: false })
  await app.click('button', 'Pular').catch(() => null)
  await app.click('button, a, li', 'Capturador de Links')
  await sleep(500)
  const links = Array.from({ length: N }, (_, i) => `${base}/the-sopranos-s0${1 + (i % 2)}e${String(i + 1).padStart(2, '0')}-bluray-1080p.mkv`).join('\n')
  await app.eval(`(() => {
    const area = document.querySelector('textarea')
    area.value = ${JSON.stringify(links)}
    area.dispatchEvent(new Event('input', { bubbles: true }))
  })()`)
  await sleep(4500)
  await app.screenshot(process.argv[3] ?? '/tmp/gdl-capturador.png')
  console.log('ok')
} finally {
  await app.stop()
  server.close()
}
