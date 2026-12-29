<template>
  <div class="captured-panel" data-tour="captured-results">
    <div class="status-chips">
      <span class="status-chip">
        {{ t('linkGrabberStatusAll') }}
        <strong>{{ rows.length }}</strong>
      </span>
      <span class="status-chip is-online">
        {{ t('linkGrabberStatusOnline') }}
        <strong>{{ onlineCount }}</strong>
      </span>
      <span class="status-chip is-error">
        {{ t('linkGrabberStatusOffline') }}
        <strong>{{ offlineCount }}</strong>
      </span>
      <span class="status-chip is-folder">
        {{ t('linkGrabberStatusFolders') }}
        <strong>{{ folderCount }}</strong>
      </span>
      <span class="status-chip is-file">
        {{ t('linkGrabberStatusFiles') }}
        <strong>{{ fileCount }}</strong>
      </span>
      <span class="status-chip is-duplicate">
        {{ t('linkGrabberStatusDuplicates') }}
        <strong>{{ duplicateCount }}</strong>
      </span>
      <span class="status-chip is-error">
        {{ t('linkGrabberStatusUnavailable') }}
        <strong>{{ errorCount }}</strong>
      </span>
    </div>

    <div class="captured-toolbar">
      <label class="master-check">
        <input
          type="checkbox"
          :checked="allSelectableChecked"
          :indeterminate.prop="someSelectableChecked && !allSelectableChecked"
          :title="t('linkGrabberSelectAllTitle')"
          @change="onToggleAll"
        />
        <span>{{ t('linkGrabberSelectAll') }}</span>
      </label>
      <span class="captured-meta">
        {{ selectedCount }} {{ t('linkGrabberSelectedSuffix') }} · {{ availableCount }} {{ t('linkGrabberAvailableSuffix') }}
        · {{ filteredRows.length }} / {{ rows.length }} links
      </span>
    </div>

    <div class="filter-bar">
      <input
        v-model="searchQuery"
        class="filter-search"
        type="text"
        placeholder="Buscar por nome..."
      />
      <div class="filter-chips">
        <label class="filter-chip" :class="{ active: filterOnlineOnly }">
          <input type="checkbox" v-model="filterOnlineOnly" />
          <span>Só online</span>
        </label>
        <button
          v-if="availableHosts.length > 0"
          class="filter-chip filter-hosts-btn"
          :class="{ active: filterHosts.length > 0 }"
          @click="showHostFilter = !showHostFilter"
        >
          <i class="pi pi-server"></i>
          <span>{{ filterHosts.length > 0 ? filterHosts.length + ' host(s)' : 'Hosts' }}</span>
        </button>
        <button
          v-if="hasActiveFilters"
          class="filter-clear-btn"
          @click="clearFilters"
        >
          <i class="pi pi-times"></i>
        </button>
      </div>
      <div class="filter-size">
        <input v-model.number="filterSizeMin" type="number" min="0" placeholder="Min MB" class="filter-size-input" />
        <span class="filter-size-sep">–</span>
        <input v-model.number="filterSizeMax" type="number" min="0" placeholder="Max MB" class="filter-size-input" />
        <span class="filter-size-label">MB</span>
      </div>
      <input
        v-model="excludeRegex"
        class="filter-search filter-regex"
        type="text"
        placeholder="Excluir regex..."
        title="Remove da seleção/adicionar itens cujo nome ou URL case com a regex"
      />
      <div v-if="showHostFilter && availableHosts.length > 0" class="host-filter-dropdown">
        <label
          v-for="host in availableHosts"
          :key="host"
          class="host-filter-item"
          :class="{ active: filterHosts.includes(host) }"
        >
          <input
            type="checkbox"
            :checked="filterHosts.includes(host)"
            @change="toggleHostFilter(host)"
          />
          <span>{{ moduleDisplayName(host) }}</span>
        </label>
      </div>
    </div>

    <div class="captured-body" :class="{ 'has-detail': !!selectedRow }">
      <div class="captured-table">
        <div class="captured-table-head" aria-hidden="true">
          <span></span>
          <span></span>
          <span>Nome</span>
          <span>Site</span>
          <span class="col-right">Tamanho</span>
          <span>Situação</span>
        </div>
        <VirtualRows
          class="captured-list"
          :items="renderEntries"
          key-field="key"
          :item-height="38"
          :overscan="14"
          max-height="100%"
        >
          <template #default="{ item: entry }">
            <div v-if="entry.kind === 'header'" class="capture-group-header">
              <i class="pi pi-folder"></i>
              <span class="capture-group-name">{{ entry.group.name }}</span>
              <span class="capture-group-count">{{ entry.group.rows.length }} arquivos</span>
            </div>
            <div
              v-else-if="entry.kind === 'child' && entry.node"
              class="captured-row child-entry"
              :class="{ selected: selectedUrl === entry.row.url }"
              @click="selectRow(entry.row)"
            >
              <label class="row-check" @click.stop>
                <input
                  v-if="!entry.node.isFolder && entry.node.original?.sourceUrl"
                  type="checkbox"
                  :checked="entry.node.original.selected !== false"
                  @change="onToggleChild(entry.row, entry.node.original, $event)"
                />
                <input
                  v-else-if="entry.node.isFolder && folderNodeSelectableCount(entry.node) > 0"
                  type="checkbox"
                  :checked="isFolderNodeChecked(entry.node)"
                  :indeterminate.prop="isFolderNodeIndeterminate(entry.node)"
                  @change="onToggleFolderNode(entry.row, entry.node, $event)"
                />
              </label>
              <span
                v-if="childAppIcon(entry.node.name)"
                class="row-icon row-app-icon"
                role="img"
                v-html="childAppIcon(entry.node.name)?.svg"
              ></span>
              <span
                v-else
                class="row-icon"
                :class="getFileIcon(entry.node.name, entry.node.mimeType, entry.node.isFolder).className"
                role="img"
              ></span>
              <div class="cell-name" :style="{ paddingInlineStart: `${entry.node.depth * 16 + 8}px` }">
                <span class="row-title child-entry-title" :title="entry.node.name">{{ entry.node.name }}</span>
              </div>
              <span class="cell-host"></span>
              <span class="cell-size col-right">{{ fmtBytes(entry.node.size) }}</span>
              <span></span>
            </div>
            <div
              v-else
              class="captured-row"
              :class="{
                unavailable: !entry.row.module || entry.row.error,
                'in-group': !!rowPreviewGroup(entry.row),
                selected: selectedUrl === entry.row.url,
              }"
              @click="selectRow(entry.row)"
            >
              <label class="row-check" @click.stop>
                <input
                  type="checkbox"
                  :checked="isRowChecked(entry.row)"
                  :indeterminate.prop="isRowIndeterminate(entry.row)"
                  :disabled="rowSelectableUnitCount(entry.row) === 0"
                  @change="onToggleRow(entry.row, $event)"
                />
              </label>
              <span
                v-if="entry.row.module?.id === 'youtube' && entry.row.info?.thumbnailUrl"
                class="row-icon row-thumb"
                aria-label="YouTube thumbnail"
                role="img"
              >
                <img :src="entry.row.info.thumbnailUrl" class="row-thumb-img" />
              </span>
              <span
                v-else-if="entry.row.module?.id === 'youtube'"
                class="row-icon provider-row-icon"
                :style="{ color: getProviderIcon(entry.row.module.id).color }"
                aria-label="YouTube"
                role="img"
                v-html="getProviderIcon(entry.row.module.id).svg"
              ></span>
              <span v-else-if="entry.row.loading" class="row-icon row-thumb-loading" aria-hidden="true"></span>
              <span
                v-else-if="primaryAppIcon(effectiveName(entry.row))"
                class="row-icon row-app-icon"
                :aria-label="primaryAppIcon(effectiveName(entry.row))?.app"
                role="img"
                v-html="primaryAppIcon(effectiveName(entry.row))?.svg"
              ></span>
              <span
                v-else
                class="row-icon"
                :class="getFileIcon(effectiveName(entry.row), entry.row.info?.mimeType, entry.row.info?.isFolder).className"
                :aria-label="getFileIcon(effectiveName(entry.row), entry.row.info?.mimeType, entry.row.info?.isFolder).alt"
                role="img"
              ></span>
              <div class="cell-name">
                <button
                  v-if="canExpandRow(entry.row)"
                  class="row-expand"
                  type="button"
                  :title="isRowExpanded(entry.row) ? 'Recolher' : 'Expandir'"
                  :aria-expanded="isRowExpanded(entry.row)"
                  @click.stop="toggleRowExpanded(entry.row)"
                >
                  <i class="pi" :class="isRowExpanded(entry.row) ? 'pi-chevron-down' : 'pi-chevron-right'"></i>
                </button>
                <span class="row-title" :title="effectiveName(entry.row)">{{ effectiveName(entry.row) }}</span>
                <span
                  v-if="entry.row.alreadyKnown"
                  class="row-badge is-known"
                  :title="entry.row.alreadyKnown === 'history' ? t('linkGrabberAlreadyDownloadedHint') : t('linkGrabberAlreadyQueuedHint')"
                >
                  <i class="pi pi-check-circle"></i>
                  {{ entry.row.alreadyKnown === 'history' ? t('linkGrabberAlreadyDownloaded') : t('linkGrabberAlreadyQueued') }}
                </span>
              </div>
              <span class="cell-host">{{ entry.row.module ? moduleDisplayName(entry.row.module.name) : t('linkGrabberUnsupported') }}</span>
              <span class="cell-size col-right">
                <template v-if="entry.row.info">{{ fmtBytes(effectiveSize(entry.row.info.size, entry.row.info.children, entry.row.info.isFolder)) }}</template>
                <template v-else>—</template>
              </span>
              <span
                class="row-badge"
                :class="{
                  'is-loading': entry.row.loading,
                  'is-online': !entry.row.loading && !entry.row.error && !!entry.row.module,
                  'is-error': !!entry.row.error && entry.row.availability !== 'no-space',
                  'is-no-space': entry.row.availability === 'no-space',
                  'is-folder': entry.row.info?.isFolder,
                }"
                :title="entry.row.error || availabilityLabel(entry.row)"
              >{{ rowBadgeLabel(entry.row) }}</span>
            </div>
          </template>
        </VirtualRows>
      </div>

      <aside class="captured-detail" aria-label="Visualização do link">
        <template v-if="selectedRow">
          <template v-for="row in [selectedRow]" :key="row.url">
            <div class="detail-head">
              <span
                v-if="row.module?.id === 'youtube' && row.info?.thumbnailUrl"
                class="detail-icon row-thumb"
                role="img"
                aria-label="YouTube thumbnail"
              >
                <img :src="row.info.thumbnailUrl" class="row-thumb-img" />
              </span>
              <span
                v-else-if="primaryAppIcon(effectiveName(row))"
                class="detail-icon row-app-icon"
                role="img"
                v-html="primaryAppIcon(effectiveName(row))?.svg"
              ></span>
              <span
                v-else
                class="detail-icon"
                :class="getFileIcon(effectiveName(row), row.info?.mimeType, row.info?.isFolder).className"
                role="img"
              ></span>
              <div class="detail-title">
                <template v-if="renamingUrl === row.url">
                  <input
                    class="row-rename-input"
                    type="text"
                    v-model="renameDraft"
                    @keyup.enter="commitRename(row)"
                    @keyup.esc="cancelRename"
                    @blur="commitRename(row)"
                  />
                </template>
                <strong v-else :title="effectiveName(row)">{{ effectiveName(row) }}</strong>
              </div>
              <button class="row-name-btn" type="button" title="Renomear arquivo antes de baixar" @click.stop="startRename(row)">
                <i class="pi pi-pencil"></i>
              </button>
              <button
                class="row-name-btn"
                type="button"
                :title="copiedUrl === row.url ? 'Copiado!' : 'Copiar nome do arquivo'"
                @click.stop="copyName(row)"
              >
                <i class="pi" :class="copiedUrl === row.url ? 'pi-check' : 'pi-copy'"></i>
              </button>
            </div>

            <dl class="detail-facts">
              <div>
                <dt>Site</dt>
                <dd>{{ row.module ? moduleDisplayName(row.module.name) : t('linkGrabberUnsupported') }}</dd>
              </div>
              <div>
                <dt>Situação</dt>
                <dd>
                  <span v-if="row.loading && row.cachedInfo">{{ t('linkGrabberCachedChecking') }}</span>
                  <span v-else-if="row.loading">{{ t('linkGrabberReadingMetadata') }}</span>
                  <span v-else>{{ availabilityLabel(row) }}</span>
                </dd>
              </div>
              <div v-if="row.info">
                <dt>Tamanho</dt>
                <dd>{{ fmtBytes(effectiveSize(row.info.size, row.info.children, row.info.isFolder)) }}</dd>
              </div>
              <div v-if="row.info?.durationSecs">
                <dt>Duração</dt>
                <dd>{{ formatMediaDuration(row.info.durationSecs) }}</dd>
              </div>
              <div v-if="row.info?.channelName">
                <dt>Canal</dt>
                <dd class="detail-channel">
                  <img v-if="row.info.channelThumbnailUrl" :src="row.info.channelThumbnailUrl" class="row-channel-avatar" />
                  {{ row.info.channelName }}
                </dd>
              </div>
              <div v-if="selectedQualityLabel(row)">
                <dt>Qualidade</dt>
                <dd><span class="quality-chip">{{ selectedQualityLabel(row) }}</span></dd>
              </div>
              <div v-if="row.expectedHash">
                <dt>Hash</dt>
                <dd><span class="hash-chip">{{ row.expectedHash.algorithm.toUpperCase() }} {{ row.expectedHash.value }}</span></dd>
              </div>
              <div>
                <dt>Link</dt>
                <dd class="detail-url" :title="row.url">{{ row.url }}</dd>
              </div>
            </dl>

            <p v-if="row.error" class="detail-error">{{ row.error }}</p>

            <div class="detail-section">
              <span class="detail-label">Pasta de destino</span>
              <div class="row-destination">
                <i class="pi pi-folder"></i>
                <span class="destination-path" :title="row.destDir || 'Pasta padrão'">{{ row.destDir || 'Pasta padrão' }}</span>
                <button class="destination-btn" type="button" title="Escolher pasta deste download" @click="emit('choose-destination', row)">
                  Alterar
                </button>
              </div>
            </div>

            <div class="detail-section detail-inline">
              <label
                class="tor-required-check"
                title="Kill switch: se marcado, este download nunca roda sem um circuito Tor ativo — nunca cai pra conexão direta silenciosamente."
              >
                <input type="checkbox" :checked="!!row.torRequired" @change="onUpdateTorRequired(row, $event)" />
                <span class="tor-required-icon" v-html="torIconSvg"></span>
                <span>Tor obrigatório</span>
              </label>
              <button
                v-if="rowPreviewGroup(row)"
                class="row-action-btn group-action-btn"
                title="Remover deste grupo"
                @click="emit('remove-from-group', row)"
              >
                <i class="pi pi-times-circle"></i>
                Tirar do grupo
              </button>
              <select
                v-else-if="joinableGroupsFor(row).length > 0"
                class="group-join-select"
                title="Adicionar este link a um grupo já formado"
                @change="onJoinGroup(row, $event)"
              >
                <option value="" selected>+ Grupo</option>
                <option v-for="g in joinableGroupsFor(row)" :key="g.key" :value="g.key">{{ g.name }}</option>
              </select>
            </div>

            <div
              v-if="(supportsChildSelection(row) && row.info?.children?.length) || row.sourceUrls.length > 1"
              class="child-panel"
            >
    <div v-if="row.sourceUrls.length > 1" class="source-panel">
      <div class="source-heading">{{ t('linkGrabberAvailableSources') }}</div>
      <div
        v-for="(sourceUrl, idx) in row.sourceUrls"
        :key="`${row.url}:source:${sourceUrl}`"
        class="source-row"
      >
        <span class="source-provider">{{ row.sourceLabels[idx] ?? t('linkGrabberServer') }}</span>
        <span class="source-url" :title="sourceUrl">{{ truncateUrl(sourceUrl) }}</span>
      </div>
    </div>

    <div v-if="isYouTubeFormatRow(row) && row.info?.children?.length" class="youtube-options">
      <div class="youtube-option-grid">
        <label class="youtube-field">
          <span>Vídeo</span>
          <select
            class="youtube-select"
            :value="selectedYouTubeSourceUrl(row)"
            :title="selectedYouTubeFormatDetail(row)"
            @change="onSelectYouTubeFormat(row, $event)"
          >
            <option
              v-for="child in youtubeSelectableChildren(row)"
              :key="child.sourceUrl"
              :value="child.sourceUrl"
              :title="youtubeFormatDetail(child)"
            >
              {{ youtubeFormatLabel(child) }}
            </option>
          </select>
        </label>

        <label class="youtube-field">
          <span>Container</span>
          <select
            class="youtube-select"
            :value="row.youtubeOutputFormat ?? 'mp4'"
            @change="onUpdateYouTubeString(row, 'youtubeOutputFormat', $event)"
          >
            <option v-for="format in youtubeOutputFormats" :key="format.value" :value="format.value">
              {{ format.label }}
            </option>
          </select>
        </label>
      </div>

      <div v-if="selectedYouTubeFormatDetail(row)" class="youtube-detail" :title="selectedYouTubeFormatDetail(row)">
        {{ selectedYouTubeFormatDetail(row) }}
      </div>

      <div class="youtube-extra-groups">
        <div class="youtube-extra-group">
          <span>Áudio</span>
          <label class="youtube-check-option" title="Inclui múltiplas faixas de áudio quando o YouTube oferece mais de um idioma.">
            <input
              type="checkbox"
              :checked="!!row.youtubeMultiAudio"
              @change="onUpdateYouTubeBoolean(row, 'youtubeMultiAudio', $event)"
            />
            <span>Múltiplos idiomas</span>
          </label>
        </div>

        <div class="youtube-extra-group">
          <span>Descrição</span>
          <label class="youtube-check-option">
            <input
              type="checkbox"
              :checked="!!row.youtubeDownloadThumbnail"
              @change="onUpdateYouTubeBoolean(row, 'youtubeDownloadThumbnail', $event)"
            />
            <span>Thumbnail</span>
          </label>
          <label class="youtube-check-option">
            <input
              type="checkbox"
              :checked="!!row.youtubeDownloadSubtitles"
              @change="onUpdateYouTubeBoolean(row, 'youtubeDownloadSubtitles', $event)"
            />
            <span>Legendas</span>
          </label>
          <input
            v-if="row.youtubeDownloadSubtitles"
            type="text"
            class="youtube-langs-input"
            placeholder="pt,en,es"
            title="Idiomas de legenda (códigos separados por vírgula). Vazio usa o padrão das Configurações."
            :value="row.youtubeSubLangs ?? ''"
            @change="onUpdateYouTubeString(row, 'youtubeSubLangs', $event)"
          />
        </div>

        <div class="youtube-extra-group">
          <span>Organização</span>
          <label class="youtube-check-option" title="Quebra o vídeo em um arquivo por capítulo, usando os capítulos que o próprio YouTube informa.">
            <input
              type="checkbox"
              :checked="!!row.youtubeSplitChapters"
              @change="onUpdateYouTubeBoolean(row, 'youtubeSplitChapters', $event)"
            />
            <span>Dividir em capítulos</span>
          </label>
          <label class="youtube-check-option" title="Baixa vídeo + todas as faixas de áudio + legendas + thumbnail + descrição, como o jDownloader entrega.">
            <input
              type="checkbox"
              :checked="!!row.youtubeDownloadPack"
              @change="onUpdateYouTubeBoolean(row, 'youtubeDownloadPack', $event)"
            />
            <span>Pacote completo</span>
          </label>
        </div>
      </div>
    </div>

    <div v-else-if="supportsChildSelection(row) && row.info?.children?.length" class="children-list">
      <div v-if="supportsChildSelection(row)" class="children-toolbar">
        <label class="tree-master-check">
            <input
              type="checkbox"
              :checked="isRowChecked(row)"
              :indeterminate.prop="isRowIndeterminate(row)"
              @change="onToggleRow(row, $event)"
            />
          <span>{{ childSelectionLabel(row) }}</span>
        </label>
        <button class="tree-action-btn" type="button" @click="emit('set-row-selection', { row, checked: false })">
          {{ t('clear') }}
        </button>
      </div>
      <VirtualRows
        :items="childNodes(row)"
        key-field="key"
        :item-height="48"
        max-height="420px"
      >
        <template #default="{ item: node }">
          <div
            class="child-row"
            :class="{ 'is-folder-row': node.isFolder }"
          >
            <div class="child-name" :style="{ paddingInlineStart: `${node.depth * 18}px` }">
              <label
                v-if="node.isFolder && folderNodeSelectableCount(node) > 0"
                class="child-check"
                :title="`${t('linkGrabberSelectInside')} ${node.name}`"
              >
                <input
                  type="checkbox"
                  :checked="isFolderNodeChecked(node)"
                  :indeterminate.prop="isFolderNodeIndeterminate(node)"
                  @change="onToggleFolderNode(row, node, $event)"
                />
              </label>
              <label
                v-else-if="supportsChildSelection(row) && node.original?.sourceUrl && !node.isFolder"
                class="child-check"
                :title="`${t('linkGrabberSelectItem')} ${node.name}`"
              >
                <input
                  type="checkbox"
                  :checked="node.original.selected !== false"
                  :disabled="!node.original.sourceUrl"
                  @change="onToggleChild(row, node.original, $event)"
                />
              </label>
              <span v-else class="child-check child-check-placeholder"></span>
              <span
              v-if="childAppIcon(node.name)"
              class="child-icon child-app-icon"
              :aria-label="childAppIcon(node.name)?.app"
              role="img"
              v-html="childAppIcon(node.name)?.svg"
              ></span>
              <span
                v-else
                class="child-icon"
                :class="getFileIcon(node.name, node.mimeType, node.isFolder).className"
                :aria-label="getFileIcon(node.name, node.mimeType, node.isFolder).alt"
                role="img"
              ></span>
              <span class="child-name-text" :title="node.name">{{ node.name }}</span>
              <span v-if="node.isFolder" class="child-folder-badge">{{ node.fileCount }} {{ t('itemsCount') }}</span>
            </div>
            <div class="child-side">
              <span v-if="node.isFolder && folderNodeSelectableCount(node) > 0" class="child-selection-meta">
                {{ folderNodeSelectedCount(node) }}/{{ folderNodeSelectableCount(node) }}
              </span>
              <span>{{ fmtBytes(node.size) }}</span>
            </div>
          </div>
        </template>
      </VirtualRows>
    </div>
            </div>
          </template>
        </template>
        <div v-else class="detail-empty">
          <i class="pi pi-arrow-left"></i>
          <span>Clique em um link para ver os detalhes aqui</span>
        </div>
      </aside>
    </div>

    <div v-if="megaTorConfirmRow" class="mega-tor-backdrop" role="presentation" @click.self="cancelMegaTorRequired">
      <div class="mega-tor-modal" role="dialog" aria-modal="true">
        <div class="mega-tor-header">
          <i class="pi pi-exclamation-triangle"></i>
          <strong>Mega costuma bloquear o Tor</strong>
        </div>
        <p>
          O Mega bloqueia praticamente toda a rede Tor no plano grátis — mesmo
          trocando de circuito várias vezes, a chance de achar uma saída que
          funcione é baixa. Marcar "Tor obrigatório" aqui pode deixar esse
          download preso esperando um circuito que talvez nunca funcione.
          Quer marcar mesmo assim?
        </p>
        <div class="mega-tor-actions">
          <button class="toolbar-btn" @click="cancelMegaTorRequired">Cancelar</button>
          <button class="toolbar-btn mega-tor-confirm" @click="confirmMegaTorRequired">Marcar mesmo assim</button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import type { PropType } from 'vue'
