import { BrowserWindow, session } from 'electron'
import { delay, HOSTER_BROWSER_USER_AGENT, parseHumanSize } from './browser-helper-common'
import { logMain } from './debug-log'
import {
  ACCOUNT_SNAPSHOT_JS,
  deleteScript,
  dlinkScript,
  forgetTempCopy,
  readTempCopies,
  rememberTempCopy,
  type AccountEntry,
  type AccountSnapshot,
} from './terabox-copy'

const TERABOX_PARTITION = 'persist:terabox'
const TERABOX_LOGIN_URL = 'https://www.terabox.com/portuguese/login'
const TERABOX_HOME_URL = 'https://www.terabox.com/portuguese/main?category=all&path=%2F'

export interface TeraboxStoredAccount {
  email: string
  password: string
  cookies?: string[]
  verifiedAt?: string
}

interface TeraboxShareDomEntry {
  filename: string
  sizeText: string
  isDir: boolean
  /** Tamanho exato em bytes quando a página (UI nova) informa; senão vem só do texto. */
  size?: number
  fsId?: string
}

/**
 * Lê a "loja" (Pinia) da página de compartilhamento do TeraBox. A UI nova (2026) não mostra o
 * tamanho nas linhas, mas a própria página guarda a lista da pasta atual com tamanho exato, fs_id,
 * caminho e se é pasta; isso é mais estável que raspar o texto das linhas. Devolve null quando a
 * página não é a UI nova (aí o código cai na leitura antiga por DOM).
 */
const SHARE_STORE_JS = `(() => {
  const root = document.querySelector('#app') || document.querySelector('#root') || document.body
  let app = root && root.__vue_app__
  if (!app) app = Array.from(document.querySelectorAll('*')).map((el) => el.__vue_app__).find(Boolean)
  const pinia = app && app.config && app.config.globalProperties && app.config.globalProperties.$pinia
  const store = pinia && pinia._s && pinia._s.get('share')
  if (!store) return null
  return {
    path: String(store.selectedPath || ''),
    loading: Boolean(store.loadingShareFiles),
    ok: Boolean(store.loadShareFilesSuccess),
    hasNext: Boolean(store.hasNextPage),
    files: (store.shareFiles || []).map((f) => ({
      filename: String(f.server_filename || ''),
      size: Number(f.size) || 0,
      isDir: Number(f.isdir) === 1,
      fsId: String(f.fs_id || ''),
      path: String(f.path || ''),
      category: String(f.category == null ? '' : f.category),
    })),
  }
})()`

interface TeraboxShareStore {
  path: string
  loading: boolean
  ok: boolean
  hasNext: boolean
  files: Array<{ filename: string; size: number; isDir: boolean; fsId: string; path: string; category: string }>
}

interface CreateTeraboxServiceOptions {
  readAccount: () => TeraboxStoredAccount | null | undefined
  saveAccount: (account: TeraboxStoredAccount | null) => void
}

function customBase64(value: string): string {
  const chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/'
  let out = ''
  let i = 0
  while (i < value.length) {
    const a = value.charCodeAt(i++) & 255
    if (i === value.length) {
      out += chars.charAt(a >> 2)
      out += chars.charAt((a & 3) << 4)
      out += '=='
      break
    }
    const b = value.charCodeAt(i++)
    if (i === value.length) {
      out += chars.charAt(a >> 2)
      out += chars.charAt(((a & 3) << 4) | ((b & 240) >> 4))
      out += chars.charAt((b & 15) << 2)
      out += '='
      break
    }
    const c = value.charCodeAt(i++)
    out += chars.charAt(a >> 2)
    out += chars.charAt(((a & 3) << 4) | ((b & 240) >> 4))
    out += chars.charAt(((b & 15) << 2) | ((c & 192) >> 6))
    out += chars.charAt(c & 63)
  }
  return out
}

function extractQueryValue(url: string, key: string): string | null {
  try {
    const parsed = new URL(url)
    const value = parsed.searchParams.get(key)
    return value ? decodeURIComponent(value.replace(/\+/g, ' ')) : null
  } catch {
    return null
  }
}

function extractDir(url: string): string | null {
  return extractQueryValue(url, 'dir') ?? extractQueryValue(url, 'path')
}

function extractSyntheticFileName(url: string): string | null {
  return extractQueryValue(url, 'gdl_file')
}

/**
 * Domínios espelho do TeraBox. A sessão logada vive só em www.terabox.com: o mesmo link aberto em
 * terabox.app (ou 1024tera.com...) aparece como visitante, sem poder salvar na conta.
 */
