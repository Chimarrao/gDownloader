<template>
  <div class="link-grabber">
    <LinkInputPanel
      v-model="urlsInput"
      :compact="rows.length > 0"
      @resize="autoResize"
      @imported-links="appendImportedLinks"
      @imported-hashes="appendImportedHashes"
      @import-error="showImportError"
      @pick-torrent-file="pickTorrentFile"
    />

    <div v-if="rows.length > 0" class="global-destination">
      <div>
        <span>Pasta para novos downloads</span>
        <strong :title="globalDestDir">{{ globalDestDir || defaultOutputDir() }}</strong>
      </div>
      <div class="global-destination-actions">
        <button type="button" class="destination-btn" @click="chooseGlobalDestination">
          Escolher pasta
        </button>
        <button type="button" class="destination-btn" @click="applyGlobalDestinationToRows">
          Aplicar a todos
        </button>
      </div>
    </div>

    <CapturedResultsPanel
      v-if="rows.length > 0"
      :rows="rows"
      :all-selectable-checked="allSelectableChecked"
      :some-selectable-checked="someSelectableChecked"
      :selected-count="selectedCount"
      :available-count="availableCount"
      :online-count="onlineCount"
      :offline-count="offlineCount"
      :folder-count="folderCount"
      :file-count="fileCount"
      :duplicate-count="duplicateCount"
      :error-count="errorCount"
      :is-row-checked="isRowChecked"
      :is-row-indeterminate="isRowIndeterminate"
      :row-selectable-unit-count="rowSelectableUnitCount"
      :supports-child-selection="supportsChildSelection"
      :child-nodes="childNodes"
      :folder-node-selectable-count="folderNodeSelectableCount"
      :folder-node-selected-count="folderNodeSelectedCount"
      :is-folder-node-checked="isFolderNodeChecked"
      :is-folder-node-indeterminate="isFolderNodeIndeterminate"
      :fmt-bytes="fmtBytes"
      :truncate-url="truncateUrl"
      :row-preview-group="rowPreviewGroup"
      :joinable-groups-for="joinableGroupsFor"
      @toggle-all="toggleAllChecked"
      @toggle-row="toggleRowChecked"
      @toggle-child="toggleChildChecked"
      @toggle-folder-node="toggleFolderNodeChecked"
      @set-row-selection="setRowSelectionChecked"
      @select-youtube-format="selectYouTubeFormat"
      @update-youtube-option="updateYouTubeOption"
      @update-tor-required="updateTorRequired"
      @toggle-expanded="toggleExpanded"
      @choose-destination="chooseRowDestination"
      @rename-row="onRenameRow"
      @filtered-change="visibleFilteredUrls = new Set($event)"
      @remove-from-group="removeFromGroup"
      @add-to-group="({ row, groupKey }) => addToGroup(row, groupKey)"
    />

    <p v-if="capacityShortfall > 0" class="capacity-warn">
      <i class="pi pi-exclamation-triangle"></i>
      Os downloads selecionados somam {{ fmtBytes(totalSelectedBytes) }} e podem não caber no disco — faltam ~{{ fmtBytes(capacityShortfall) }} de espaço livre.
    </p>

    <p v-if="automationStatus" class="info-msg">
      <i class="pi pi-spin pi-spinner"></i>
      {{ automationStatus }}
    </p>
    <p v-if="lastError" class="error-msg">
      <i class="pi pi-exclamation-triangle"></i>
      {{ lastError }}
    </p>

    <div ref="actionsRef">
      <LinkGrabberActionsBar
        :disable-clear="!urlsInput.trim() && rows.length === 0"
        :disable-add="selectedCount === 0 || adding"
        :adding="adding"
        :selected-count="selectedCount"
        :add-button-label="addButtonLabel"
        @clear="clear"
        @add="addAll"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, toRaw, watch } from 'vue'
import type { AppSettingsSnapshot, ExpectedHash, FileInfo } from '../../../shared/types'
import { useI18n } from '../i18n'
import { buildChildTree, flattenChildTree, type DerivedChildNode } from '../utils/child-tree'
import { formatBytes } from '../utils/format'
import { createHostLimiter } from '../utils/host-limiter'
import {
  isMagnetUri,
  isTorrentFileUri,
  packageGroupName,
  parseUrls as parseCapturedUrls,
  torrentFilePath,
  torrentFileUriFromPath,
  truncateUrl as shortenUrl,
} from '../utils/link-grabber'
import CapturedResultsPanel from './CapturedResultsPanel.vue'
import LinkInputPanel from './LinkInputPanel.vue'
import LinkGrabberActionsBar from './LinkGrabberActionsBar.vue'
import type { CapturedRow, ModuleSummary, PreviewGroup, RowFileInfo, SelectableChild } from './link-grabber-model'

const props = defineProps<{
  incomingUrl?: string
}>()

const emit = defineEmits<{
  (e: 'added'): void
  (e: 'adding-urls', count: number): void
}>()
const { t } = useI18n()

const urlsInput = ref('')
const rows = ref<CapturedRow[]>([])
const visibleFilteredUrls = ref<Set<string> | null>(null)
const adding = ref(false)
const lastError = ref('')
const detectToken = ref(0)
const selectAllIntent = ref(true)
const actionsRef = ref<HTMLElement | null>(null)
const addQueueDone = ref(0)
const addQueueTotal = ref(0)
const expectedHashesByFilename = ref<Record<string, ExpectedHash>>({})
const currentSettings = ref<AppSettingsSnapshot | null>(null)
const globalDestDir = ref('')
let detectTimer: number | null = null
const childNodeCache = new WeakMap<SelectableChild[], DerivedChildNode<SelectableChild>[]>()
const selectableChildrenCache = new WeakMap<SelectableChild[], SelectableChild[]>()
const nodeSelectableChildrenCache = new WeakMap<DerivedChildNode<SelectableChild>, SelectableChild[]>()

interface QueueEntry {
  url: string
  module: ModuleSummary
  title: string
  size: number
  sourceLabel: string
  destDir: string
  selectedChildren?: string[]
  expectedHash?: ExpectedHash
  filename?: string
  torRequired?: boolean
}