import { ref, computed, watch, nextTick } from 'vue'

import { useI18n } from '../i18n'
import { getFileIcon } from '../assets/file-icons'
import { getFileTypeAppIcon } from '../assets/file-type-icons'
import { getProviderIcon } from '../assets/provider-icons'
import type { DerivedChildNode } from '../utils/child-tree'
import VirtualRows from './VirtualRows.vue'
import type { CapturedRow, PreviewGroup, SelectableChild } from './link-grabber-model'
import { effectiveSize } from '../utils/display-size'
import { formatMediaDuration } from '../utils/format'
import torIconSvg from '../assets/tor.svg?raw'

const props = defineProps({
  rows: {
    type: Array as PropType<CapturedRow[]>,
    required: true,
  },
  allSelectableChecked: {
    type: Boolean,
    required: true,
  },
  someSelectableChecked: {
    type: Boolean,
    required: true,
  },
  selectedCount: {
    type: Number,
    required: true,
  },
  availableCount: {
    type: Number,
    required: true,
  },
  onlineCount: {
    type: Number,
    required: true,
  },
  offlineCount: {
    type: Number,
    required: true,
  },
  folderCount: {
    type: Number,
    required: true,
  },
  fileCount: {
    type: Number,
    required: true,
  },
  duplicateCount: {
    type: Number,
    required: true,
  },
  errorCount: {
    type: Number,
    required: true,
  },
  isRowChecked: {
    type: Function as PropType<(row: CapturedRow) => boolean>,
    required: true,
  },
  isRowIndeterminate: {
    type: Function as PropType<(row: CapturedRow) => boolean>,
    required: true,
  },
  rowSelectableUnitCount: {
    type: Function as PropType<(row: CapturedRow) => number>,
    required: true,
  },
  supportsChildSelection: {
    type: Function as PropType<(row: CapturedRow) => boolean>,
    required: true,
  },
  childNodes: {
    type: Function as PropType<(row: CapturedRow) => DerivedChildNode<SelectableChild>[]>,
    required: true,
  },
  folderNodeSelectableCount: {
    type: Function as PropType<(node: DerivedChildNode<SelectableChild>) => number>,
    required: true,
  },
  folderNodeSelectedCount: {
    type: Function as PropType<(node: DerivedChildNode<SelectableChild>) => number>,
    required: true,
  },
  isFolderNodeChecked: {
    type: Function as PropType<(node: DerivedChildNode<SelectableChild>) => boolean>,
    required: true,
  },
  isFolderNodeIndeterminate: {
    type: Function as PropType<(node: DerivedChildNode<SelectableChild>) => boolean>,
    required: true,
  },
  fmtBytes: {
    type: Function as PropType<(value: number) => string>,
    required: true,
  },
  truncateUrl: {
    type: Function as PropType<(url: string) => string>,
    required: true,
  },
  rowPreviewGroup: {
    type: Function as PropType<(row: CapturedRow) => PreviewGroup | null>,
    required: true,
  },
  joinableGroupsFor: {
    type: Function as PropType<(row: CapturedRow) => PreviewGroup[]>,
    required: true,
  },
})

