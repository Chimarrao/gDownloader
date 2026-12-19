// Teste de fumaça: abre o app escondido, confere que a tela carregou e tira um screenshot.
import { launchApp, sleep } from './harness.mjs'

const app = await launchApp()
try {
  await sleep(6000) // dá tempo de Rust e Go subirem e da tela carregar
  console.log('título:', await app.eval('document.title'))
  console.log('itens do menu:', await app.eval(`[...document.querySelectorAll('nav button, aside button')].map(b => b.textContent.trim()).filter(Boolean).slice(0,12).join(' | ')`))
  console.log('screenshot:', await app.screenshot(`${app.root}/shots/home.png`))
  const m = await app.metrics()
  console.log('nós do DOM:', m.Nodes, '| heap JS (MB):', (m.JSHeapUsedSize / 1048576).toFixed(1))
} finally {
  await app.stop()
}