const selectableRows = computed(() => rows.value.filter((row) => rowSelectableUnitCount(row) > 0))
const selectedEntries = computed<QueueEntry[]>(() => {
  const entries: QueueEntry[] = []

  for (const row of rows.value) {
    if (visibleFilteredUrls.value && !visibleFilteredUrls.value.has(row.url)) {
      continue
    }
    // Falta de espaço em disco é só um aviso, não bloqueia o download — o
    // usuário pode querer baixar mesmo assim (ex.: vai liberar espaço depois,
    // ou vai mudar a pasta de destino manualmente antes de terminar).
    const blockingError = row.error && row.availability !== 'no-space'
    if (!row.module || row.loading || blockingError || !row.info) {
      continue
    }

    if (supportsChildSelection(row)) {
      const children = selectableChildren(row)
      const chosen = children.filter((child) => child.selected !== false)
      if (chosen.length === 0) {
        continue
      }

      if (isYouTubeFormatRow(row)) {
        const child = chosen[0]
        entries.push({
          url: row.url,
          module: row.module,
          title: row.info.name,
          size: child.size || row.info.size,
          sourceLabel: row.module.name,
          destDir: row.destDir || defaultOutputDir(),
          selectedChildren: [buildYouTubeSelectionUrl(row, child)]
            .filter((sourceUrl): sourceUrl is string => !!sourceUrl),
          expectedHash: row.expectedHash,
          filename: row.customName,
          torRequired: row.torRequired,
        })
        continue
      }

      if (chosen.length === children.length) {
        entries.push({
          url: row.url,
          module: row.module,
          title: row.info.name,
          size: row.info.size,
          sourceLabel: row.module.name,
          destDir: row.destDir || defaultOutputDir(),
          expectedHash: row.expectedHash,
          filename: row.customName,
          torRequired: row.torRequired,
        })
        continue
      }

      entries.push({
        url: row.url,
        module: row.module,
        title: row.info.name,
        size: chosen.reduce((sum, child) => sum + child.size, 0),
        sourceLabel: row.module.name,
        destDir: row.destDir || defaultOutputDir(),
        selectedChildren: chosen
          .map((child) => child.sourceUrl)
          .filter((sourceUrl): sourceUrl is string => !!sourceUrl),
        expectedHash: row.expectedHash,
        filename: row.customName,
        torRequired: row.torRequired,
      })
      continue
    }

    if (row.selected) {
      entries.push({
        url: row.url,
        module: row.module,
        title: row.info.name,
        size: row.info.size,
        sourceLabel: row.module.name,
        destDir: row.destDir || defaultOutputDir(),
        expectedHash: row.expectedHash,
        filename: row.customName,
        torRequired: row.torRequired,
      })
    }
  }

  return entries
})
// Conta UNIDADES selecionadas (arquivos, contando cada filho de pasta), igual ao
// `availableCount` — antes contava "entries" (pasta = 1), então "1 selecionado ·
// 5 disponíveis" aparecia inconsistente. Agora "5 selecionados · 5 disponíveis".
const selectedCount = computed(() =>
  rows.value.reduce((sum, row) => sum + rowSelectedUnitCount(row), 0),
)
// Espaço em disco livre na pasta de destino padrão (mesmo cálculo da barra do topo),
// usado para avisar se o TOTAL selecionado não cabe (A1 parte 2).
// Espaço livre POR DISCO DE DESTINO: cada download pode ir para uma pasta/disco
// diferente (ex.: /Volumes/YUMI), então o aviso considera o disco real de cada um,
// não apenas o diretório de saída global.
const captureDiskFreeByDir = ref<Record<string, number>>({})
// Token de sequência: com 20+ links resolvendo em paralelo (4 workers), cada
// linha que termina disparava um novo refreshCaptureDiskFree() — chamadas de
// IPC concorrentes podiam voltar fora de ordem e uma resposta MAIS VELHA
// sobrescrevia uma mais nova, fazendo o aviso de "espaço insuficiente" piscar
// ligado/desligado sem parar até o lote inteiro terminar de carregar. Só a
// chamada mais recente pode gravar o resultado.
let diskFreeToken = 0
async function refreshCaptureDiskFree(): Promise<void> {
  const token = ++diskFreeToken
  const dirs = new Set<string>()
  for (const entry of selectedEntries.value) {
    dirs.add(entry.destDir || defaultOutputDir())
  }
  if (dirs.size === 0) {
    const settings = currentSettings.value ?? (await window.api.settings.load().catch(() => null))
    dirs.add(settings?.outputDir || defaultOutputDir())
  }
  const next: Record<string, number> = {}
  await Promise.all(
    [...dirs].map(async (dir) => {
      const disk = await window.api.system.diskSpace(dir).catch(() => null)
      next[dir] = disk?.freeBytes ?? 0
    }),
  )
  if (token !== diskFreeToken) return
  captureDiskFreeByDir.value = next
}
const totalSelectedBytes = computed(() =>
  selectedEntries.value.reduce((sum, entry) => sum + (entry.size || 0), 0),
)
// Agrupa o que foi selecionado por disco de destino e soma o que falta em cada um.
const capacityShortfall = computed(() => {
  const neededByDir: Record<string, number> = {}
  for (const entry of selectedEntries.value) {
    const dir = entry.destDir || defaultOutputDir()
    neededByDir[dir] = (neededByDir[dir] ?? 0) + (entry.size || 0)
  }
  let shortfall = 0
  for (const [dir, needed] of Object.entries(neededByDir)) {
    const free = captureDiskFreeByDir.value[dir] ?? 0
    if (free > 0 && needed > free) shortfall += needed - free
  }
  return shortfall
})
let diskFreeDebounceTimer: number | null = null
watch(
  () => selectedEntries.value.map((entry) => `${entry.destDir}:${entry.size}`).join('|'),
  () => {
    if (diskFreeDebounceTimer !== null) window.clearTimeout(diskFreeDebounceTimer)
    diskFreeDebounceTimer = window.setTimeout(() => void refreshCaptureDiskFree(), 250)
  },
)
const availableCount = computed(() => rows.value.reduce((sum, row) => sum + rowSelectableUnitCount(row), 0))
const selectedUnitCount = computed(() => rows.value.reduce((sum, row) => sum + rowSelectedUnitCount(row), 0))
const allSelectableChecked = computed(() => availableCount.value > 0 && selectedUnitCount.value === availableCount.value)
const someSelectableChecked = computed(() => selectedUnitCount.value > 0)
const onlineCount = computed(() => rows.value.filter((row) => row.availability === 'online').length)
const offlineCount = computed(() => rows.value.filter((row) => row.availability === 'offline').length)
const errorCount = computed(() => rows.value.filter((row) => !!row.error).length)
const folderCount = computed(() => rows.value.filter((row) => row.info?.isFolder).length)
const fileCount = computed(() => rows.value.filter((row) => row.info && !row.info.isFolder).length)
const duplicateCount = computed(() => rows.value.filter((row) => row.sourceUrls.length > 1).length)
const addButtonLabel = computed(() => {
  if (!adding.value) {
    return `${t('linkGrabberAddSelected')} ${selectedCount.value} ${t('linkGrabberSelectedSuffix')}`
  }
  const total = addQueueTotal.value || selectedEntries.value.length
  return `${t('linkGrabberQueueing')} ${Math.min(addQueueDone.value, total)}/${total}`
})

onMounted(async () => {
  currentSettings.value = await window.api.settings.load().catch(() => null)
  globalDestDir.value = defaultOutputDir()
  void refreshCaptureDiskFree()
  for (const row of rows.value) {
    row.destDir ||= defaultOutputDir()
  }
  // Recarrega os links colados antes de um restart (persistidos no SQLite via
  // Go) — a própria atribuição abaixo dispara o watch(urlsInput) existente e
  // resolve os providers normalmente, sem baixar nada.
  restoringCaptureState = true
  const persisted = await window.api.captureState.load().catch(() => '')
  if (persisted) {
    urlsInput.value = persisted
  }
  restoringCaptureState = false
})

// Evita um save→load→save espúrio enquanto o texto persistido ainda está
// sendo aplicado de volta no textarea no mount.
let restoringCaptureState = false
let captureStateSaveTimer: number | null = null
watch(urlsInput, (text) => {
  if (restoringCaptureState) return
  if (captureStateSaveTimer !== null) window.clearTimeout(captureStateSaveTimer)
  captureStateSaveTimer = window.setTimeout(() => {
    void window.api.captureState.save(text)
  }, 400)
})

onUnmounted(() => {
  if (detectTimer !== null) {
    window.clearTimeout(detectTimer)
    detectTimer = null
  }
})

watch(urlsInput, () => {
  if (detectTimer !== null) {
    window.clearTimeout(detectTimer)
  }
  detectTimer = window.setTimeout(() => {
    void detectProviders()
  }, 220)
})

watch(
  () => props.incomingUrl,
  (url) => {
    if (!url) return
    appendImportedLinks(parseUrls(url))
  }
)