function primaryAppIcon(filename: string) {
  const icon = getFileTypeAppIcon(filename)
  return icon?.app === 'video' || icon?.app === 'winrar' || icon?.app === 'sevenzip' ? icon : null
}

function childAppIcon(filename: string) {
  const icon = getFileTypeAppIcon(filename)
  return icon?.app === 'winrar' || icon?.app === 'video' || icon?.app === 'sevenzip' ? icon : null
}

const emit = defineEmits<{
  (e: 'toggle-all', checked: boolean): void
  (e: 'toggle-row', payload: { row: CapturedRow; checked: boolean }): void
  (e: 'toggle-child', payload: { row: CapturedRow; child: SelectableChild; checked: boolean }): void
  (e: 'toggle-folder-node', payload: { row: CapturedRow; node: DerivedChildNode<SelectableChild>; checked: boolean }): void
  (e: 'set-row-selection', payload: { row: CapturedRow; checked: boolean }): void
  (e: 'select-youtube-format', payload: { row: CapturedRow; sourceUrl: string }): void
  (e: 'update-youtube-option', payload: { row: CapturedRow; key: 'youtubeOutputFormat' | 'youtubeDownloadThumbnail' | 'youtubeDownloadSubtitles' | 'youtubeMultiAudio' | 'youtubeSplitChapters' | 'youtubeDownloadPack' | 'youtubeSubLangs'; value: string | boolean }): void
  (e: 'update-tor-required', payload: { row: CapturedRow; value: boolean }): void
  (e: 'toggle-expanded', row: CapturedRow): void
  (e: 'choose-destination', row: CapturedRow): void
  (e: 'rename-row', payload: { row: CapturedRow; name: string }): void
  (e: 'filtered-change', urls: string[]): void
  (e: 'remove-from-group', row: CapturedRow): void
  (e: 'add-to-group', payload: { row: CapturedRow; groupKey: string }): void
}>()