const TERABOX_MIRROR_HOSTS = /(^|\.)(terabox\.app|1024tera\.com|1024terabox\.com|teraboxapp\.com|terabox\.fun)$/i

function cleanTeraboxUrl(url: string): string {
  try {
    const parsed = new URL(url)
    parsed.searchParams.delete('gdl_file')
    if (TERABOX_MIRROR_HOSTS.test(parsed.hostname)) {
      parsed.hostname = 'www.terabox.com'
    }
    return parsed.toString()
  } catch {
    return url
  }
}

function buildShareUrl(url: string, path?: string | null, fileName?: string | null): string {
  const parsed = new URL(cleanTeraboxUrl(url))
  if (path) {
    parsed.searchParams.set('path', path)
  } else {
    parsed.searchParams.delete('path')
  }
  if (fileName) {
    parsed.searchParams.set('gdl_file', fileName)
  } else {
    parsed.searchParams.delete('gdl_file')
  }
  return parsed.toString()
}

function joinSharePath(basePath: string | null, childName: string): string {
  if (!basePath || basePath === '/') {
    return `/${childName}`
  }
  return `${basePath.replace(/\/+$/, '')}/${childName}`
}

function basenamePath(path: string | null): string {
  return path?.split('/').filter(Boolean).pop() ?? ''
}

function parseByteSize(sizeText: string): number {
  const normalized = sizeText.trim().replace(/\s+/g, '').toUpperCase()
  if (!normalized || normalized === '-') {
    return 0
  }
  return parseHumanSize(normalized)
}