watch(
  () => rows.value.every((r) => !r.loading),
  (allDone) => {
    if (allDone && rows.value.length > 0) {
      nextTick(() => actionsRef.value?.scrollIntoView({ behavior: 'smooth', block: 'nearest' }))
    }
  }
)

function parseUrls(text: string): string[] {
  return parseCapturedUrls(text)
}

function appendImportedLinks(urls: string[]): void {
  const currentUrls = new Set(parseUrls(urlsInput.value))
  const uniqueUrls = urls.filter((url) => !currentUrls.has(url))
  if (uniqueUrls.length === 0) {
    lastError.value = ''
    return
  }
  const current = urlsInput.value.trim()
  const imported = uniqueUrls.join('\n')
  urlsInput.value = current ? `${current}\n${imported}` : imported
  lastError.value = ''
}

function showImportError(message: string): void {
  lastError.value = message
}

async function pickTorrentFile(): Promise<void> {
  const path = await window.api.torrents.pickTorrentFile().catch(() => null)
  if (!path) return
  appendImportedLinks([torrentFileUriFromPath(path)])
}

/// Quantas consultas de nome/tamanho podem ficar em andamento ao mesmo tempo no MESMO site.
/// Muitos links do mesmo site não podem ser consultados todos de uma vez (o site bloqueia).
const LOOKUP_PER_HOST = 4
/// Quantos links são tratados em paralelo no total (sites diferentes andam juntos).
const LOOKUP_WORKERS = 12
/// De quanto em quanto tempo a tela recebe os links já lidos (em lote) durante a leitura.
const ROW_FLUSH_MS = 300
const lookupLimiter = createHostLimiter(() => LOOKUP_PER_HOST)

function hostOf(url: string): string {
  try {
    return new URL(url).hostname
  } catch {
    return url
  }
}

function nextFrame(): Promise<void> {
  return new Promise((resolve) => {
    window.requestAnimationFrame(() => resolve())
  })
}

// ── Automação ao capturar (Configurações → Automação) ───────────
// Guarda o que cada link virou, para o script/comando não rodar de novo a cada digitação/colagem.
const captureAutomationCache = new Map<string, string[]>()
const automationStatus = ref('')

/// Passa os links pelo script/comando do usuário (se configurado) e devolve a lista final.
async function applyCaptureAutomation(urls: string[], token: number): Promise<string[]> {
  const settings = await window.api.settings.load().catch(() => null)
  currentSettings.value = settings ?? currentSettings.value
  if (!settings || !settings.captureAction || settings.captureAction === 'none') return urls

  const fresh = urls.filter((url) => !captureAutomationCache.has(url))
  if (fresh.length > 0) {
    automationStatus.value = `Tratando ${fresh.length} link(s) com a sua automação…`
    try {
      const processed = await window.api.automation.processLinks(fresh)
      for (const [original, result] of processed.mapping) captureAutomationCache.set(original, result)
      if (token === detectToken.value && processed.messages.length > 0) {
        lastError.value = processed.messages.slice(0, 3).join('\n')
      }
    } catch (error) {
      lastError.value = error instanceof Error ? error.message : String(error)
      for (const url of fresh) captureAutomationCache.set(url, [url])
    }
    if (token === detectToken.value) automationStatus.value = ''
  }
  const finalLinks: string[] = []
  const seen = new Set<string>()
  for (const url of urls) {
    for (const result of captureAutomationCache.get(url) ?? [url]) {
      if (!seen.has(result)) {
        seen.add(result)
        finalLinks.push(result)
      }
    }
  }
  return finalLinks
}

async function detectProviders(): Promise<void> {
  const token = ++detectToken.value
  selectAllIntent.value = true
  lastError.value = ''
  let urls = parseUrls(urlsInput.value)

  if (urls.length === 0) {
    rows.value = []
    automationStatus.value = ''
    return
  }
  urls = await applyCaptureAutomation(urls, token)
  if (token !== detectToken.value) return
  if (urls.length === 0) {
    rows.value = []
    return
  }

  rows.value = urls.map((url) => ({
    url,
    displayName: truncateUrl(url),
    module: null,
    info: null,
    loading: true,
    error: '',
    availability: 'checking',
    cachedInfo: false,
    selected: true,
    expanded: false,
    sourceUrls: [url],
    sourceLabels: [],
    destDir: defaultOutputDir(),
    expectedHash: expectedHashFromUrl(url),
    youtubeOutputFormat: defaultYouTubeOutputFormat(),
    youtubeDownloadThumbnail: false,
    youtubeDownloadSubtitles: false,
    youtubeMultiAudio: false,
    youtubeSplitChapters: false,
    youtubeDownloadPack: false,
    youtubeSubLangs: '',
    torRequired: false,
  }))

  // Durante a leitura, cada link é atualizado no objeto CRU (sem reatividade) e a tela é avisada em
  // lotes (ROW_FLUSH_MS). Com milhares de links, cada atualização reativa refazia todas as contagens
  // e agrupamentos da tela: era o que travava o Capturador.
  const rawRows = toRaw(rows.value)
  let flushTimer: number | null = null
  const flushRows = (): void => {
    flushTimer = null
    if (token === detectToken.value) rows.value = rawRows.slice()
  }
  const scheduleFlush = (): void => {
    if (flushTimer === null) flushTimer = window.setTimeout(flushRows, ROW_FLUSH_MS)
  }

  const queue = rawRows.map((_, index) => index)
  let processed = 0
  const workerCount = Math.min(LOOKUP_WORKERS, queue.length)
  let lastYieldAt = performance.now()

  const worker = async (): Promise<void> => {
    while (queue.length > 0) {
      const index = queue.shift()
      if (typeof index !== 'number') {
        return
      }

      const row = rawRows[index]
      if (!row) {
        continue
      }

      if (isMagnetUri(row.url) || isTorrentFileUri(row.url)) {
        row.module = { id: 'torrent', name: 'Torrent', icon: 'pi-share-alt', color: '#8b5cf6' }
        row.info = { name: row.displayName, size: 0, isFolder: false }
        row.loading = false
        row.selected = true
        row.availability = 'online'
        processed += 1
        scheduleFlush()
        continue
      }

      try {
        const module = await window.api.modules.detect(row.url)
        if (token !== detectToken.value) return
        row.module = module

        if (!module) {
          row.loading = false
          row.error = t('linkGrabberUnsupportedServer')
          row.availability = 'unknown'
          row.selected = false
          // continue (não return): um link sem suporte não pode encerrar este trabalhador, senão
          // com muitos links assim a fila ficava sem quem a processasse.
          continue
        }

        const cached = await window.api.modules.cachedFileInfo(module.id, row.url).catch(() => null)
        if (token !== detectToken.value) return

        if (cached) {
          row.info = hydrateInfoForSelection(cached)
          row.displayName = cached.name
          applyExpectedHash(row)
          normalizeProviderSelection(row)
          row.cachedInfo = true
          row.availability = 'checking'
          await applyDiskAvailability(row)
        }

        try {
          const releaseSlot = await lookupLimiter.acquire(`${module.id}|${hostOf(row.url)}`)
          let info: Awaited<ReturnType<typeof window.api.modules.fileInfo>>
          try {
            info = await window.api.modules.fileInfo(module.id, row.url)
          } finally {
            releaseSlot()
          }
          if (token !== detectToken.value) return
          row.info = hydrateInfoForSelection(info)
          row.displayName = info.name
          applyExpectedHash(row)
          normalizeProviderSelection(row)
          row.loading = false
          if (!selectAllIntent.value) {
            setRowSelection(row, false)
          } else {
            row.selected = isRowChecked(row)
          }
          row.availability = 'online'
          row.cachedInfo = false
          row.error = ''
          await applyDiskAvailability(row)
        } catch (error) {
          if (token !== detectToken.value) return
          row.loading = false
          row.selected = false
          row.availability = cached ? 'offline' : 'unknown'
          row.error = error instanceof Error ? error.message : String(error)
          if (!cached) {
            throw error
          }
        }
      } catch (error) {
        if (token !== detectToken.value) return
        row.loading = false
        row.selected = false
        row.error = error instanceof Error ? error.message : String(error)
        row.availability = row.info ? 'offline' : 'unknown'
      } finally {
        processed += 1
        scheduleFlush()
        // Deixa a tela redesenhar a cada ~40 ms de trabalho. Antes era a cada 3 links, o que com
        // milhares de links gastava a maior parte do tempo esperando quadros.
        if (performance.now() - lastYieldAt > 40) {
          await nextFrame()
          lastYieldAt = performance.now()
        }
      }
    }
  }

  await Promise.all(Array.from({ length: workerCount }, () => worker()))

  if (flushTimer !== null) {
    window.clearTimeout(flushTimer)
    flushTimer = null
  }
  if (token === detectToken.value) {
    rows.value = groupDuplicateRows(rawRows)
    void refreshKnownStatus(token)
  }
}