const { t } = useI18n()

// ── Link selecionado: o painel da direita mostra os detalhes dele (estilo JDownloader) ──────────
const selectedUrl = ref<string | null>(null)
// Procura só na lista atual; some sozinho se o link sair (limpar, filtro, novo texto).
const selectedRow = computed(() =>
  selectedUrl.value === null ? null : props.rows.find((row) => row.url === selectedUrl.value) ?? null,
)

function selectRow(row: CapturedRow): void {
  selectedUrl.value = row.url
}

// Ao chegarem os primeiros links, já mostra o primeiro (num link só, os detalhes aparecem direto).
watch(
  () => props.rows.length,
  (count) => {
    if (count === 0) selectedUrl.value = null
    else if (selectedUrl.value === null) selectedUrl.value = props.rows[0].url
  },
  { immediate: true },
)

// ── Renomear (A3) e copiar nome (A4) ──────────────────────────────────────────
const renamingUrl = ref<string | null>(null)
const renameDraft = ref('')
const copiedUrl = ref<string | null>(null)

function effectiveName(row: CapturedRow): string {
  return row.customName || row.info?.name || row.displayName
}

function moduleDisplayName(name: string): string {
  return name.toLowerCase() === 'direct http' ? 'Download direto' : name
}

function startRename(row: CapturedRow): void {
  renamingUrl.value = row.url
  renameDraft.value = effectiveName(row)
  void nextTick(() => {
    const input = document.querySelector<HTMLInputElement>('.row-rename-input')
    input?.focus()
    input?.select()
  })
}

function commitRename(row: CapturedRow): void {
  if (renamingUrl.value !== row.url) return
  emit('rename-row', { row, name: renameDraft.value })
  renamingUrl.value = null
}

function cancelRename(): void {
  renamingUrl.value = null
}

