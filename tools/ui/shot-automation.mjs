// Abre Configurações → Automação, escolhe "script", insere o exemplo e tira screenshot.
//   node tools/ui/shot-automation.mjs [saída.png]
import { launchApp, sleep } from './harness.mjs'

const app = await launchApp({ port: 9366 })
try {
  await sleep(6000)
  await app.cdp.send('Emulation.setDeviceMetricsOverride', { width: 1500, height: 1500, deviceScaleFactor: 1, mobile: false })
  await app.click('button', 'Pular').catch(() => null)
  await app.click('button, a, li', 'Configurações')
  await sleep(500)
  await app.click('button', 'Automação')
  await sleep(400)
  await app.eval(`(() => {
    const select = document.querySelectorAll('.settings-page select')
    const target = [...select].find((s) => [...s.options].some((o) => o.value === 'script'))
    target.value = 'script'; target.dispatchEvent(new Event('change', { bubbles: true }))
  })()`)
  await sleep(400)
  await app.click('button', 'Inserir exemplo')
  await sleep(600)
  await app.screenshot(process.argv[2] ?? '/tmp/gdl-automation.png')
  console.log('ok')
} finally {
  await app.stop()
}