/// Marca as linhas cuja URL já está na fila ou no histórico de concluídos e as
/// desmarca por padrão, para o usuário não re-adicionar sem querer (badge "já
/// baixado"/"na fila"). O backend também deduplica na adição como rede de segurança.
async function refreshKnownStatus(token?: number): Promise<void> {
  const activeToken = token ?? detectToken.value
  const allUrls = Array.from(new Set(rows.value.flatMap((row) => row.sourceUrls)))
  if (allUrls.length === 0) return
  const known = await window.api.downloads.checkKnownUrls(allUrls)
  if (activeToken !== detectToken.value) return
  for (const row of rows.value) {
    const hit = row.sourceUrls.map((url) => known[url]).find(Boolean)
    if (hit) {
      row.alreadyKnown = hit.location === 'history' ? 'history' : 'queue'
      setRowSelection(row, false)
      row.selected = false
    } else {
      row.alreadyKnown = undefined
    }
  }
}

function sanitizeFolderName(name: string): string {
  return (
    name
      // eslint-disable-next-line no-control-regex
      .replace(/[<>:"/\\|?*\x00-\x1F]/g, '')
      .replace(/\s+/g, ' ')
      .trim() || 'pacote'
  )
}

interface AutoPackageGroup {
  name: string
  entries: QueueEntry[]
}

function effectiveRowName(row: CapturedRow): string {
  return row.customName || row.info?.name || row.displayName
}

// Nome-base + chave de agrupamento (minúscula) de UMA linha, já considerando
// ajuste manual do usuário (ver CapturedRow.manualGroupKey): null = removido
// do grupo de propósito; string = colocado manualmente num grupo existente;
// undefined = segue a detecção automática por nome-base (packageGroupName).
function autoGroupBaseName(row: CapturedRow): string {
  return packageGroupName(effectiveRowName(row))
}
function rowGroupKey(row: CapturedRow): string | null {
  if (row.manualGroupKey === null) return null
  if (typeof row.manualGroupKey === 'string') return row.manualGroupKey
  const base = autoGroupBaseName(row)
  return base.length >= 4 ? base.toLowerCase() : null
}

// Prévia do agrupamento automático já na tela de Captura (antes de "Adicionar"),
// pra o usuário poder tirar/colocar linhas do grupo antes de mandar pra fila —
// a MESMA chave/nome aqui é usada depois em computeAutoPackageGroups() pra criar
// o pacote de verdade, então o que o usuário vê aqui é exatamente o que vai ser
// criado.
const previewGroups = computed<PreviewGroup[]>(() => {
  const displayNames = new Map<string, string>()
  for (const row of rows.value) {
    if (row.manualGroupKey !== undefined) continue
    const base = autoGroupBaseName(row)
    if (base.length < 4) continue
    const key = base.toLowerCase()
    if (!displayNames.has(key)) displayNames.set(key, sanitizeFolderName(base))
  }

  const groups = new Map<string, PreviewGroup>()
  for (const row of rows.value) {
    const key = rowGroupKey(row)
    if (!key) continue
    const group = groups.get(key)
    if (group) group.rows.push(row)
    else groups.set(key, { key, name: displayNames.get(key) ?? sanitizeFolderName(key), rows: [row] })
  }
  return [...groups.values()].filter((group) => group.rows.length >= 2)
})
const previewGroupByKey = computed(() => new Map(previewGroups.value.map((group) => [group.key, group])))
// Linha faz parte de algum grupo com 2+ membros (a "prévia" real)?
function rowPreviewGroup(row: CapturedRow): PreviewGroup | null {
  const key = rowGroupKey(row)
  return key ? previewGroupByKey.value.get(key) ?? null : null
}
// Grupos que esta linha PODERIA entrar manualmente (todo grupo existente do
// qual ela ainda não é membro) — usado pelo botão "Adicionar ao grupo".
function joinableGroupsFor(row: CapturedRow): PreviewGroup[] {
  const current = rowPreviewGroup(row)
  return previewGroups.value.filter((group) => group !== current)
}
function removeFromGroup(row: CapturedRow): void {
  row.manualGroupKey = null
}
function addToGroup(row: CapturedRow, groupKey: string): void {
  row.manualGroupKey = groupKey
}

// Agrupa por nome-base de modo case-insensitive, respeitando o ajuste manual
// feito na prévia da Captura. Isso também cobre pastas Mega cujo nome é igual
// (por exemplo "fugindo", "Fugindo") e que não têm sufixo multipart no título.
function computeAutoPackageGroups(entries: QueueEntry[]): Map<string, AutoPackageGroup> {
  const rowsByUrl = new Map(rows.value.map((row) => [row.url, row]))
  const groups = new Map<string, AutoPackageGroup>()
  for (const entry of entries) {
    const row = rowsByUrl.get(entry.url)
    const key = row ? rowGroupKey(row) : null
    if (!key) continue
    const name = row ? (previewGroupByKey.value.get(key)?.name ?? sanitizeFolderName(autoGroupBaseName(row))) : sanitizeFolderName(key)
    const group = groups.get(key)
    if (group) group.entries.push(entry)
    else groups.set(key, { name, entries: [entry] })
  }
  for (const [key, group] of groups) {
    if (group.entries.length < 2) groups.delete(key)
  }
  return groups
}

// Mapeia cada entrada para a SUBPASTA comum quando 2+ arquivos compartilham o
// mesmo nome-base. Entradas sem grupo (ou grupo de 1) mantêm o destino original.
function computeGroupDestinations(entries: QueueEntry[]): Map<QueueEntry, string> {
  const groups = computeAutoPackageGroups(entries)
  const dest = new Map<QueueEntry, string>()
  for (const group of groups.values()) {
    for (const entry of group.entries) {
      dest.set(entry, `${entry.destDir.replace(/[/\\]+$/, '')}/${group.name}`)
    }
  }
  return dest
}

async function addAll(): Promise<void> {
  if (selectedEntries.value.length === 0 || adding.value) return
  const entries = [...selectedEntries.value]
  adding.value = true
  addQueueDone.value = 0
  addQueueTotal.value = entries.length
  lastError.value = ''
  let addedCount = 0
  emit('adding-urls', entries.length)
  emit('added')
  const current = await window.api.settings.load().catch(() => null)
  currentSettings.value = current

  // Agrupamento automático: além da subpasta, criamos um pacote real, visível
  // no filtro da fila. Assim conjuntos vindos de vários links Mega não parecem
  // downloads independentes.
  const destByEntry = computeGroupDestinations(entries)
  const packageByEntry = new Map<QueueEntry, string>()
  for (const group of computeAutoPackageGroups(entries).values()) {
    try {
      const pkg = await window.api.packages.create({
        name: group.name,
        destDirOverride: destByEntry.get(group.entries[0]) ?? group.entries[0].destDir,
        comment: 'Agrupado automaticamente por nome do arquivo',
      })
      for (const entry of group.entries) packageByEntry.set(entry, pkg.id)
    } catch (err) {
      // Falha de pacote não deve impedir que os downloads sejam colocados na fila.
      console.warn('Não foi possível criar pacote automático', group.name, err)
    }
  }

  for (const entry of entries) {
    try {
      if (entry.module.id === 'torrent') {
        const source = isTorrentFileUri(entry.url) ? torrentFilePath(entry.url) : entry.url
        await window.api.torrents.add(source, destByEntry.get(entry) ?? entry.destDir, entry.torRequired ?? false)
        addedCount += 1
        addQueueDone.value = addedCount
        await nextFrame()
        continue
      }

      const download = await window.api.downloads.add(
        entry.url,
        entry.module.id,
        entry.title,
        entry.size,
        destByEntry.get(entry) ?? entry.destDir,
        entry.selectedChildren,
        entry.expectedHash,
        undefined,
        entry.filename,
        entry.torRequired
      )
      const packageId = packageByEntry.get(entry)
      if (packageId) {
        // Assign separado do add: uma falha aqui (transiente) não pode marcar
        // o item inteiro como "erro ao adicionar" — o download já foi criado
        // com sucesso, só o agrupamento no pacote que falhou. Uma retentativa
        // cobre o caso comum (corrida com a criação do pacote ainda não
        // visível pro assign na sequência imediata).
        try {
          await window.api.packages.assign(packageId, download.id)
        } catch {
          await window.api.packages.assign(packageId, download.id).catch((err) => {
            console.warn('Falha ao agrupar no pacote automático', download.id, packageId, err)
          })
        }
      }
      addedCount += 1
      addQueueDone.value = addedCount
      await nextFrame()
    } catch (err) {
      lastError.value = `${t('linkGrabberAddError')} ${truncateUrl(entry.url)} — ${err instanceof Error ? err.message : String(err)}`
    }
  }

  adding.value = false
  addQueueDone.value = 0
  addQueueTotal.value = 0
  // Fim do processo de adicionar: zera o skeleton de forma confiável, mesmo que
  // alguns links tenham sido duplicados/erro (aí o total não sobe e o skeleton
  // antigo ficava preso pra sempre).
  emit('adding-urls', 0)
  if (addedCount > 0) {
    // A lista de downloads busca de novo a fila e os pacotes: os grupos criados acima só existem no
    // servidor, e os eventos de progresso não carregam o pacote.
    window.dispatchEvent(new Event('gdownloader-queue-changed'))
    clear()
  }
}

// O espaço livre de uma pasta não muda de segundo a segundo: guarda a resposta por 5 s, para milhares
// de links com o mesmo destino não fazerem milhares de chamadas ao sistema.
const DISK_FREE_TTL_MS = 5000
const diskFreeCache = new Map<string, { at: number; value: Promise<{ freeBytes: number } | null> }>()

function diskFreeFor(dir: string): Promise<{ freeBytes: number } | null> {
  const hit = diskFreeCache.get(dir)
  if (hit && Date.now() - hit.at < DISK_FREE_TTL_MS) return hit.value
  const value = window.api.system.diskSpace(dir).catch(() => null)
  diskFreeCache.set(dir, { at: Date.now(), value })
  return value
}

async function applyDiskAvailability(row: CapturedRow): Promise<void> {
  const info = row.info
  if (!info || info.size <= 0) return
  const settings = currentSettings.value ?? await window.api.settings.load().catch(() => null)
  currentSettings.value = settings
  const outputDir = row.destDir || settings?.outputDir || '~/Downloads'
  const disk = await diskFreeFor(outputDir)
  if (!disk) return
  if (info.size > disk.freeBytes) {
    // Não desmarca e não bloqueia o download — é só um aviso. O usuário pode
    // querer baixar mesmo assim (vai liberar espaço depois, vai trocar a
    // pasta de destino, etc). Estado próprio (não 'offline'): o link/pasta
    // está acessível, só não cabe no disco agora — rotular como "offline" é
    // enganoso (sugere link quebrado quando na verdade é só falta de espaço).
    row.availability = 'no-space'
    row.error = `Espaço insuficiente em disco: precisa de ${fmtBytes(info.size)}, disponível ${fmtBytes(disk.freeBytes)}.`
  } else if (row.error.startsWith('Espaço insuficiente em disco')) {
    row.error = ''
    row.availability = 'online'
    row.selected = rowSelectableUnitCount(row) > 0
  }
}

function toggleAllChecked(checked: boolean): void {
  selectAllIntent.value = checked
  for (const row of selectableRows.value) {
    setRowSelection(row, checked)
  }
}

function clear(): void {
  urlsInput.value = ''
  rows.value = []
  lastError.value = ''
  expectedHashesByFilename.value = {}
}

function appendImportedHashes(hashes: Array<{ filename: string; value: string }>): void {
  const next = { ...expectedHashesByFilename.value }
  for (const item of hashes) {
    next[normalizeFilename(item.filename)] = {
      algorithm: 'crc32',
      value: item.value,
    }
  }
  expectedHashesByFilename.value = next
  for (const row of rows.value) {
    applyExpectedHash(row)
  }
  lastError.value = `${hashes.length} CRC32 importado(s) do .sfv`
}

function normalizeFilename(filename: string): string {
  return filename.trim().toLowerCase()
}

function expectedHashFromUrl(url: string): ExpectedHash | undefined {
  const fragment = url.split('#')[1] ?? ''
  for (const part of fragment.split('&')) {
    const [key, value] = part.split('=')
    const algorithm = key?.toLowerCase()
    if (!value || !['md5', 'sha1', 'sha256', 'crc32'].includes(algorithm)) {
      continue
    }
    const normalized = value.replace(/[^a-fA-F0-9]/g, '').toLowerCase()
    if (normalized) {
      return {
        algorithm: algorithm as ExpectedHash['algorithm'],
        value: normalized,
      }
    }
  }
  return undefined
}

function applyExpectedHash(row: CapturedRow): void {
  row.expectedHash = expectedHashFromUrl(row.url) ?? row.expectedHash
  const filename = row.info?.name ?? row.displayName
  const sfvHash = expectedHashesByFilename.value[normalizeFilename(filename)]
  if (sfvHash) {
    row.expectedHash = sfvHash
  }
}

function autoResize(event: Event): void {
  const el = event.target as HTMLTextAreaElement
  el.style.height = 'auto'
  el.style.height = Math.min(el.scrollHeight, 200) + 'px'
}

function groupDuplicateRows(inputRows: CapturedRow[]): CapturedRow[] {
  const grouped = new Map<string, CapturedRow>()

  for (const row of inputRows) {
    const info = row.info
    // Pastas com o mesmo nome e tamanho mas ARQUIVOS diferentes (ex.: as partes de um download no
    // Mega, todas chamadas "um") não são duplicadas: o conteúdo entra na chave.
    const content = info?.children?.length
      ? info.children.map((child) => child.sourceUrl ?? `${child.path ?? child.filename}:${child.size}`).sort().join('|')
      : ''
    const key = info
      ? `${(info.name ?? row.displayName).toLowerCase()}::${info.size}::${info.isFolder ? 'folder' : 'file'}::${content}`
      : `url::${row.url}`

    const existing = grouped.get(key)
    const sourceLabel = row.module?.name ?? t('linkGrabberUnsupported')

    if (!existing) {
      grouped.set(key, {
        ...row,
        sourceUrls: [row.url],
        sourceLabels: [sourceLabel],
      })
      continue
    }

    existing.sourceUrls.push(row.url)
    existing.sourceLabels.push(sourceLabel)
    existing.expanded = existing.expanded || row.expanded
    existing.selected = existing.selected || row.selected
    if (existing.availability !== 'online' && row.availability === 'online') existing.availability = 'online'
    if (existing.availability !== 'online' && existing.availability !== 'offline' && row.availability === 'offline') existing.availability = 'offline'
    existing.cachedInfo = existing.cachedInfo || row.cachedInfo

    if (!existing.module && row.module) existing.module = row.module
    if ((!existing.info || !existing.info.children?.length) && row.info) existing.info = row.info
    if (!existing.error && row.error) existing.error = row.error
    if (!existing.expectedHash && row.expectedHash) existing.expectedHash = row.expectedHash
    if (!existing.destDir && row.destDir) existing.destDir = row.destDir
  }

  for (const row of grouped.values()) {
    row.url = row.sourceUrls[0]
  }

  return [...grouped.values()]
}

function defaultOutputDir(): string {
  return globalDestDir.value || currentSettings.value?.outputDir || '~/Downloads'
}

async function chooseRowDestination(row: CapturedRow): Promise<void> {
  const chosen = await window.api.settings.chooseDirectory().catch(() => '')
  if (!chosen) return
  row.destDir = chosen
  await applyDiskAvailability(row)
}

// Renomear antes de baixar (A3): guarda o nome custom (ou limpa se voltar ao original).
function onRenameRow(payload: { row: CapturedRow; name: string }): void {
  const name = payload.name.trim()
  const original = payload.row.info?.name ?? payload.row.displayName
  payload.row.customName = name && name !== original ? name : undefined
}

async function chooseGlobalDestination(): Promise<void> {
  const chosen = await window.api.settings.chooseDirectory().catch(() => '')
  if (!chosen) return
  globalDestDir.value = chosen
  applyGlobalDestinationToRows()
}

function applyGlobalDestinationToRows(): void {
  const target = globalDestDir.value || defaultOutputDir()
  for (const row of rows.value) {
    row.destDir = target
    void applyDiskAvailability(row)
  }
}

function hydrateInfoForSelection(info: FileInfo): RowFileInfo {
  const next: RowFileInfo = {
    ...info,
    children: info.children?.map((child) => ({
      ...child,
      selected: !!child.sourceUrl && !child.isFolder,
    })),
  }
  return next
}

function isYouTubeRow(row: CapturedRow): boolean {
  return row.module?.id === 'youtube'
}

function isYouTubeFormatRow(row: CapturedRow): boolean {
  return isYouTubeRow(row) && !row.info?.isFolder
}

function defaultYouTubeOutputFormat(): string {
  const value = currentSettings.value?.youtubeMergeFormat?.trim().toLowerCase() ?? ''
  return ['mp4', 'mkv', 'webm'].includes(value) ? value : 'mp4'
}

function ensureYouTubeOptions(row: CapturedRow): void {
  if (!isYouTubeFormatRow(row)) return
  row.youtubeOutputFormat = normalizeYouTubeOutputFormat(row.youtubeOutputFormat)
  row.youtubeDownloadThumbnail = Boolean(row.youtubeDownloadThumbnail)
  row.youtubeDownloadSubtitles = Boolean(row.youtubeDownloadSubtitles)
  row.youtubeMultiAudio = Boolean(row.youtubeMultiAudio)
  row.youtubeSplitChapters = Boolean(row.youtubeSplitChapters)
  row.youtubeDownloadPack = Boolean(row.youtubeDownloadPack)
  row.youtubeSubLangs = (row.youtubeSubLangs ?? '').trim()
  applyYouTubeOutputExtension(row)
}

function normalizeYouTubeOutputFormat(value: string | undefined): string {
  const normalized = value?.trim().toLowerCase() ?? ''
  return ['mp4', 'mkv', 'webm'].includes(normalized) ? normalized : defaultYouTubeOutputFormat()
}

function applyYouTubeOutputExtension(row: CapturedRow): void {
  if (!isYouTubeFormatRow(row) || !row.info?.name) return
  const format = normalizeYouTubeOutputFormat(row.youtubeOutputFormat)
  row.youtubeOutputFormat = format
  row.info.name = replaceFileExtension(row.info.name, format)
  row.displayName = row.info.name
}

function replaceFileExtension(filename: string, extension: string): string {
  const cleaned = extension.replace(/^\.+/, '')
  const slashIndex = Math.max(filename.lastIndexOf('/'), filename.lastIndexOf('\\'))
  const dotIndex = filename.lastIndexOf('.')
  if (dotIndex > slashIndex) {
    return `${filename.slice(0, dotIndex)}.${cleaned}`
  }
  return `${filename}.${cleaned}`
}

function normalizeProviderSelection(row: CapturedRow): void {
  if (!isYouTubeFormatRow(row) || !row.info?.children?.length) {
    return
  }
  ensureYouTubeOptions(row)
  let selectedAssigned = false
  for (const child of row.info.children) {
    const selectable = !!child.sourceUrl && !child.isFolder
    child.selected = selectable && !selectedAssigned
    if (child.selected) {
      selectedAssigned = true
    }
  }
  row.selected = selectedAssigned
}

function supportsChildSelection(row: CapturedRow): boolean {
  return (!!row.info?.isFolder || isYouTubeFormatRow(row)) && selectableChildren(row).length > 0
}

function childNodes(row: CapturedRow): DerivedChildNode<SelectableChild>[] {
  const children = row.info?.children
  if (!children?.length) {
    return []
  }
  const cached = childNodeCache.get(children)
  if (cached) {
    return cached
  }
  const nodes = flattenChildTree(buildChildTree(children))
  childNodeCache.set(children, nodes)
  return nodes
}

function selectableChildren(row: CapturedRow): SelectableChild[] {
  const children = row.info?.children
  if (!children?.length) {
    return []
  }
  const cached = selectableChildrenCache.get(children)
  if (cached) {
    return cached
  }
  const selectable = children.filter((child) => !!child.sourceUrl && !child.isFolder)
  selectableChildrenCache.set(children, selectable)
  return selectable
}

function selectableChildrenFromNode(node: DerivedChildNode<SelectableChild>): SelectableChild[] {
  const cached = nodeSelectableChildrenCache.get(node)
  if (cached) {
    return cached
  }

  const children: SelectableChild[] = []

  const visit = (current: DerivedChildNode<SelectableChild>): void => {
    if (current.isFolder) {
      for (const child of current.children) {
        visit(child)
      }
      return
    }

    if (current.original?.sourceUrl && !current.original.isFolder) {
      children.push(current.original)
    }
  }

  visit(node)
  nodeSelectableChildrenCache.set(node, children)
  return children
}

function rowSelectableUnitCount(row: CapturedRow): number {
  if (!row.module || row.loading || (row.error && row.availability !== 'no-space')) {
    return 0
  }
  if (isYouTubeFormatRow(row)) {
    return selectableChildren(row).length > 0 ? 1 : 0
  }
  const children = supportsChildSelection(row) ? selectableChildren(row) : []
  return children.length > 0 ? children.length : 1
}

function rowSelectedUnitCount(row: CapturedRow): number {
  if (isYouTubeFormatRow(row)) {
    return row.selected && selectableChildren(row).some((child) => child.selected !== false) ? 1 : 0
  }
  const children = supportsChildSelection(row) ? selectableChildren(row) : []
  if (children.length > 0) {
    return children.filter((child) => child.selected !== false).length
  }
  return row.selected && rowSelectableUnitCount(row) > 0 ? 1 : 0
}

function isRowChecked(row: CapturedRow): boolean {
  const total = rowSelectableUnitCount(row)
  return total > 0 && rowSelectedUnitCount(row) === total
}

function isRowIndeterminate(row: CapturedRow): boolean {
  if (isYouTubeFormatRow(row)) {
    return false
  }
  const selected = rowSelectedUnitCount(row)
  const total = rowSelectableUnitCount(row)
  return selected > 0 && selected < total
}

function folderNodeSelectableCount(node: DerivedChildNode<SelectableChild>): number {
  return selectableChildrenFromNode(node).length
}

function folderNodeSelectedCount(node: DerivedChildNode<SelectableChild>): number {
  return selectableChildrenFromNode(node).filter((child) => child.selected !== false).length
}

function isFolderNodeChecked(node: DerivedChildNode<SelectableChild>): boolean {
  const total = folderNodeSelectableCount(node)
  return total > 0 && folderNodeSelectedCount(node) === total
}

function isFolderNodeIndeterminate(node: DerivedChildNode<SelectableChild>): boolean {
  const selected = folderNodeSelectedCount(node)
  const total = folderNodeSelectableCount(node)
  return selected > 0 && selected < total
}

function setRowSelection(row: CapturedRow, checked: boolean): void {
  if (isYouTubeFormatRow(row) && supportsChildSelection(row)) {
    const children = selectableChildren(row)
    if (checked && !children.some((child) => child.selected !== false)) {
      const first = children[0]
      if (first) first.selected = true
    }
    row.selected = checked && children.length > 0
    return
  }

  if (supportsChildSelection(row)) {
    for (const child of selectableChildren(row)) {
      child.selected = checked
    }
  }
  row.selected = checked
}

function setRowSelectionChecked(payload: { row: CapturedRow; checked: boolean }): void {
  setRowSelection(payload.row, payload.checked)
}

function toggleExpanded(row: CapturedRow): void {
  row.expanded = !row.expanded
}

function toggleRowChecked(payload: { row: CapturedRow; checked: boolean }): void {
  setRowSelection(payload.row, payload.checked)
}

function toggleChildChecked(payload: { row: CapturedRow; child: SelectableChild; checked: boolean }): void {
  if (isYouTubeFormatRow(payload.row)) {
    for (const child of selectableChildren(payload.row)) {
      child.selected = child === payload.child ? payload.checked : false
    }
    payload.row.selected = payload.checked
    return
  }
  payload.child.selected = payload.checked
  payload.row.selected = isRowChecked(payload.row)
}

function selectYouTubeFormat(payload: { row: CapturedRow; sourceUrl: string }): void {
  if (!isYouTubeFormatRow(payload.row)) return
  let selectedAssigned = false
  for (const child of selectableChildren(payload.row)) {
    child.selected = child.sourceUrl === payload.sourceUrl
    selectedAssigned ||= !!child.selected
  }
  payload.row.selected = selectedAssigned
}

function updateYouTubeOption(payload: {
  row: CapturedRow
  key: 'youtubeOutputFormat' | 'youtubeDownloadThumbnail' | 'youtubeDownloadSubtitles' | 'youtubeMultiAudio' | 'youtubeSplitChapters' | 'youtubeDownloadPack' | 'youtubeSubLangs'
  value: string | boolean
}): void {
  if (!isYouTubeFormatRow(payload.row)) return
  if (payload.key === 'youtubeOutputFormat') {
    payload.row.youtubeOutputFormat = normalizeYouTubeOutputFormat(String(payload.value))
    applyYouTubeOutputExtension(payload.row)
    return
  }
  if (payload.key === 'youtubeSubLangs') {
    payload.row.youtubeSubLangs = String(payload.value).trim()
    return
  }
  payload.row[payload.key] = Boolean(payload.value)
}

function updateTorRequired(payload: { row: CapturedRow; value: boolean }): void {
  payload.row.torRequired = payload.value
}

function buildYouTubeSelectionUrl(row: CapturedRow, child: SelectableChild): string | undefined {
  if (!child.sourceUrl) return undefined
  const [base, fragment = ''] = child.sourceUrl.split('#')
  const params = new URLSearchParams(fragment)
  params.set('ytdlp_merge_format', normalizeYouTubeOutputFormat(row.youtubeOutputFormat))
  if (row.youtubeDownloadThumbnail) params.set('ytdlp_write_thumbnail', '1')
  if (row.youtubeDownloadSubtitles) params.set('ytdlp_write_subs', '1')
  if (row.youtubeMultiAudio) params.set('ytdlp_multi_audio', '1')
  if (row.youtubeSplitChapters) params.set('ytdlp_split_chapters', '1')
  if (row.youtubeDownloadPack) params.set('ytdlp_download_pack', '1')
  if (row.youtubeSubLangs) params.set('ytdlp_sub_langs', row.youtubeSubLangs)
  return `${base}#${params.toString()}`
}

function toggleFolderNodeChecked(payload: { row: CapturedRow; node: DerivedChildNode<SelectableChild>; checked: boolean }): void {
  if (isYouTubeFormatRow(payload.row)) {
    const first = selectableChildrenFromNode(payload.node)[0]
    if (first) {
      toggleChildChecked({ row: payload.row, child: first, checked: payload.checked })
    }
    return
  }
  for (const child of selectableChildrenFromNode(payload.node)) {
    child.selected = payload.checked
  }
  payload.row.selected = isRowChecked(payload.row)
}

function fmtBytes(n: number): string {
  return formatBytes(n)
}

function truncateUrl(url: string): string {
  return shortenUrl(url)
}
</script>

<style scoped>
.link-grabber {
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-width: none;
  width: 100%;
  min-width: 0;
  flex: 1;
  min-height: 0;
  overflow-y: auto;
}

.global-destination {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 8px 14px;
  border: 1px solid var(--border-color);
  border-radius: 8px;
  background: var(--bg-card);
}

.global-destination div:first-child {
  display: flex;
  min-width: 0;
  flex-direction: column;
  gap: 3px;
}

.global-destination span {
  font-size: 11px;
  font-weight: 700;
  color: var(--text-muted);
  text-transform: uppercase;
}

.global-destination strong {
  min-width: 0;
  max-width: 100%;
  overflow: hidden;
  color: var(--text-primary);
  font-size: 13px;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.global-destination-actions {
  display: flex;
  flex-shrink: 0;
  gap: 8px;
}

.destination-btn {
  border: 1px solid var(--border-color);
  border-radius: 7px;
  background: var(--bg-card);
  color: var(--text-primary);
  cursor: pointer;
  font-size: 12px;
  font-weight: 700;
  padding: 7px 10px;
}

.grabber-header {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.grabber-title {
  margin: 0;
  font-size: 18px;
  font-weight: 700;
  color: var(--text-primary);
}

.grabber-sub {
  margin: 0;
  font-size: 12px;
  color: var(--text-muted);
}

.url-field {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.field-label {
  font-size: 11px;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.6px;
  color: var(--text-muted);
  display: flex;
  align-items: center;
  gap: 5px;
}

.textarea-wrapper {
  position: relative;
}

.textarea-icon {
  position: absolute;
  left: 12px;
  top: 13px;
  font-size: 13px;
  color: var(--text-muted);
  pointer-events: none;
}

.url-textarea {
  width: 100%;
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 10px;
  color: var(--text-primary);
  font-size: 13px;
  outline: none;
}

.url-textarea {
  min-height: 120px;
  font-family: 'JetBrains Mono', 'Fira Code', 'Courier New', monospace;
  padding: 12px 14px 12px 36px;
  resize: none;
  line-height: 1.6;
}

.captured-panel {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--border-color);
  border-radius: 12px;
  background: var(--bg-card);
  min-height: 640px;
}

.captured-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 14px;
  border-bottom: 1px solid rgba(126, 139, 164, 0.16);
}

.status-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 12px 14px 0;
}

.status-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 6px 10px;
  border-radius: 999px;
  font-size: 11px;
  color: var(--text-muted);
  background: rgba(126, 139, 164, 0.1);
}

.status-chip strong {
  color: var(--text-primary);
}

.status-chip.is-online {
  background: rgba(46, 204, 113, 0.12);
}

.status-chip.is-folder {
  background: rgba(255, 193, 7, 0.12);
}

.status-chip.is-file {
  background: rgba(59, 130, 246, 0.12);
}

.status-chip.is-duplicate {
  background: rgba(124, 111, 255, 0.12);
}

.status-chip.is-error {
  background: rgba(239, 83, 80, 0.12);
}

.master-check {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--text-primary);
}