async function copyName(row: CapturedRow): Promise<void> {
  try {
    await window.api.clipboard.writeText(effectiveName(row))
    copiedUrl.value = row.url
    window.setTimeout(() => {
      if (copiedUrl.value === row.url) copiedUrl.value = null
    }, 1200)
  } catch {
    // clipboard indisponível — ignora silenciosamente
  }
}

const youtubeOutputFormats = [
  { value: 'mp4', label: 'MP4' },
  { value: 'mkv', label: 'MKV' },
  { value: 'webm', label: 'WebM' },
]

// ── Filter state ──────────────────────────────────────────────────────────────
const searchQuery = ref('')
const filterHosts = ref<string[]>([])
const filterSizeMin = ref<number>(0)
const filterSizeMax = ref<number>(0)
const filterOnlineOnly = ref(false)
const excludeRegex = ref('')
const showHostFilter = ref(false)

const availableHosts = computed(() => {
  const hosts = new Set<string>()
  for (const row of props.rows) {
    const host = row.module?.name ?? ''
    if (host) hosts.add(host)
  }
  return [...hosts].sort()
})

const filteredRows = computed(() => {
  const q = searchQuery.value.toLowerCase().trim()
  return props.rows.filter(row => {
    // Search by name
    if (q) {
      const name = (row.info?.name ?? row.displayName ?? '').toLowerCase()
      if (!name.includes(q)) return false
    }
    // Host filter
    if (filterHosts.value.length > 0) {
      const rowHost = row.module?.name ?? ''
      if (!filterHosts.value.includes(rowHost)) return false
    }
    // Size range (info.size is in bytes)
    const size = row.info?.size ?? 0
    if (filterSizeMin.value > 0 && size > 0 && size < filterSizeMin.value * 1_048_576) return false
    if (filterSizeMax.value > 0 && size > filterSizeMax.value * 1_048_576) return false
    // Online-only toggle
    if (filterOnlineOnly.value && row.availability === 'offline') return false
    if (excludeRegex.value.trim()) {
      try {
        const rule = new RegExp(excludeRegex.value.trim(), 'i')
        const haystack = `${row.info?.name ?? row.displayName ?? ''}\n${row.url}`
        if (rule.test(haystack)) return false
      } catch {
        // Regex incompleta durante a digitação: ignora até ficar válida.
      }
    }
    return true
  })
})

// Achata a lista filtrada intercalando um "cabeçalho" antes de cada grupo com
//2+ membros (ver PreviewGroup no LinkGrabber) — os membros do grupo ficam
// contíguos sob o cabeçalho, na ordem em que aparecem na lista filtrada,
// mesmo que a busca/filtro os tenha deixado não-adjacentes originalmente.
interface RenderEntry {
  key: string
  kind: 'header' | 'row' | 'child'
  group?: PreviewGroup
  row?: CapturedRow
  node?: DerivedChildNode<SelectableChild>
}

// Pastas (Mega, Gofile...) abrem na própria lista, mostrando os arquivos logo abaixo; o painel da
// direita continua mostrando a mesma árvore. A chave é o link da linha.
const expandedRows = ref<Set<string>>(new Set())

function canExpandRow(row: CapturedRow): boolean {
  return props.supportsChildSelection(row) && !!row.info?.children?.length
}

function isRowExpanded(row: CapturedRow): boolean {
  return expandedRows.value.has(row.url)
}

function toggleRowExpanded(row: CapturedRow): void {
  const next = new Set(expandedRows.value)
  if (next.has(row.url)) next.delete(row.url)
  else next.add(row.url)
  expandedRows.value = next
}

// A linha e, se estiver aberta, um item por arquivo (e subpasta) dela.
function rowEntries(row: CapturedRow): RenderEntry[] {
  const entries: RenderEntry[] = [{ key: row.url, kind: 'row', row }]
  if (canExpandRow(row) && isRowExpanded(row)) {
    for (const node of props.childNodes(row)) {
      entries.push({ key: `${row.url}::${node.key}`, kind: 'child', row, node })
    }
  }
  return entries
}
const renderEntries = computed<RenderEntry[]>(() => {
  // Um passe só. A versão anterior, para cada grupo, varria a lista inteira
  // de novo — com milhares de links isso travava a montagem e a virtualização
  // acabava desenhando uma janela vazia.
  const list = filteredRows.value
  const membersByGroup = new Map<string, RenderEntry[]>()
  const out: RenderEntry[] = []
  for (const row of list) {
    const group = props.rowPreviewGroup(row)
    if (!group) {
      out.push(...rowEntries(row))
      continue
    }
    let members = membersByGroup.get(group.key)
    if (!members) {
      members = []
      membersByGroup.set(group.key, members)
      out.push({ key: `header:${group.key}`, kind: 'header', group })
    }
    members.push(...rowEntries(row))
  }
  if (membersByGroup.size === 0) return out
  const flat: RenderEntry[] = []
  for (const entry of out) {
    flat.push(entry)
    if (entry.kind === 'header' && entry.group) {
      const members = membersByGroup.get(entry.group.key)
      if (members) flat.push(...members)
    }
  }
  return flat
})

// Debounce do 'filtered-change': ao processar muitos links de uma vez (ex.: 60), o
// filteredRows muda a cada linha e emitir toda hora fazia o capturador piscar.
let filteredChangeTimer: ReturnType<typeof setTimeout> | null = null
watch(
  filteredRows,
  (rows) => {
    if (filteredChangeTimer) clearTimeout(filteredChangeTimer)
    const urls = rows.map((row) => row.url)
    filteredChangeTimer = setTimeout(() => emit('filtered-change', urls), 250)
  },
  { immediate: true }
)

function toggleHostFilter(host: string): void {
  const idx = filterHosts.value.indexOf(host)
  if (idx === -1) {
    filterHosts.value = [...filterHosts.value, host]
  } else {
    filterHosts.value = filterHosts.value.filter(h => h !== host)
  }
}

function clearFilters(): void {
  searchQuery.value = ''
  filterHosts.value = []
  filterSizeMin.value = 0
  filterSizeMax.value = 0
  filterOnlineOnly.value = false
  excludeRegex.value = ''
}

const hasActiveFilters = computed(() =>
  searchQuery.value !== '' ||
  filterHosts.value.length > 0 ||
  filterSizeMin.value > 0 ||
  filterSizeMax.value > 0 ||
  filterOnlineOnly.value ||
  excludeRegex.value.trim() !== ''
)

function rowBadgeLabel(row: CapturedRow): string {
  if (row.loading) {
    return row.cachedInfo ? t('linkGrabberStatusCache') : t('linkGrabberStatusReading')
  }
  if (row.availability === 'offline') {
    return t('linkGrabberStatusOffline')
  }
  if (row.availability === 'no-space') {
    return t('linkGrabberStatusNoSpace')
  }
  if (row.error) {
    return t('error')
  }
  if (row.info?.isFolder) {
    return t('linkGrabberStatusFolder')
  }
  return t('linkGrabberStatusFile')
}

function childSelectionLabel(row: CapturedRow): string {
  return row.info?.isFolder ? t('linkGrabberSelectAllFolder') : 'Formato do video'
}

function selectedQualityLabel(row: CapturedRow): string {
  if (row.module?.id !== 'youtube') return ''
  const child = selectedYouTubeChild(row)
  if (!child) return ''
  return youtubeFormatLabel(child)
}

function availabilityLabel(row: CapturedRow): string {
  if (row.availability === 'online') return t('linkGrabberAvailabilityOnline')
  if (row.availability === 'offline') return t('linkGrabberAvailabilityOffline')
  if (row.availability === 'no-space') return t('linkGrabberAvailabilityNoSpace')
  if (row.loading) return t('linkGrabberAvailabilityChecking')
  return t('linkGrabberAvailabilityUnknown')
}