// eslint-disable-next-line @typescript-eslint/explicit-function-return-type
export function createTeraboxService(options: CreateTeraboxServiceOptions) {
  let helperWindow: BrowserWindow | null = null
  let authPromise: Promise<void> | null = null
  /** Quando a sessão foi dada como válida pela última vez (evita recarregar a home a cada chamada). */
  let authCheckedAt = 0

  // eslint-disable-next-line @typescript-eslint/explicit-function-return-type
  function getSession() {
    return session.fromPartition(TERABOX_PARTITION)
  }

  function currentAccount(): TeraboxStoredAccount | null {
    return options.readAccount() ?? null
  }

  function persistAccount(next: TeraboxStoredAccount | null): void {
    options.saveAccount(next)
  }

  async function snapshotSessionCookies(): Promise<string[]> {
    const cookies = await getSession().cookies.get({})
    const teraboxCookies = cookies.filter((cookie) => {
      const domain = cookie.domain ?? ''
      return domain.includes('terabox') || domain.includes('1024tera')
    })
    const header = teraboxCookies.map((cookie) => `${cookie.name}=${cookie.value}`).join('; ')
    return header ? [header] : []
  }

  async function persistSessionAccount(email?: string, password?: string): Promise<void> {
    const current = currentAccount()
    const cookies = await snapshotSessionCookies()
    persistAccount({
      email: email ?? current?.email ?? '',
      password: password ?? current?.password ?? '',
      cookies,
      verifiedAt: new Date().toISOString(),
    })
  }

  function getWindow(): BrowserWindow {
    if (helperWindow && !helperWindow.isDestroyed()) {
      return helperWindow
    }

    helperWindow = new BrowserWindow({
      show: false,
      width: 1400,
      height: 1000,
      autoHideMenuBar: true,
      webPreferences: {
        partition: TERABOX_PARTITION,
        contextIsolation: true,
        sandbox: false,
        // a página só carrega as listas e roda os scripts se não for freada por estar oculta
        backgroundThrottling: false,
      },
    })
    helperWindow.webContents.setUserAgent(HOSTER_BROWSER_USER_AGENT)
    return helperWindow
  }

  async function typeText(text: string): Promise<void> {
    const win = getWindow()
    for (const ch of text) {
      win.webContents.sendInputEvent({ type: 'char', keyCode: ch })
      await delay(30)
    }
  }

  async function waitFor<T>(
    evaluator: string,
    timeoutMs = 20_000,
    intervalMs = 250
  ): Promise<T | null> {
    const win = getWindow()
    const deadline = Date.now() + timeoutMs
    while (Date.now() < deadline) {
      try {
        const value = (await win.webContents.executeJavaScript(evaluator, true)) as T | null
        if (value) {
          return value
        }
      } catch {
        // keep polling while the page is settling
      }
      await delay(intervalMs)
    }
    return null
  }

  async function waitForShareItems(timeoutMs = 25_000): Promise<void> {
    const state = await waitFor<string>(
      `(() => {
        const hasItems = document.querySelectorAll('.common-file-item, .webmaster-file-item').length > 0
        const emptyState = /nenhum arquivo|no files/i.test(document.body.innerText || '')
        const body = document.body.innerText || ''
        const needsExtractionCode =
          /código de extração|codigo de extracao|extraction code|please enter the extraction code/i.test(body) ||
          Boolean(document.querySelector('input[placeholder*="código"], input[placeholder*="code"], input[class*="extract"]'))
        if (needsExtractionCode) return 'extraction-code'
        if (hasItems) return 'items'
        if (emptyState) return 'empty'
        return ''
      })()`,
      timeoutMs
    )

    if (state === 'extraction-code') {
      throw new Error('Este link do TeraBox exige código de extração. Cole um link que já inclua o código ou abra o link no navegador integrado para liberar o compartilhamento.')
    }

    if (!state) {
      throw new Error('O TeraBox não carregou a lista desta pasta a tempo.')
    }
  }

  async function readShareStore(): Promise<TeraboxShareStore | null> {
    try {
      return (await getWindow().webContents.executeJavaScript(SHARE_STORE_JS, true)) as TeraboxShareStore | null
    } catch {
      return null
    }
  }

  /** Espera a lista terminar de carregar (e, se `expectedPath` vier, estar nessa pasta). */
  async function waitForShareFolder(expectedPath: string | null, timeoutMs = 12_000): Promise<TeraboxShareStore | null> {
    const deadline = Date.now() + timeoutMs
    while (Date.now() < deadline) {
      const store = await readShareStore()
      if (store && !store.loading && store.ok && (expectedPath === null || store.path === expectedPath)) {
        return store
      }
      await delay(250)
    }
    return null
  }

  /**
   * Entra numa subpasta clicando na linha com esse nome. O TeraBox novo ignora o parâmetro `path`
   * da URL: só dá para chegar numa pasta clicando. Se houver duas linhas com o mesmo nome (pastas
   * homônimas em níveis diferentes), tenta uma de cada vez até a loja confirmar o caminho esperado.
   */
  async function clickIntoFolder(name: string, expectedPath: string): Promise<boolean> {
    const win = getWindow()
    const candidates = (await win.webContents.executeJavaScript(
      `Array.from(document.querySelectorAll('.webmaster-file-item.is-folder'))
         .filter((row) => ((row.querySelector('.file-item-name') || {}).innerText || '').trim() === ${JSON.stringify(name)})
         .length`,
      true
    )) as number
    for (let index = 0; index < candidates; index++) {
      await win.webContents.executeJavaScript(
        `(() => {
          const rows = Array.from(document.querySelectorAll('.webmaster-file-item.is-folder'))
            .filter((row) => ((row.querySelector('.file-item-name') || {}).innerText || '').trim() === ${JSON.stringify(name)})
          const target = rows[${index}] && rows[${index}].querySelector('.file-item-name')
          if (target) target.click()
        })()`,
        true
      )
      if (await waitForShareFolder(expectedPath, 10_000)) return true
    }
    return false
  }

  /**
   * Carrega todas as páginas da pasta aberta. A UI só pagina por rolagem (IntersectionObserver), que
   * não dispara numa janela oculta; então chamamos o mesmo "carregar mais" da própria loja
   * (`getShareFiles(params, true)`), que acrescenta a página seguinte a `shareFiles`.
   */
  async function loadAllSharePages(): Promise<void> {
    const win = getWindow()
    for (let attempt = 0; attempt < 500; attempt++) {
      const store = await readShareStore()
      if (!store || !store.hasNext) return
      const before = store.files.length
      await win.webContents.executeJavaScript(
        `(() => {
          const root = document.querySelector('#app') || document.body
          const pinia = root.__vue_app__ && root.__vue_app__.config.globalProperties.$pinia
          const store = pinia && pinia._s.get('share')
          return store ? store.getShareFiles({}, true) : null
        })()`,
        true
      )
      const after = await waitForShareFolder(null, 15_000)
      // sem avanço = a loja não acrescentou nada: evita girar em falso
      if (!after || after.files.length <= before) return
    }
  }

  async function loadSharePage(url: string, path?: string | null): Promise<void> {
    const win = getWindow()
    await ensureAuthenticated()
    await win.loadURL(buildShareUrl(url, null, null))
    await waitForShareItems()
    if (!path) return
    // UI nova: navega clicando, pasta por pasta, a partir da raiz do compartilhamento.
    if ((await waitForShareFolder(null, 15_000)) === null) return
    const segments = path.split('/').filter(Boolean)
    let current = ''
    for (const segment of segments) {
      current += `/${segment}`
      if (!(await clickIntoFolder(segment, current))) {
        throw new Error(`O TeraBox não abriu a pasta "${current}" do compartilhamento.`)
      }
    }
  }

  /** Lista da pasta atual a partir da loja da página (UI nova). null se a página for a antiga. */
  async function readShareStoreEntries(): Promise<{ shareName: string; items: TeraboxShareDomEntry[] } | null> {
    // As linhas aparecem no HTML antes do Vue "acordar" (hidratar): a loja só existe depois. Espera
    // ela surgir e terminar de carregar; se nunca surgir, a página é a antiga e vale a leitura por DOM.
    if (!(await waitForShareFolder(null, 15_000))) return null
    await loadAllSharePages()
    const store = await readShareStore()
    if (!store) return null
    const shareName = (await getWindow().webContents.executeJavaScript(
      `(document.querySelector('[class*=share-name], .file-name-info .file-name, .file-name') || {}).innerText || ''`,
      true
    )) as string
    return {
      shareName: String(shareName).trim(),
      items: store.files
        .filter((file) => file.filename)
        .map((file) => ({
          filename: file.filename,
          sizeText: file.isDir ? '-' : String(file.size),
          isDir: file.isDir,
          size: file.size,
          fsId: file.fsId,
        })),
    }
  }

  async function readCurrentShareEntries(): Promise<{
    shareName: string
    items: TeraboxShareDomEntry[]
  }> {
    const win = getWindow()
    const fromStore = await readShareStoreEntries()
    if (fromStore) return fromStore
    const result = await win.webContents.executeJavaScript(
      `(() => {
        const shareName =
          (document.querySelector('.file-name-info .file-name')?.innerText || '').trim() ||
          (document.querySelector('.file-name')?.innerText || '').trim()
        const items = Array.from(document.querySelectorAll('.common-file-item'))
          .map((row) => {
            const className = row.className || ''
            const filename =
              (row.querySelector('.file-item-name-link')?.innerText || '').trim() ||
              (row.querySelector('.file-item-name-text')?.innerText || '').trim() ||
              (row.querySelector('.file-item-name')?.innerText || '').trim()
            const sizeText = (row.querySelector('.file-item-size')?.innerText || '').trim()
            return {
              filename,
              sizeText,
              isDir: sizeText === '-' && !/common-file-video/i.test(className),
            }
          })
          .filter((item) => item.filename)
        return { shareName, items }
      })()`,
      true
    )

    const shareName = typeof result?.shareName === 'string' ? result.shareName.trim() : ''
    const rawItems = Array.isArray(result?.items) ? result.items : []

    return {
      shareName,
      items: rawItems.map((item) => {
        const record = item as Record<string, unknown>
        return {
          filename: String(record.filename ?? '').trim(),
          sizeText: String(record.sizeText ?? '').trim(),
          isDir: Boolean(record.isDir),
        }
      }),
    }
  }

  async function sessionLooksAuthenticated(): Promise<boolean> {
    const win = getWindow()
    await win.loadURL(TERABOX_HOME_URL)
    await delay(4000)
    const url = win.webContents.getURL()
    if (url.includes('/login') || url.includes('/passport')) {
      return false
    }
    const loginInput = await win.webContents.executeJavaScript(
      `Boolean(document.querySelector('input.email-input') || document.querySelector('input.pwd-input'))`,
      true
    )
    return !loginInput
  }

  async function ensureAuthenticated(): Promise<void> {
    if (authPromise) {
      return authPromise
    }
    if (Date.now() - authCheckedAt < 10 * 60_000) {
      return
    }

    authPromise = (async () => {
      if (await sessionLooksAuthenticated()) {
        await persistSessionAccount()
        authCheckedAt = Date.now()
        return
      }

      const account = currentAccount()
      if (!account?.email || !account.password) {
        throw new Error('A conta do TeraBox precisa ter e-mail e senha salvos para liberar este download.')
      }

      const win = getWindow()
      await win.loadURL(TERABOX_LOGIN_URL)
      const ready = await waitFor<boolean>(
        `Boolean(document.querySelector('input.email-input') && document.querySelector('input.pwd-input'))`,
        25_000
      )
      if (!ready) {
        throw new Error('Não foi possível abrir a tela de login do TeraBox.')
      }

      await win.webContents.executeJavaScript(
        `(() => {
          const email = document.querySelector('input.email-input')
          const pwd = document.querySelector('input.pwd-input')
          if (email) email.value = ''
          if (pwd) pwd.value = ''
        })()`,
        true
      )

      await win.webContents.executeJavaScript(`document.querySelector('input.email-input')?.focus()`, true)
      await delay(300)
      await typeText(account.email)
      await win.webContents.executeJavaScript(`document.querySelector('input.pwd-input')?.focus()`, true)
      await delay(300)
      await typeText(account.password)
      await delay(500)
      await win.webContents.executeJavaScript(
        `(() => {
          const email = document.querySelector('input.email-input')
          const pwd = document.querySelector('input.pwd-input')
          for (const el of [email, pwd]) {
            if (!el) continue
            el.dispatchEvent(new Event('input', { bubbles: true }))
            el.dispatchEvent(new Event('change', { bubbles: true }))
            el.dispatchEvent(new Event('blur', { bubbles: true }))
          }
          document.querySelector('.login-submit-btn')?.click()
        })()`,
        true
      )

      const logged = await waitFor<boolean>(
        `!location.href.includes('/login') &&
         !location.href.includes('/passport') &&
         !document.querySelector('input.email-input') &&
         !document.querySelector('input.pwd-input')`,
        30_000
      )

      if (!logged) {
        const message = await win.webContents.executeJavaScript(
          `(() => {
            const candidates = Array.from(document.querySelectorAll('[class*=error], [class*=tip], [class*=message]'))
              .map((node) => (node.textContent || '').trim())
              .filter(Boolean)
            return candidates[0] || document.body.innerText.slice(0, 400)
          })()`,
          true
        )
        throw new Error(
          typeof message === 'string' && message.trim()
            ? message.trim()
            : 'O login do TeraBox não foi concluído.'
        )
      }

      await persistSessionAccount(account.email, account.password)
      authCheckedAt = Date.now()
    })().finally(() => {
      authPromise = null
    })

    return authPromise
  }

  /** Volta para uma pasta já visitada clicando no item correspondente da barra de caminho. */
  async function goBackToFolder(folderPath: string): Promise<void> {
    const depth = folderPath.split('/').filter(Boolean).length
    await getWindow().webContents.executeJavaScript(
      `(() => {
        const crumb = document.querySelectorAll('.breadcrumb-item')[${depth}]
        if (crumb) crumb.click()
      })()`,
      true
    )
    if (!(await waitForShareFolder(folderPath, 15_000))) {
      throw new Error(`O TeraBox não voltou para a pasta "${folderPath || '/'}" do compartilhamento.`)
    }
  }

  /**
   * Lista todos os arquivos da pasta aberta e das subpastas, SEM recarregar a página: entra numa
   * subpasta clicando nela e volta pela barra de caminho. `currentPath` é o caminho da pasta aberta
   * (null = raiz do compartilhamento).
   */
  async function collectShareFilesFromDom(
    baseUrl: string,
    currentPath: string | null,
    relativePrefix = ''
  ): Promise<Record<string, unknown>[]> {
    const { items } = await readCurrentShareEntries()
    const hereInStore = (await readShareStore())?.path ?? ''
    const files: Record<string, unknown>[] = []

    for (const item of items) {
      const relPath = relativePrefix ? `${relativePrefix}/${item.filename}` : item.filename
      if (!item.isDir) {
        files.push({
          filename: item.filename,
          size: item.size ?? parseByteSize(item.sizeText),
          mimeType: undefined,
          isFolder: false,
          path: relPath,
          sourceUrl: buildShareUrl(baseUrl, currentPath, item.filename),
        })
        continue
      }
      const nextPath = joinSharePath(hereInStore || currentPath, item.filename)
      if (!(await clickIntoFolder(item.filename, nextPath))) {
        throw new Error(`O TeraBox não abriu a pasta "${nextPath}" do compartilhamento.`)
      }
      files.push(...(await collectShareFilesFromDom(baseUrl, joinSharePath(currentPath, item.filename), relPath)))
      await goBackToFolder(hereInStore)
    }

    return files
  }

  async function getFileInfo(url: string): Promise<Record<string, unknown>> {
    if (url.includes('/sharing/videoPlay')) {
      const win = getWindow()
      await ensureAuthenticated()
      await win.loadURL(cleanTeraboxUrl(url))
      await delay(6000)
      const info = await win.webContents.executeJavaScript(
        `(() => {
          const filename =
            (document.querySelector('.file-name-info .file-name')?.innerText || '').trim() ||
            (document.querySelector('.file-name')?.innerText || '').trim()
          const body = document.body.innerText || ''
          const sizeMatch = body.match(/tamanho do arquivo:\\s*([\\d.,]+\\s*[kmgt]?b)/i)
          return {
            filename,
            sizeText: sizeMatch ? sizeMatch[1] : '',
          }
        })()`,
        true
      )

      const filename = typeof info?.filename === 'string' && info.filename ? info.filename : 'arquivo_terabox'
      const sizeText = typeof info?.sizeText === 'string' ? info.sizeText : ''
      return {
        filename,
        size: parseByteSize(sizeText),
        mime_type: undefined,
        is_folder: false,
        children: undefined,
      }
    }

    const requestedPath = extractDir(url)
    await loadSharePage(url, requestedPath)
    const { shareName, items } = await readCurrentShareEntries()

    if (items.length === 0) {
      throw new Error('Compartilhamento do TeraBox vazio.')
    }

    if (requestedPath) {
      const children = await collectShareFilesFromDom(url, requestedPath)
      const totalSize = children.reduce((sum, child) => sum + Number(child.size ?? 0), 0)
      return {
        filename: basenamePath(requestedPath) || shareName || 'pasta_terabox',
        size: totalSize,
        mime_type: undefined,
        is_folder: true,
        children,
      }
    }

    if (items.length === 1 && !items[0].isDir) {
      return {
        filename: items[0].filename,
        size: items[0].size ?? parseByteSize(items[0].sizeText),
        mime_type: undefined,
        is_folder: false,
        children: undefined,
      }
    }

    const rootPath = items.length === 1 && items[0].isDir ? `/${items[0].filename}` : null
    if (rootPath && !(await clickIntoFolder(items[0].filename, rootPath))) {
      throw new Error(`O TeraBox não abriu a pasta "${rootPath}" do compartilhamento.`)
    }
    const children = await collectShareFilesFromDom(url, rootPath)
    const totalSize = children.reduce((sum, child) => sum + Number(child.size ?? 0), 0)
    const folderName = rootPath ? basenamePath(rootPath) : shareName || 'pasta_terabox'

    return {
      filename: folderName,
      size: totalSize,
      mime_type: undefined,
      is_folder: true,
      children,
    }
  }

  /** Uma operação na janela do helper por vez: ela navega, e duas navegações ao mesmo tempo se atropelam. */
  let windowQueue: Promise<unknown> = Promise.resolve()
  function serialized<T>(task: () => Promise<T>): Promise<T> {
    const run = windowQueue.then(task, task)
    windowQueue = run.catch(() => undefined)
    return run
  }

  /** Abre a página principal da conta (onde a API aceita os tokens) se ainda não estiver nela. */
  async function openAccountPage(): Promise<void> {
    const win = getWindow()
    if (!win.webContents.getURL().includes('/main')) {
      await win.loadURL(TERABOX_HOME_URL)
    }
    const ready = await waitFor<boolean>(
      `/fn%28%22[A-F0-9]{32,}%22%29/i.test(document.documentElement.outerHTML)`,
      25_000
    )
    if (!ready) {
      throw new Error('A página da conta do TeraBox não carregou a tempo.')
    }
  }

  async function accountSnapshot(): Promise<AccountSnapshot> {
    await openAccountPage()
    const result = (await getWindow().webContents.executeJavaScript(ACCOUNT_SNAPSHOT_JS, true)) as
      | (AccountSnapshot & { ok: boolean; error?: string })
      | null
    if (!result?.ok) {
      throw new Error(`Não foi possível ler a conta do TeraBox (${result?.error ?? 'sem resposta'}).`)
    }
    return result
  }

  /** Seleciona só este arquivo na pasta aberta do compartilhamento, usando a própria loja da página. */
  async function selectOnlyShareFile(fsId: string): Promise<boolean> {
    return Boolean(
      await getWindow().webContents.executeJavaScript(
        `(async () => {
          const root = document.querySelector('#app') || document.body
          const store = root.__vue_app__.config.globalProperties.$pinia._s.get('share')
          store.clearSelection()
          store.toggleFileSelection(${JSON.stringify(fsId)})
          await new Promise((done) => setTimeout(done, 400))
          return store.selectedCount === 1
        })()`,
        true
      )
    )
  }

  /** Clica em "Salvar no TeraBox" e espera o aviso de sucesso (ou de erro) da própria página. */
  async function clickSaveAndWait(): Promise<void> {
    const win = getWindow()
    const clicked = await win.webContents.executeJavaScript(
      `(() => { const button = document.querySelector('button.save-btn'); if (!button) return false; button.click(); return true })()`,
      true
    )
    if (!clicked) {
      throw new Error('O botão de salvar do TeraBox não apareceu para este arquivo.')
    }
    const deadline = Date.now() + 45_000
    let lastText = ''
    while (Date.now() < deadline) {
      lastText = (await win.webContents.executeJavaScript(
        `Array.from(document.querySelectorAll('[class*=dialog-body], [class*=toast], [class*=el-message]'))
           .map((node) => (node.innerText || '').trim()).filter(Boolean).join(' | ')`,
        true
      )) as string
      if (/salvo com sucesso|saved successfully/i.test(lastText)) return
      if (/insuficiente|insufficient|sem espa|not enough|exced|limite|limit|falh|fail|erro|error/i.test(lastText)) {
        throw new Error(`O TeraBox recusou salvar o arquivo na conta: ${lastText.slice(0, 200)}`)
      }
      await delay(400)
    }
    throw new Error(`O TeraBox não confirmou o salvamento do arquivo na conta.${lastText ? ` (${lastText.slice(0, 160)})` : ''}`)
  }

  /** Cabeçalhos que o motor Go precisa mandar ao endereço de download (a sessão da conta). */
  async function downloadHeaders(url: string): Promise<Record<string, string>> {
    const cookies = await getSession().cookies.get({ url })
    return {
      Cookie: cookies.map((cookie) => `${cookie.name}=${cookie.value}`).join('; '),
      'User-Agent': HOSTER_BROWSER_USER_AGENT,
    }
  }

  /**
   * Apaga cópias que o app salvou e ficaram para trás (o app fechou no meio de um download).
   * Só mexe no que está no registro e confere o caminho atual na conta antes de apagar.
   */
  let orphansSwept = false
  async function sweepOrphanCopies(): Promise<void> {
    if (orphansSwept) return
    orphansSwept = true
    for (const copy of readTempCopies()) {
      try {
        await releaseCopy(copy.fsId)
      } catch (error) {
        logMain('terabox', 'Não consegui limpar uma cópia temporária antiga', error)
      }
    }
  }

  /** Salva o arquivo na conta (se ainda não estiver lá) e devolve o endereço de download com a sessão. */
  async function prepareFile(url: string, lease: string): Promise<Record<string, unknown>> {
    await ensureAuthenticated()
    await sweepOrphanCopies()
    const fileName = extractSyntheticFileName(url)
    const before = await accountSnapshot()
    const beforeIds = new Set(before.entries.map((entry) => entry.fsId))

    // 1) acha o arquivo no compartilhamento (nome, tamanho exato e fs_id)
    await loadSharePage(url, extractDir(url))
    const { items } = await readCurrentShareEntries()
    const files = items.filter((item) => !item.isDir)
    const wanted = fileName ? files.find((item) => item.filename === fileName) : files.length === 1 ? files[0] : undefined
    if (!wanted?.fsId) {
      throw new Error(
        fileName
          ? `O arquivo "${fileName}" não está mais nesta pasta compartilhada do TeraBox.`
          : 'Não consegui identificar qual arquivo baixar neste link do TeraBox.'
      )
    }
    const wantedSize = wanted.size ?? 0

    // 2) já existe uma cópia igual na conta? usa (e não apaga depois: não é nossa)
    let entry: AccountEntry | undefined = before.entries.find(
      (item) => !item.isDir && item.name === wanted.filename && item.size === wantedSize
    )
    let owned = false
    if (!entry) {
      if (before.total > 0 && before.used + wantedSize > before.total) {
        throw new Error(
          `Sem espaço na conta do TeraBox para salvar "${wanted.filename}" (precisa de ${wantedSize} bytes; livres ${Math.max(0, before.total - before.used)}).`
        )
      }
      if (!(await selectOnlyShareFile(wanted.fsId))) {
        throw new Error(`O TeraBox não selecionou o arquivo "${wanted.filename}".`)
      }
      await clickSaveAndWait()
      const after = await accountSnapshot()
      entry = after.entries.find(
        (item) => !beforeIds.has(item.fsId) && !item.isDir && item.size === wantedSize && item.name.startsWith(wanted.filename.replace(/\.[^.]*$/, ''))
      )
      if (!entry) {
        throw new Error('O TeraBox disse que salvou, mas a cópia não apareceu na conta.')
      }
      owned = true
      rememberTempCopy({ lease, fsId: entry.fsId, path: entry.path, name: entry.name, size: entry.size, savedAt: new Date().toISOString() })
    }

    // 3) endereço de download e sessão
    try {
      await openAccountPage()
      const signHelper = customBase64.toString()
      const link = (await getWindow().webContents.executeJavaScript(dlinkScript(entry.fsId, signHelper), true)) as
        | { ok: boolean; dlink?: string; error?: string }
        | null
      if (!link?.ok || !link.dlink) {
        throw new Error(`O TeraBox não retornou o link de download (${link?.error ?? 'sem resposta'}).`)
      }
      return {
        url: link.dlink,
        headers: await downloadHeaders(link.dlink),
        size: entry.size,
        filename: wanted.filename,
        fsId: entry.fsId,
        owned,
      }
    } catch (error) {
      if (owned) {
        await releaseCopy(entry.fsId).catch((cleanupError) =>
          logMain('terabox', 'Falha ao limpar a cópia depois de erro', cleanupError)
        )
      }
      throw error
    }
  }

  /** Apaga as cópias de uma tentativa de download (o motor chama no fim, inclusive se desistiu). */
  async function releaseLease(lease: string): Promise<{ released: number }> {
    let released = 0
    for (const copy of readTempCopies().filter((item) => item.lease === lease)) {
      if ((await releaseCopy(copy.fsId)).released) released++
    }
    return { released }
  }

  /** Apaga da conta a cópia temporária que o app criou. Cópias fora do registro nunca são tocadas. */
  async function releaseCopy(fsId: string): Promise<{ released: boolean }> {
    const copy = readTempCopies().find((item) => item.fsId === fsId)
    if (!copy) return { released: false }
    const snapshot = await accountSnapshot()
    const current = snapshot.entries.find((item) => item.fsId === fsId)
    if (!current) {
      forgetTempCopy(fsId) // já não está lá
      return { released: true }
    }
    if (current.size !== copy.size || current.isDir) {
      forgetTempCopy(fsId) // o mesmo fs_id não é mais o nosso arquivo: não apaga
      return { released: false }
    }
    const result = (await getWindow().webContents.executeJavaScript(deleteScript(current.path), true)) as
      | { ok: boolean; error?: string }
      | null
    if (!result?.ok) {
      throw new Error(`O TeraBox recusou apagar a cópia temporária (${result?.error ?? 'sem resposta'}).`)
    }
    forgetTempCopy(fsId)
    return { released: true }
  }

  async function login(params: Record<string, string>): Promise<boolean> {
    const current = currentAccount()
    const email = params.email?.trim() || current?.email || ''
    const password = params.password || current?.password || ''
    if (!email || !password) {
      throw new Error('Informe e-mail e senha do TeraBox para validar a conta.')
    }
    persistAccount({
      email,
      password,
      cookies: current?.cookies ?? [],
      verifiedAt: current?.verifiedAt,
    })
    await ensureAuthenticated()
    return true
  }

  async function logout(): Promise<boolean> {
    await getSession().clearStorageData({
      storages: ['cookies', 'localstorage', 'serviceworkers', 'cachestorage', 'indexdb'],
    })
    if (helperWindow && !helperWindow.isDestroyed()) {
      helperWindow.close()
    }
    helperWindow = null
    persistAccount(null)
    return true
  }

  async function isLoggedIn(): Promise<boolean> {
    const account = currentAccount()
    if (account?.verifiedAt && account.email) {
      return true
    }
    return sessionLooksAuthenticated()
  }

  function accountInfo(): { email: string; verifiedAt?: string } | null {
    const account = currentAccount()
    if (!account?.email) {
      return null
    }
    return {
      email: account.email,
      verifiedAt: account.verifiedAt,
    }
  }

  async function handleAction(body: Record<string, unknown>): Promise<unknown> {
    if (body.action === 'terabox_file_info') {
      const url = typeof body.url === 'string' ? body.url : ''
      if (!url) {
        throw new Error('Ação do TeraBox sem URL para leitura de pasta/arquivo.')
      }
      return serialized(() => getFileInfo(url))
    }

    if (body.action === 'terabox_prepare_file') {
      const url = typeof body.url === 'string' ? body.url : ''
      const lease = typeof body.lease === 'string' ? body.lease : ''
      if (!url || !lease) {
        throw new Error('Ação do TeraBox sem URL ou sem lease do arquivo.')
      }
      return serialized(() => prepareFile(url, lease))
    }

    if (body.action === 'terabox_release_file') {
      const lease = typeof body.lease === 'string' ? body.lease : ''
      if (!lease) {
        throw new Error('Ação do TeraBox sem o lease da cópia a apagar.')
      }
      return serialized(() => releaseLease(lease))
    }

    throw new Error('Ação do proxy TeraBox não suportada.')
  }

  return {
    accountInfo,
    handleAction,
    isLoggedIn,
    login,
    logout,
  }
}