.captured-meta {
  font-size: 12px;
  color: var(--text-muted);
}

.captured-list {
  display: flex;
  flex-direction: column;
  overflow-y: auto;
  flex: 1;
  min-height: 0;
}

.captured-row + .captured-row {
  border-top: 1px solid rgba(126, 139, 164, 0.14);
}

.captured-row.unavailable {
  opacity: 0.74;
}

.row-main {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
}

.row-check {
  display: inline-flex;
}

.row-icon {
  width: 26px;
  height: 26px;
  display: inline-block;
  flex-shrink: 0;
  background-size: contain;
  background-position: center;
  background-repeat: no-repeat;
}

.row-copy {
  min-width: 0;
  flex: 1;
}

.row-title-line {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.row-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  flex: 1;
}

.row-badge {
  display: inline-flex;
  align-items: center;
  padding: 4px 8px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: 0.5px;
  color: var(--text-muted);
  background: rgba(126, 139, 164, 0.12);
}

.row-badge.is-loading {
  background: rgba(99, 102, 241, 0.12);
  color: #6f63ff;
}

.row-badge.is-online {
  background: rgba(46, 204, 113, 0.12);
  color: #1c9b59;
}

.row-badge.is-folder {
  background: rgba(255, 193, 7, 0.12);
  color: #b27a00;
}