function checkboxValue(event: Event): boolean {
  return (event.target as HTMLInputElement).checked
}

function onToggleAll(event: Event): void {
  emit('toggle-all', checkboxValue(event))
}

function onToggleRow(row: CapturedRow, event: Event): void {
  emit('toggle-row', { row, checked: checkboxValue(event) })
}

function onJoinGroup(row: CapturedRow, event: Event): void {
  const groupKey = (event.target as HTMLSelectElement).value
  if (!groupKey) return
  emit('add-to-group', { row, groupKey })
  ;(event.target as HTMLSelectElement).value = ''
}

function onToggleChild(row: CapturedRow, child: SelectableChild, event: Event): void {
  emit('toggle-child', { row, child, checked: checkboxValue(event) })
}

function onToggleFolderNode(row: CapturedRow, node: DerivedChildNode<SelectableChild>, event: Event): void {
  emit('toggle-folder-node', { row, node, checked: checkboxValue(event) })
}

function isYouTubeFormatRow(row: CapturedRow): boolean {
  return row.module?.id === 'youtube' && !row.info?.isFolder
}

function youtubeSelectableChildren(row: CapturedRow): SelectableChild[] {
  return row.info?.children?.filter((child) => !!child.sourceUrl && !child.isFolder) ?? []
}

function selectedYouTubeChild(row: CapturedRow): SelectableChild | undefined {
  return youtubeSelectableChildren(row).find((child) => child.selected !== false)
    ?? youtubeSelectableChildren(row)[0]
}

function selectedYouTubeSourceUrl(row: CapturedRow): string {
  return selectedYouTubeChild(row)?.sourceUrl ?? ''
}

function selectedYouTubeFormatDetail(row: CapturedRow): string {
  const child = selectedYouTubeChild(row)
  return child ? youtubeFormatDetail(child) : ''
}

function onSelectYouTubeFormat(row: CapturedRow, event: Event): void {
  emit('select-youtube-format', {
    row,
    sourceUrl: (event.target as HTMLSelectElement).value,
  })
}

function onUpdateYouTubeBoolean(
  row: CapturedRow,
  key: 'youtubeDownloadThumbnail' | 'youtubeDownloadSubtitles' | 'youtubeMultiAudio' | 'youtubeSplitChapters' | 'youtubeDownloadPack',
  event: Event,
): void {
  emit('update-youtube-option', {
    row,
    key,
    value: checkboxValue(event),
  })
}

function onUpdateYouTubeString(row: CapturedRow, key: 'youtubeOutputFormat' | 'youtubeSubLangs', event: Event): void {
  emit('update-youtube-option', {
    row,
    key,
    value: (event.target as HTMLSelectElement | HTMLInputElement).value,
  })
}

// Mega bloqueia praticamente toda a rede Tor pro free tier (confirmado ao
// vivo: 100+ trocas de circuito, todas batendo 509) — avisa antes de marcar
// Tor obrigatório num download desse provider, pra não travar sem explicação.
const megaTorConfirmRow = ref<CapturedRow | null>(null)

function onUpdateTorRequired(row: CapturedRow, event: Event): void {
  const checked = checkboxValue(event)
  const target = event.target as HTMLInputElement
  if (checked && row.module?.id === 'mega') {
    target.checked = false
    megaTorConfirmRow.value = row
    return
  }
  emit('update-tor-required', { row, value: checked })
}

function confirmMegaTorRequired(): void {
  const row = megaTorConfirmRow.value
  megaTorConfirmRow.value = null
  if (!row) return
  emit('update-tor-required', { row, value: true })
}

function cancelMegaTorRequired(): void {
  megaTorConfirmRow.value = null
}