.row-badge.is-error {
  background: rgba(239, 83, 80, 0.12);
  color: #d64541;
}

.row-sub {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 3px;
  font-size: 11px;
  color: var(--text-muted);
}

.row-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
}

.row-action-btn {
  width: 28px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 1px solid rgba(126, 139, 164, 0.22);
  border-radius: 8px;
  background: var(--bg-card);
  color: #66758a;
  cursor: pointer;
}

.row-action-btn:hover:not(:disabled) {
  border-color: color-mix(in srgb, var(--accent-color) 30%, var(--border-color));
  color: var(--accent-color);
}

.row-action-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.child-panel {
  padding: 0 14px 12px 52px;
}

.source-panel {
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-bottom: 10px;
}

.source-heading {
  font-size: 11px;
  font-weight: 700;
  color: var(--text-muted);
  text-transform: uppercase;
  letter-spacing: 0.5px;
}

.source-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-height: 26px;
}

.source-provider {
  font-size: 11px;
  font-weight: 600;
  color: var(--text-primary);
}

.source-url {
  font-size: 11px;
  color: var(--text-muted);
}

.children-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 12px;
  border: 1px solid color-mix(in srgb, var(--border-color) 86%, transparent);
  border-radius: 14px;
  background: color-mix(in srgb, var(--bg-primary) 92%, var(--bg-secondary));
}