function youtubeFormatLabel(child: SelectableChild): string {
  const cleaned = child.filename
    .replace(/\s+#\S+$/i, '')
    .replace(/\s+/g, ' ')
    .trim()

  if (/^melhor qualidade/i.test(cleaned)) {
    const raw = cleaned.replace(/^Melhor qualidade\s*-\s*/i, '')
    return `Melhor qualidade: ${friendlyResolution(raw) || 'melhor disponível'}`
  }

  const parts = cleaned.split(' · ').map((part) => part.trim()).filter(Boolean)
  const rawResolution = parts.find((part) => /(\d{3,5}x\d{3,5}|\d{3,4}p|audio)/i.test(part)) ?? parts[0] ?? ''
  const resolution = friendlyResolution(rawResolution)
  const fps = parts.find((part) => /\d+\s*fps/i.test(part)) ?? ''
  const ext = parts.find((part) => /^(mp4|mkv|webm|m4a|opus|aac)$/i.test(part)) ?? ''
  const mediaKind = parts.some((part) => /^audio$/i.test(part) || /audio only/i.test(part))
    ? 'Áudio'
    : 'Vídeo'
  const displayResolution = mediaKind === 'Áudio' && resolution === 'somente áudio' ? '' : resolution
  return [mediaKind, displayResolution, fps, ext.toUpperCase()]
    .filter((part) => part.trim().length > 0)
    .join(' · ')
}

function youtubeFormatDetail(child: SelectableChild): string {
  return child.filename
    .replace(/\s+#\S+$/i, '')
    .replace(/\bvideo\+audio\b/i, 'vídeo + áudio')
    .replace(/\bvideo\b/i, 'vídeo')
    .replace(/\baudio\b/i, 'áudio')
    .trim()
}

function friendlyResolution(value: string): string {
  const trimmed = value.trim()
  const dimensions = trimmed.match(/(\d{3,5})x(\d{3,5})/)
  if (dimensions) {
    const width = Number(dimensions[1])
    const height = Number(dimensions[2])
    if (height >= 2160 || width >= 3840) return suffixFps(trimmed, '4K')
    if (height > 0) return suffixFps(trimmed, `${height}p`)
  }

  const progressive = trimmed.match(/\b(\d{3,4})p\b/i)
  if (progressive) {
    const height = Number(progressive[1])
    return suffixFps(trimmed, height >= 2160 ? '4K' : `${height}p`)
  }

  if (/audio/i.test(trimmed)) return 'somente áudio'
  return trimmed
}

function suffixFps(source: string, label: string): string {
  const fps = source.match(/\b(\d+)\s*fps\b/i)?.[1]
  return fps ? `${label} ${fps}fps` : label
}
</script>

<style scoped>
.captured-panel {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--border-color);
  border-radius: 12px;
  background: var(--bg-card);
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

.captured-list :deep(.virtual-row-shell + .virtual-row-shell .captured-row) {
  border-top: 1px solid rgba(126, 139, 164, 0.14);
}

.captured-row.unavailable {
  opacity: 0.74;
}

.captured-row.in-group {
  box-shadow: inset 2px 0 0 var(--accent-color);
}

.capture-group-header {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 100%;
  padding: 0 14px;
  color: var(--accent-color);
  font-size: 12px;
  font-weight: 700;
  background: color-mix(in srgb, var(--accent-color) 8%, transparent);
  border-radius: 10px;
}

.capture-group-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.capture-group-count {
  margin-left: auto;
  color: var(--text-muted);
  font-weight: 500;
  font-size: 11px;
}

.group-action-btn {
  white-space: nowrap;
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
  color: var(--text-muted);
}

.group-action-btn:hover {
  color: var(--accent-color);
}

.group-join-select {
  font-size: 11px;
  padding: 2px 6px;
  border-radius: 6px;
  border: 1px solid var(--border-color);
  background: var(--bg-card);
  color: var(--text-secondary);
  max-width: 110px;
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

.provider-row-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.provider-row-icon :deep(svg) {
  width: 24px;
  height: 24px;
  display: block;
}

.row-app-icon :deep(svg) {
  width: 100%;
  height: 100%;
  display: block;
}

.row-thumb {
  width: 40px;
  height: 28px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  overflow: hidden;
  border-radius: 3px;
}

.row-thumb-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}

.row-thumb-loading {
  width: 26px;
  height: 26px;
  border-radius: 3px;
  background: linear-gradient(90deg, var(--color-bg-3) 25%, var(--color-bg-2) 50%, var(--color-bg-3) 75%);
  background-size: 200% 100%;
  animation: shimmer 1.2s infinite;
}

.row-channel {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.row-channel-avatar {
  width: 14px;
  height: 14px;
  border-radius: 50%;
  object-fit: cover;
  display: block;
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

.row-rename-input {
  flex: 1;
  min-width: 0;
  font-size: 13px;
  font-weight: 600;
  color: var(--text-primary);
  background: var(--bg-primary, var(--surface-section));
  border: 1px solid var(--accent-color);
  border-radius: 6px;
  padding: 3px 8px;
}

.row-name-btn {
  flex-shrink: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border: 1px solid transparent;
  border-radius: 6px;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  font-size: 12px;
  transition: all 0.15s ease;
}

.row-name-btn:hover {
  color: var(--accent-color);
  background: color-mix(in srgb, var(--accent-color) 12%, transparent);
}

.row-name-btn .pi-check {
  color: #16a34a;
}

.quality-chip {
  color: var(--text-primary);
  font-weight: 700;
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

.row-badge.is-no-space {
  background: rgba(245, 158, 11, 0.14);
  color: #b45309;
}

.row-badge.is-known {
  gap: 4px;
  background: rgba(255, 152, 0, 0.14);
  color: #c97a00;
}

.row-badge.is-known .pi {
  font-size: 11px;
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

.row-destination {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  margin-top: 5px;
  font-size: 11px;
  color: var(--text-muted);
}

.row-destination i {
  color: #64748b;
  font-size: 12px;
}

.destination-path {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.destination-btn {
  flex-shrink: 0;
  border: 1px solid rgba(126, 139, 164, 0.22);
  border-radius: 7px;
  padding: 3px 8px;
  background: color-mix(in srgb, var(--bg-card) 92%, var(--accent-color));
  color: var(--text-primary);
  font-size: 10px;
  font-weight: 700;
  cursor: pointer;
}

.destination-btn:hover {
  border-color: color-mix(in srgb, var(--accent-color) 36%, var(--border-color));
  color: var(--accent-color);
}

.hash-chip {
  color: var(--text-primary);
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
}

.tor-required-check {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
  border: 1px solid rgba(126, 139, 164, 0.22);
  border-radius: 7px;
  padding: 3px 8px;
  font-size: 10px;
  font-weight: 700;
  color: var(--text-muted);
  cursor: pointer;
  user-select: none;
}

.tor-required-check:has(input:checked) {
  border-color: color-mix(in srgb, #8b5cf6 45%, var(--border-color));
  color: #8b5cf6;
  background: color-mix(in srgb, #8b5cf6 10%, transparent);
}

.tor-required-check input {
  accent-color: #8b5cf6;
  width: 13px;
  height: 13px;
  margin: 0;
}

.tor-required-icon {
  display: inline-flex;
  width: 13px;
  height: 13px;
}

.tor-required-icon :deep(svg) {
  width: 100%;
  height: 100%;
}

.youtube-langs-input {
  margin-top: 4px;
  width: 100%;
  max-width: 160px;
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 6px;
  padding: 3px 7px;
  font-size: 11px;
  color: var(--text-primary);
}

.row-actions {
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  justify-content: center;
  gap: 8px;
  margin-left: auto;
  flex-shrink: 0;
}

.row-actions-top,
.row-actions-bottom {
  display: inline-flex;
  align-items: center;
  gap: 8px;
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
  padding: 0;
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

.youtube-options {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 12px;
  border: 1px solid color-mix(in srgb, #ff0000 18%, var(--border-color));
  border-radius: 12px;
  background: color-mix(in srgb, #ff0000 4%, var(--bg-primary));
}

.youtube-option-grid {
  display: grid;
  grid-template-columns: minmax(220px, 1fr) minmax(120px, 180px);
  gap: 10px;
}

.youtube-field {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}

.youtube-field > span,
.youtube-extra-group > span {
  font-size: 11px;
  font-weight: 800;
  color: var(--text-secondary);
  text-transform: uppercase;
  letter-spacing: 0.4px;
}

.youtube-select {
  width: 100%;
  height: 32px;
  border: 1px solid var(--border-color);
  border-radius: 8px;
  background: var(--bg-card);
  color: var(--text-primary);
  font-size: 12px;
  padding: 0 9px;
  outline: none;
}

.youtube-select:focus {
  border-color: var(--accent-color);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent-color) 16%, transparent);
}

.youtube-detail {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-muted);
  font-size: 11px;
}

.youtube-extra-groups {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}

.youtube-extra-group {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.youtube-check-option {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 28px;
  padding: 0 9px;
  border: 1px solid color-mix(in srgb, var(--border-color) 80%, transparent);
  border-radius: 8px;
  background: var(--bg-card);
  color: var(--text-secondary);
  font-size: 12px;
  font-weight: 600;
}

.youtube-check-option input {
  accent-color: var(--accent-color);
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
  height: 100%;
  box-sizing: border-box;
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

/* O nome do arquivo quebra em até 2 linhas (o painel é estreito); o nome inteiro aparece ao passar o mouse. */
.child-name .child-name-text {
  white-space: normal;
  overflow-wrap: anywhere;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  line-height: 1.25;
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

.child-app-icon :deep(svg) {
  display: block;
  width: 100%;
  height: 100%;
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

/* ── Filter bar ──────────────────────────────────────────────────────────── */
.filter-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  border-bottom: 1px solid rgba(126, 139, 164, 0.16);
  position: relative;
  background: var(--bg-card);
}

.filter-search {
  flex: 1;
  min-width: 160px;
  background: color-mix(in srgb, var(--bg-primary) 80%, var(--bg-card));
  border: 1px solid var(--border-color);
  border-radius: 8px;
  color: var(--text-primary);
  font-size: 12px;
  padding: 6px 10px;
  outline: none;
  transition: border-color 0.15s;
}

.filter-search::placeholder {
  color: var(--text-muted);
}

.filter-search:focus {
  border-color: var(--accent-color);
}

.filter-chips {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.filter-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 5px 10px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 600;
  color: var(--text-muted);
  background: rgba(126, 139, 164, 0.1);
  border: 1px solid transparent;
  cursor: pointer;
  transition: background 0.15s, border-color 0.15s, color 0.15s;
  user-select: none;
}

.filter-chip input[type="checkbox"] {
  display: none;
}

.filter-chip:hover {
  background: rgba(126, 139, 164, 0.18);
  color: var(--text-primary);
}

.filter-chip.active {
  background: color-mix(in srgb, var(--accent-color) 14%, transparent);
  border-color: color-mix(in srgb, var(--accent-color) 40%, transparent);
  color: var(--accent-color);
}

.filter-hosts-btn {
  border: 1px solid rgba(126, 139, 164, 0.22);
  background: var(--bg-card);
}

.filter-hosts-btn.active {
  background: color-mix(in srgb, var(--accent-color) 14%, transparent);
  border-color: color-mix(in srgb, var(--accent-color) 40%, transparent);
  color: var(--accent-color);
}

.filter-clear-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 24px;
  height: 24px;
  border-radius: 999px;
  border: 1px solid rgba(239, 83, 80, 0.3);
  background: rgba(239, 83, 80, 0.08);
  color: #d64541;
  cursor: pointer;
  font-size: 10px;
  transition: background 0.15s;
  flex-shrink: 0;
}

.filter-clear-btn:hover {
  background: rgba(239, 83, 80, 0.16);
}

.filter-size {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}

.filter-size-input {
  width: 64px;
  background: color-mix(in srgb, var(--bg-primary) 80%, var(--bg-card));
  border: 1px solid var(--border-color);
  border-radius: 6px;
  color: var(--text-primary);
  font-size: 11px;
  padding: 5px 6px;
  outline: none;
  transition: border-color 0.15s;
  text-align: center;
}

.filter-size-input::placeholder {
  color: var(--text-muted);
  font-size: 10px;
}

.filter-size-input:focus {
  border-color: var(--accent-color);
}

.filter-size-sep {
  color: var(--text-muted);
  font-size: 12px;
}

.filter-size-label {
  font-size: 11px;
  color: var(--text-muted);
  font-weight: 600;
}

.host-filter-dropdown {
  position: absolute;
  top: calc(100% + 4px);
  left: 14px;
  z-index: 100;
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 10px;
  padding: 6px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 180px;
  box-shadow: 0 8px 24px rgba(0, 0, 0, 0.18);
}

.host-filter-item {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 7px 10px;
  border-radius: 7px;
  font-size: 12px;
  color: var(--text-secondary);
  cursor: pointer;
  transition: background 0.1s;
  user-select: none;
}

.host-filter-item:hover {
  background: rgba(126, 139, 164, 0.1);
}

.host-filter-item.active {
  background: color-mix(in srgb, var(--accent-color) 12%, transparent);
  color: var(--accent-color);
}

.host-filter-item input[type="checkbox"] {
  accent-color: var(--accent-color);
}

@media (max-width: 760px) {
  .youtube-option-grid {
    grid-template-columns: 1fr;
  }
}

.mega-tor-backdrop {
  position: fixed;
  inset: 0;
  z-index: 1000;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(0, 0, 0, 0.55);
}

.mega-tor-modal {
  width: min(420px, 90vw);
  border-radius: 12px;
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  padding: 18px;
  box-shadow: 0 20px 60px rgba(0, 0, 0, 0.4);
}

.mega-tor-header {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 10px;
  color: #f59e0b;
}

.mega-tor-header strong {
  color: var(--text-primary);
  font-size: 14px;
}

.mega-tor-modal p {
  margin: 0 0 16px;
  font-size: 12.5px;
  line-height: 1.5;
  color: var(--text-secondary);
}

.mega-tor-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.mega-tor-actions .toolbar-btn {
  padding: 7px 14px;
  border-radius: 8px;
  border: 1px solid var(--border-color);
  background: transparent;
  color: var(--text-primary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.mega-tor-actions .toolbar-btn:hover {
  border-color: color-mix(in srgb, var(--accent-color) 40%, var(--border-color));
}

.mega-tor-confirm {
  background: color-mix(in srgb, #f59e0b 15%, var(--bg-card));
  border-color: color-mix(in srgb, #f59e0b 40%, var(--border-color)) !important;
  color: #f59e0b;
}

/* ── Tabela de links + painel de visualização à direita (estilo JDownloader) ───────────────── */
.captured-body {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(320px, 400px);
}

.captured-table {
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  border-right: 1px solid var(--border-color);
}

.captured-table-head,
.captured-row {
  display: grid;
  grid-template-columns: 24px 24px minmax(0, 1fr) 118px 84px 92px;
  align-items: center;
  column-gap: 10px;
  padding: 0 12px;
}

.captured-table-head {
  flex: 0 0 auto;
  height: 32px;
  border-bottom: 1px solid var(--border-color);
  color: var(--text-muted);
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.02em;
  text-transform: uppercase;
}

.col-right {
  text-align: right;
  justify-self: end;
}

.captured-row {
  height: 100%;
  cursor: pointer;
  transition: background 0.1s ease;
}

.captured-row:hover {
  background: color-mix(in srgb, var(--accent-color) 5%, transparent);
}

.captured-row.selected {
  background: color-mix(in srgb, var(--accent-color) 12%, transparent);
}

.captured-row .row-icon {
  width: 20px;
  height: 20px;
}

.captured-row .provider-row-icon :deep(svg),
.captured-row .row-app-icon :deep(svg) {
  width: 20px;
  height: 20px;
}

.cell-name {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 8px;
}

.cell-name .row-title {
  flex: 0 1 auto;
}

.row-expand {
  flex: 0 0 auto;
  width: 20px;
  height: 20px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border: 0;
  border-radius: 5px;
  background: transparent;
  color: var(--text-secondary);
  cursor: pointer;
}

.row-expand:hover {
  background: color-mix(in srgb, var(--accent-color) 14%, transparent);
  color: var(--text-primary);
}

.row-expand .pi {
  font-size: 11px;
}

/* Arquivos de uma pasta aberta na lista: mais discretos e recuados, com o nome inteiro à mostra. */
.captured-row.child-entry {
  background: color-mix(in srgb, var(--text-primary) 3%, transparent);
}

.captured-row.child-entry .child-entry-title {
  font-weight: 500;
  font-size: 12.5px;
}

.cell-host,
.cell-size {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-secondary);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.captured-row .row-badge {
  justify-self: start;
  max-width: 100%;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.captured-detail {
  min-width: 0;
  min-height: 0;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 16px;
  background: color-mix(in srgb, var(--bg-primary) 60%, var(--bg-card));
}

.detail-head {
  display: flex;
  align-items: center;
  gap: 10px;
}

.detail-icon {
  flex: 0 0 auto;
  width: 40px;
  height: 40px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background-size: contain;
  background-position: center;
  background-repeat: no-repeat;
}

.detail-icon :deep(svg) {
  width: 38px;
  height: 38px;
}

.detail-title {
  flex: 1;
  min-width: 0;
}

.detail-title strong {
  display: block;
  font-size: 14px;
  line-height: 1.35;
  overflow-wrap: anywhere;
}

.detail-facts {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 7px 14px;
  margin: 0;
  font-size: 12px;
}

.detail-facts > div {
  display: contents;
}

.detail-facts dt {
  color: var(--text-muted);
}

.detail-facts dd {
  margin: 0;
  min-width: 0;
  color: var(--text-primary);
  overflow-wrap: anywhere;
}

.detail-url {
  color: var(--text-secondary);
  font-size: 11px;
  word-break: break-all;
  display: -webkit-box;
  -webkit-line-clamp: 3;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.detail-channel {
  display: flex;
  align-items: center;
  gap: 6px;
}

.detail-error {
  margin: 0;
  padding: 8px 10px;
  border-radius: 8px;
  background: rgba(239, 83, 80, 0.1);
  color: #ef5350;
  font-size: 12px;
  line-height: 1.45;
}

.detail-section {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.detail-section .row-destination {
  margin-top: 0;
}

.detail-label {
  color: var(--text-muted);
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.04em;
  text-transform: uppercase;
}

.detail-inline {
  flex-direction: row;
  flex-wrap: wrap;
  align-items: center;
  gap: 10px;
}

.detail-empty {
  margin: auto;
  max-width: 220px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  color: var(--text-muted);
  font-size: 12px;
  text-align: center;
}

.detail-empty .pi {
  font-size: 20px;
}

/* O botão "Tirar do grupo" é largo (ícone + texto), não o quadrado de 28px das ações da linha. */
.detail-inline .group-action-btn {
  width: auto;
  height: 28px;
  padding: 0 10px;
  gap: 6px;
}

.detail-inline .tor-required-check {
  padding: 5px 10px;
  font-size: 11px;
}

@media (max-width: 1100px) {
  .captured-body {
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: minmax(0, 1fr) minmax(200px, 40%);
  }

  .captured-table {
    border-right: 0;
    border-bottom: 1px solid var(--border-color);
  }
}
</style>