.children-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-bottom: 10px;
  margin-bottom: 4px;
  border-bottom: 1px solid color-mix(in srgb, var(--border-color) 84%, transparent);
}

.tree-master-check {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--text-secondary);
}

.tree-master-check input,
.child-check input {
  accent-color: var(--accent-color);
}

.tree-action-btn {
  border: 1px solid var(--border-color);
  background: transparent;
  color: var(--text-secondary);
  border-radius: 999px;
  padding: 6px 10px;
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
}

.child-row {
  min-height: 30px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 6px 0;
}

.child-row + .child-row {
  border-top: 1px solid rgba(126, 139, 164, 0.1);
}

.child-name {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex: 1;
}

.child-name span {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.child-check {
  display: inline-flex;
  align-items: center;
  width: 16px;
  justify-content: center;
}

.child-check-placeholder {
  opacity: 0;
}

.child-icon {
  width: 17px;
  height: 17px;
  display: inline-block;
  flex-shrink: 0;
  background-size: contain;
  background-position: center;
  background-repeat: no-repeat;
}

.child-folder-badge {
  display: inline-flex;
  align-items: center;
  padding: 2px 7px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 700;
  color: #b27a00;
  background: rgba(255, 193, 7, 0.12);
}

.is-folder-row {
  background: color-mix(in srgb, var(--bg-card) 82%, rgba(255, 193, 7, 0.07));
  border-radius: 10px;
}

.child-side {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  color: var(--text-secondary);
  font-size: 12px;
}

.child-selection-meta {
  min-width: 48px;
  text-align: right;
  color: var(--accent-color);
  font-weight: 700;
}

.info-msg {
  margin: 0;
  color: var(--text-secondary);
  font-size: 12px;
}

.error-msg {
  margin: 0;
  color: #ef5350;
  font-size: 12px;
}

.capacity-warn {
  margin: 0;
  display: flex;
  align-items: center;
  gap: 6px;
  color: #b45309;
  background: color-mix(in srgb, #f5b301 16%, transparent);
  border: 1px solid color-mix(in srgb, #f5b301 45%, transparent);
  border-radius: 8px;
  padding: 8px 10px;
  font-size: 12px;
  font-weight: 600;
}

.actions-row {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}

.btn-clear,
.btn-add {
  border: 1px solid var(--border-color);
  border-radius: 10px;
  padding: 11px 16px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.btn-clear {
  background: transparent;
  color: var(--text-muted);
  border-color: var(--border-color);
}

.btn-add {
  background: linear-gradient(90deg, #5b7cff, #6f63ff);
  border-color: transparent;
  color: #fff;
  flex: 1;
  box-shadow: 0 2px 12px rgba(99, 102, 241, 0.35);
}

.btn-add:not(:disabled):hover {
  box-shadow: 0 4px 20px rgba(99, 102, 241, 0.5);
  transform: translateY(-1px);
  transition: all 0.15s ease;
}

.btn-clear:disabled,
.btn-add:disabled {
  opacity: 0.55;
  cursor: not-allowed;
}
</style>
