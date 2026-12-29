<template>
  <div class="download-list" :class="[`density-${uiDensity}`, { 'queue-panel-collapsed': queuePanelCollapsed, 'calm-animations': statActiveCount > 3 }]">
    <!-- Cartões de resumo (dashboard) -->
    <div class="stat-cards">
      <div class="stat-card">
        <div class="stat-head">
          <span>Downloads ativos</span>
          <span class="stat-icon accent"><i class="pi pi-download"></i></span>
        </div>
        <strong class="stat-value">{{ statActiveCount }}</strong>
        <span class="stat-sub">de {{ items.length }}</span>
      </div>
      <div class="stat-card stat-card-speed">
        <svg class="speed-card-chart" viewBox="0 0 360 150" preserveAspectRatio="none" aria-hidden="true">
          <defs>
            <linearGradient id="speed-card-fill" x1="0" x2="0" y1="0" y2="1">
              <stop offset="0%" stop-color="currentColor" stop-opacity=".18" />
              <stop offset="100%" stop-color="currentColor" stop-opacity="0" />
            </linearGradient>
          </defs>
          <path class="speed-card-grid" d="M0 36H360M0 75H360M0 114H360M72 0V150M144 0V150M216 0V150M288 0V150" />
          <path class="speed-card-area" :d="statSpeedChartArea" />
          <path class="speed-card-line speed-card-line-back" :d="statSpeedChartPath" />
          <path class="speed-card-line speed-card-line-front" :d="statSpeedChartPath" />
        </svg>
        <div class="stat-head">
          <span>Velocidade atual</span>
          <span class="stat-icon green"><i class="pi pi-chart-line"></i></span>
        </div>
        <strong class="stat-value">{{ formatSpeed(statSpeedSmoothed) }}</strong>
        <span class="stat-sub">Máxima: {{ formatSpeed(statMaxSpeedBps) }}</span>
      </div>
      <div class="stat-card">
        <div class="stat-head">
          <span>Arquivos concluídos</span>
          <span class="stat-icon purple"><i class="pi pi-check-circle"></i></span>
        </div>
        <strong class="stat-value">{{ statCompletedCount }}</strong>
        <span class="stat-sub">Concluídos na lista</span>
      </div>
      <div class="stat-card">
        <div class="stat-head">
          <span>Tempo restante</span>
          <span class="stat-icon amber"><i class="pi pi-clock"></i></span>
        </div>
        <strong class="stat-value">{{ statRemainingSecs > 0 ? formatEta(statRemainingSecs) : '—' }}</strong>
        <span class="stat-sub">Maior ETA ativo</span>
      </div>
    </div>

    <div class="download-list-body">
    <!-- Empty state -->
    <div v-if="items.length === 0 && skeletonCount === 0" class="empty-state">
      <div class="empty-icon">
        <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48" fill="none" width="48" height="48">
          <circle cx="24" cy="24" r="22" stroke="currentColor" stroke-width="1.5" opacity="0.3"/>
          <path d="M24 14 L24 30 M18 25 L24 32 L30 25" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>
          <path d="M16 36 H32" stroke="currentColor" stroke-width="2" stroke-linecap="round"/>
        </svg>
      </div>
      <p class="empty-title">{{ (skeletonCount ?? 0) > 0 ? 'Preparando download' : 'Nenhum download ativo' }}</p>
      <p class="empty-sub">
        {{ (skeletonCount ?? 0) > 0 ? 'Lendo metadados e adicionando à fila...' : 'Cole um link, arraste um arquivo ou importe um container para começar' }}
      </p>
      <div class="empty-actions">
        <button class="empty-primary" @click="$emit('open-grabber')">
          <i class="pi pi-link"></i>
          Capturar links
        </button>
        <button class="empty-secondary" @click="chooseOutputDir">
          <i class="pi pi-folder"></i>
          Pasta destino
        </button>
        <button class="empty-secondary" @click="hydrate">
          <i class="pi pi-refresh"></i>
          Atualizar
        </button>
      </div>
    </div>

    <aside v-if="items.length > 0" class="package-sidebar" aria-label="Tags">
      <button
        class="package-node"
        :class="{ active: selectedPackageId === 'all' }"
        @click="selectedPackageId = 'all'"
      >
        <span class="package-status-dot ok"></span>
        <span class="package-node-label">Todos</span>
        <span class="package-node-count">{{ items.length }}</span>
      </button>
      <button
        v-for="tag in typeTags"
        :key="tag.id"
        class="package-node"
        :class="{ active: selectedPackageId === tag.id }"
        @click="selectedPackageId = tag.id"
      >
        <span class="package-color-dot" :style="{ backgroundColor: tag.color }"></span>
        <span class="package-node-label">{{ tag.label }}</span>
        <span class="package-node-count">{{ tag.count }}</span>
      </button>
    </aside>

    <!-- Download items -->
      <div
        v-if="items.length > 0 || skeletonCount > 0"
        ref="itemsContainerRef"
        class="items-container"
        @scroll="onListScroll"
        @dragover.prevent
        @drop.self.prevent="dropOutsidePackage"
        @mousedown="startMarquee"
      >
      <div v-if="marqueeActive" class="marquee-box" :style="marqueeStyle"></div>
      <div v-if="items.length > 0 || skeletonCount > 0" class="list-toolbar">
        <span class="list-count">
          {{ orderedItems.length }} item(ns)
          <template v-if="(skeletonCount ?? 0) > 0"> · adicionando {{ skeletonCount }}</template>
        </span>
        <div class="toolbar-actions">
          <div class="sort-menu-wrap">
            <button
              class="toolbar-btn sort-cycle-btn"
              :class="{ active: sortMenuOpen }"
              :title="`Ordenar por ${currentSortLabel}`"
              aria-haspopup="listbox"
              :aria-expanded="sortMenuOpen"
              @click.stop="sortMenuOpen = !sortMenuOpen"
            >
              <i class="pi pi-sort-alt"></i>
              {{ currentSortLabel }}
              <i class="pi pi-angle-down sort-caret"></i>
            </button>
            <div v-if="sortMenuOpen" class="sort-menu" role="listbox" @click.stop>
              <button
                v-for="option in sortOptions"
                :key="option.value"
                class="sort-menu-item"
                :class="{ active: sortMode === option.value }"
                role="option"
                :aria-selected="sortMode === option.value"
                @click="pickSortMode(option.value)"
              >
                <i
                  class="pi"
                  :class="sortMode === option.value ? 'pi-check' : 'pi-circle'"
                ></i>
                {{ option.label }}
              </button>
            </div>
          </div>
          <button
            v-if="hasActiveDownloads"
            class="toolbar-btn"
            :disabled="bulkPauseBusy"
            title="Pausar todos os downloads (preserva o progresso)"
            @click="pauseAllDownloads"
          >
            <i class="pi pi-pause"></i>
            Pausar todos
          </button>
          <button
            v-else-if="hasPausedDownloads"
            class="toolbar-btn"
            :disabled="bulkPauseBusy"
            title="Retomar todos os downloads pausados"
            @click="resumeAllDownloads"
          >
            <i class="pi pi-play"></i>
            Retomar todos
          </button>
          <button
            class="toolbar-btn"
            :disabled="finishedCount === 0"
            title="Remover downloads encerrados da lista"
            @click="clearFinished"
          >
            Limpar concluídos
          </button>
          <div class="display-menu-wrap">
            <button
              class="toolbar-btn"
              :class="{ active: displayMenuOpen }"
              title="Configurar exibição da lista"
              @click.stop="toggleDisplayMenu"
            >
              <i class="pi pi-sliders-h"></i>
              Exibição
            </button>
            <div v-if="displayMenuOpen" class="display-menu" @click.stop>
              <div class="display-menu-section">
                <span class="display-menu-label">Densidade</span>
                <div class="density-toggle">
                  <button
                    v-for="opt in densityOptions"
                    :key="opt.value"
                    class="density-btn"
                    :class="{ active: uiDensity === opt.value }"
                    :title="opt.label"
                    @click="setDensity(opt.value)"
                  >
                    <i :class="opt.icon"></i>
                  </button>
                </div>
              </div>
              <div class="display-menu-section">
                <span class="display-menu-label">Campos visíveis</span>
                <div class="display-fields">
                  <label
                    v-for="col in columnOptions"
                    :key="col.id"
                    class="display-field"
                  >
                    <input
                      type="checkbox"
                      :checked="hasColumn(col.id)"
                      @change="toggleColumn(col.id)"
                    />
                    <span>{{ col.label }}</span>
                  </label>
                </div>
              </div>
              <div class="display-menu-section">
                <label class="display-field display-toggle-row">
                  <input
                    type="checkbox"
                    :checked="reorderAnimations"
                    @change="toggleReorderAnimations"
                  />
                  <span>Animação suave ao reordenar</span>
                </label>
              </div>
            </div>
          </div>
        </div>
      </div>
      <div v-if="selectedDownloadIds.size > 0" class="selection-bar">
        <span class="selection-bar-count">
          <i class="pi pi-check-square"></i>
          {{ t('selectedCount', { n: selectedDownloadIds.size }) }}
        </span>
        <button
          v-if="canBulkResume"
          class="toolbar-btn"
          :title="t('resumeSelectedTitle')"
          @click="runBulkAction('resume')"
        >
          <i class="pi pi-play"></i>
          {{ t('resumeSelected') }}
        </button>
        <button
          v-if="canBulkPause"
          class="toolbar-btn"
          :title="t('pauseSelectedTitle')"
          @click="runBulkAction('pause')"
        >
          <i class="pi pi-pause"></i>
          {{ t('pauseSelected') }}
        </button>
        <button
          v-if="canBulkRemove"
          class="toolbar-btn"
          :title="t('removeSelectedTitle')"
          @click="runBulkAction('remove')"
        >
          <i class="pi pi-trash"></i>
          {{ t('removeSelected') }}
        </button>
        <button class="toolbar-btn" :title="t('selectAllTitle')" @click="selectAllVisibleDownloads">
          <i class="pi pi-list"></i>
          {{ t('selectAll') }}
        </button>
        <button
          class="toolbar-btn selection-bar-clear"
          :title="t('clearSelectionTitle')"
          @click="clearDownloadSelection"
        >
          <i class="pi pi-times"></i>
          {{ t('clearSelection') }}
        </button>
      </div>
      <div class="items-stack">
        <div class="download-table-header" aria-hidden="true">
          <span></span>
          <span></span>
          <span>Nome</span>
          <span>Tamanho</span>
          <span>Status</span>
          <span>Velocidade</span>
          <span>Tempo restante</span>
          <span>Adicionado</span>
          <span></span>
        </div>
        <div v-if="visibleLayout.top > 0" :style="{ height: `${visibleLayout.top}px` }"></div>
        <!-- FLIP só na lista pequena: com virtualização, a troca de nós visíveis
             pode animar fora da viewport e causar saltos na rolagem. -->
        <TransitionGroup
          tag="div"
          name="reorder"
          class="items-stack-rows"
          :class="{ 'reorder-animate': animateReorder }"
          :css="animateReorder"
          :data-list-count="items.length"
          :data-layout-count="layoutRows.length"
        >
        <template v-for="item in visibleLayout.rows" :key="`${item.id}:${rowLayoutVersion}`">
        <div
          v-if="packageHeaderFor(item)"
          class="package-parent-row"
          :class="{ 'package-drop-target': packageDropTargetId === item.packageId }"
          role="button"
          tabindex="0"
          :aria-expanded="!isPackageCollapsed(item.packageId)"
          @dragover.prevent="markPackageDropTarget(item.packageId)"
          @dragleave="clearPackageDropTarget(item.packageId)"
          @drop.stop.prevent="dropIntoPackage(item.packageId!, $event)"
          @click="togglePackage(item.packageId!)"
          @keydown.enter.prevent="togglePackage(item.packageId!)"
          @keydown.space.prevent="togglePackage(item.packageId!)"
        >
          <span class="package-tree-stem" aria-hidden="true"><i class="pi pi-sitemap"></i></span>
          <div
            class="provider-icon package-parent-icon"
            v-html="leadingIconSvg(item)"
            :style="leadingIconStyle(item)"
            :title="moduleLabel(item.moduleId)"
          ></div>
          <div class="package-parent-data">
          <div class="package-parent-copy">
            <strong>{{ packageNameFor(item) }}</strong>
            <span>
              {{ moduleLabel(item.moduleId) }} · {{ packageItemCount(item.packageId) }} arquivo(s)
            </span>
          </div>
          <div class="package-parent-size">
            <template v-if="packageAggregate(item.packageId).totalSize > 0">
              {{ formatBytes(packageAggregate(item.packageId).totalDownloaded) }} /
              {{ formatBytes(packageAggregate(item.packageId).totalSize) }}
            </template>
            <template v-else>—</template>
          </div>
          <div class="package-parent-status">
            <span
              class="status-badge"
              :class="packageAggregate(item.packageId).mixed ? 'badge-mixed' : `badge-${packageAggregate(item.packageId).representativeMember?.status}`"
            >
              <span
                class="badge-dot"
                :class="packageAggregate(item.packageId).mixed ? 'dot-mixed' : `dot-${packageAggregate(item.packageId).representativeMember?.status}`"
              ></span>
              {{ packageAggregate(item.packageId).mixed
                ? 'Misto'
                : (packageAggregate(item.packageId).representativeMember
                    ? statusTextValue(packageAggregate(item.packageId).representativeMember!)
                    : '—') }}
            </span>
            <div class="progress-track">
              <div
                class="progress-fill"
                :style="{ width: packageAggregate(item.packageId).percent + '%', background: packageProgressColor(packageAggregate(item.packageId)) }"
              ></div>
            </div>
          </div>
          <div class="package-parent-speed">
            {{ packageAggregate(item.packageId).totalSpeedBps > 0 ? formatSpeed(packageAggregate(item.packageId).totalSpeedBps) : '—' }}
          </div>
          <div class="package-parent-eta">
            {{ packageAggregate(item.packageId).maxEtaSec > 0 ? `${formatEta(packageAggregate(item.packageId).maxEtaSec)} restante` : '—' }}
          </div>
          <div class="package-parent-date">
            {{ packageAggregate(item.packageId).latestAddedAt ? formatDateTime(packageAggregate(item.packageId).latestAddedAt) : '—' }}
          </div>
          <div class="package-parent-actions" @click.stop>
            <button
              v-if="packageActions(item.packageId).canPause"
              class="action-btn"
              title="Pausar todos os arquivos"
              aria-label="Pausar todos os arquivos"
              @click="pausePackage(item.packageId!)"
            ><i class="pi pi-pause"></i></button>
            <button
              v-else-if="packageActions(item.packageId).canResume"
              class="action-btn"
              title="Retomar todos os arquivos"
              aria-label="Retomar todos os arquivos"
              @click="resumePackage(item.packageId!)"
            ><i class="pi pi-play"></i></button>
            <button
              v-if="packageActions(item.packageId).canCancel"
              class="action-btn cancel-btn"
              title="Cancelar todos os arquivos"
              aria-label="Cancelar todos os arquivos"
              @click="cancelPackage(item.packageId!)"
            ><i class="pi pi-times"></i></button>
            <i
              class="package-collapse-indicator pi"
              :class="isPackageCollapsed(item.packageId) ? 'pi-chevron-right' : 'pi-chevron-down'"
              aria-hidden="true"
            ></i>
          </div>
          </div>
        </div>
        <div
          v-if="!item.packageId || !isPackageCollapsed(item.packageId)"
          v-memo="rowMemoKey(item)"
          class="download-card"
          :class="[`status-bg-${item.status}`, { 'status-flash': flashingIds.has(item.id), 'card-pinned': item.pinned, selected: selectedDownloadIds.has(item.id), 'package-child-row': !!item.packageId }]"
          :data-download-id="item.id"
          :draggable="dragArmedId === item.id"
          @mousedown="armRowDrag(item, $event)"
          @mouseup="disarmRowDrag"
          @mouseleave="disarmRowDrag"
          @dragstart="startPackageDrag(item, $event)"
          @dragend="endPackageDrag"
          @contextmenu.prevent="openContextMenu(item, $event)"
          @click="toggleDetailsFromCard(item, $event)"
        >
          <!-- Indicador de seleção (não é mais clicável por si só — o clique na
               linha inteira é que seleciona, item 6). Só aparece quando o item
               está selecionado, pra dar feedback visual sem ocupar espaço com
               um controle interativo à parte. -->
          <span class="row-select-indicator">
            <i v-if="selectedDownloadIds.has(item.id)" class="pi pi-check"></i>
          </span>
          <!-- Left: provider icon -->
          <div
            v-if="item.packageId && hasColumn('host')"
            class="provider-icon package-child-file-icon"
            :title="fileTypeLabel(item)"
          >
            <span
              v-if="childAppIcon(item.title || item.url)"
              class="package-child-app-icon"
              role="img"
              :aria-label="fileTypeLabel(item)"
              v-html="childAppIcon(item.title || item.url)?.svg"
            ></span>
            <span
              v-else
              class="child-icon package-child-fallback-icon"
              :class="getFileIcon(item.title || item.url, undefined, item.isFolder).className"
              role="img"
              :aria-label="getFileIcon(item.title || item.url, undefined, item.isFolder).alt"
            ></span>
          </div>
          <div
            v-else-if="hasColumn('host') && item.moduleId === 'youtube' && (item.thumbnailData || item.thumbnailUrl)"
            class="provider-icon provider-icon-thumb"
            :title="moduleLabel(item.moduleId)"
          >
            <img :src="item.thumbnailData || item.thumbnailUrl" class="item-thumb-img" />
          </div>
          <div
            v-else-if="hasColumn('host')"
            class="provider-icon"
            v-html="leadingIconSvg(item)"
            :style="leadingIconStyle(item)"
            :title="moduleLabel(item.moduleId)"
          ></div>

          <!-- Center: info -->
          <div class="item-body">
            <!-- Row 1: filename + status + quick actions -->
            <div class="item-header">
              <div class="item-title-wrap">
                <template v-if="hasColumn('name')">
                <span
                  v-tooltip.bottom="{ value: item.title || item.url, showDelay: 220, hideDelay: 80 }"
                  class="item-title"
                >{{ item.title || item.url }}</span>
                </template>
                <span
                  v-if="isApiDownload(item)"
                  class="api-indicator"
                  :title="`Adicionado via ${viaLabel(item)}`"
                >
                  <i class="pi pi-sparkles"></i> {{ viaLabel(item) }}
                </span>
                <span
                  v-if="item.pinned"
                  class="pin-indicator"
                  title="Fixado no topo"
                >
                  <i class="pi pi-star-fill"></i>
                </span>
                <!-- Metadados em uma segunda linha compacta, sob o título. -->
                <div class="item-subtitle item-subtitle-inline">
                  <span v-if="hasColumn('host')" class="meta-host" :title="moduleLabel(item.moduleId)">
                    <i class="pi pi-globe"></i>
                    {{ moduleLabel(item.moduleId) }}
                  </span>
                  <template v-if="item.channelName">
                    <span class="meta-sep">·</span>
                    <span class="item-channel-inline">
                      <img v-if="item.channelThumbnailUrl" :src="item.channelThumbnailUrl" class="item-channel-avatar" />
                      {{ item.channelName }}
                    </span>
                  </template>
                  <template v-if="item.durationSecs">
                    <span class="meta-sep">·</span>
                    <span class="meta-duration">{{ formatMediaDuration(item.durationSecs) }}</span>
                  </template>
                  <template v-if="item.isFolder && (item.children?.length ?? 0) > 0">
                    <span class="meta-sep">·</span>
                    <span class="meta-size">{{ item.children?.length }} item(ns)</span>
                  </template>
                  <template v-if="networkRouteLabel(item) !== 'Conexão direta'">
                    <span class="meta-sep">·</span>
                    <span class="meta-network" :title="networkRouteLabel(item)">
                      <span v-if="flagClass(item.networkRoute?.exitCountryCode)" :class="flagClass(item.networkRoute?.exitCountryCode)"></span>
                      {{ networkRouteLabel(item) }}
                    </span>
                  </template>
                </div>
              </div>
              <div class="item-actions">
                <span v-if="selectedDownloadIds.has(item.id)" class="selection-badge">
                  {{ selectedDownloadIds.size }}
                </span>

                <!-- Ações rápidas (info operacional de volta, no layout novo) -->
                <div class="quick-actions" @click.stop>
                  <button
                    v-if="actionsFor(item).canPause"
                    class="action-btn"
                    title="Pausar"
                    aria-label="Pausar"
                    @click="pause(item.id)"
                  >
                    <i class="pi pi-pause"></i>
                  </button>
                  <button
                    v-if="actionsFor(item).canResume"
                    class="action-btn"
                    title="Retomar"
                    aria-label="Retomar"
                    @click="resume(item.id)"
                  >
                    <i class="pi pi-play"></i>
                  </button>
                  <button
                    v-if="actionsFor(item).canForce"
                    class="action-btn"
                    title="Forçar agora"
                    aria-label="Forçar agora"
                    @click="force(item.id)"
                  >
                    <i class="pi pi-bolt"></i>
                  </button>
                  <button
                    v-if="actionsFor(item).canOpenCaptcha"
                    class="action-btn"
                    :title="item.captchaType === 'manual' ? 'Abrir confirmação no host' : 'Resolver captcha'"
                    :aria-label="item.captchaType === 'manual' ? 'Abrir confirmação no host' : 'Resolver captcha'"
                    @click="openCaptcha(item.id)"
                  >
                    <i class="pi pi-shield"></i>
                  </button>
                  <button
                    v-if="actionsFor(item).canCancel"
                    class="action-btn cancel-btn"
                    title="Cancelar"
                    aria-label="Cancelar"
                    @click="cancel(item.id)"
                  >
                    <i class="pi pi-times"></i>
                  </button>
                  <button
                    v-if="actionsFor(item).canRetry"
                    class="action-btn"
                    title="Tentar novamente"
                    aria-label="Tentar novamente"
                    @click="retry(item.id)"
                  >
                    <i class="pi pi-refresh"></i>
                  </button>
                  <button
                    v-if="actionsFor(item).canOpenFolder"
                    class="action-btn open-btn"
                    title="Mostrar na pasta"
                    aria-label="Mostrar na pasta"
                    @click="openFolder(item.outputPath!)"
                  >
                    <i class="pi pi-folder-open"></i>
                  </button>
                  <button
                    v-if="item.isFolder && (item.children?.length ?? 0) > 0"
                    class="action-btn"
                    :title="isExpanded(item.id) ? 'Ocultar itens' : 'Mostrar itens'"
                    :aria-label="isExpanded(item.id) ? 'Ocultar itens' : 'Mostrar itens'"
                    @click="toggleFolder(item.id)"
                  >
                    <i class="pi" :class="isExpanded(item.id) ? 'pi-chevron-up' : 'pi-chevron-down'"></i>
                  </button>
                </div>

                <button
                  class="action-btn"
                  title="Mais ações"
                  aria-label="Mais ações"
                  @click.stop="openContextMenu(item, $event)"
                >
                  <i class="pi pi-ellipsis-v"></i>
                </button>
              </div>
            </div>

            <div class="table-status-cell">
              <span
                v-if="hasColumn('status')"
                class="status-badge"
                :class="[`badge-${item.status}`, { 'badge-connecting-tor': isConnectingViaTorNow(item, nowTick) }]"
              >
                <span
                  class="badge-dot"
                  :class="[`dot-${item.status}`, { 'dot-connecting-tor': isConnectingViaTorNow(item, nowTick) }]"
                ></span>
                {{ showYouTubeStages(item) ? youtubeCurrentStageLabel(item) : statusTextValue(item) }}
              </span>
              <div v-if="hasColumn('progress')" class="progress-track">
                <div v-if="isDetailExpanded(item.id) && downloadSegments(item)" class="progress-segments">
                  <div
                    v-for="(seg, i) in downloadSegments(item)"
                    :key="i"
                    class="progress-segment"
                  >
                    <div
                      class="progress-fill"
                      :class="{ 'progress-shimmer': item.status === 'downloading' }"
                      :style="{ width: seg + '%', background: getProgressColor(item) }"
                    ></div>
                  </div>
                </div>
                <div
                  v-else
                  class="progress-fill"
                  :class="{ 'progress-shimmer': item.status === 'downloading' || item.status === 'verifying' }"
                  :style="{
                    width: item.percent + '%',
                    background: getProgressColor(item)
                  }"
                ></div>
              </div>
              <span v-if="hasColumn('progress')" class="table-percent">{{ Math.floor(item.percent) }}%</span>
              <span
                v-if="providerWaitNotice(item)"
                class="table-status-note"
                :title="providerWaitNotice(item)!.title"
              >
                <i class="pi pi-info-circle"></i>
                {{ providerWaitNotice(item)!.label }}
              </span>
            </div>

            <div class="table-size-cell">
              <span v-if="displayTotal(item) > 0">
                {{ item.status === 'complete' || item.percent >= 100
                  ? formatBytes(displayTotal(item))
                  : `${formatBytes(Math.floor((item.percent / 100) * displayTotal(item)))} / ${formatBytes(displayTotal(item))}` }}
              </span>
              <span v-else>—</span>
            </div>
            <div class="table-speed-cell">
              {{ item.status === 'downloading' ? formatSpeed(effectiveSpeedValue(item)) : '—' }}
            </div>
            <div class="table-eta-cell">
              {{ item.status === 'downloading' ? `${formatEta(effectiveEtaValue(item))} restante` : '—' }}
            </div>
            <div class="table-date-cell">
              {{ item.status === 'complete' && item.completedAt ? formatDateTime(item.completedAt) : (item.addedAt ? formatDateTime(item.addedAt) : '—') }}
            </div>

            <!-- Stats line: sempre densa, inclusive em downloads antigos/concluídos -->
            <div class="item-meta">
              <canvas
                v-if="hasSpeedSparkline(item)"
                :ref="setSparklineCanvas(item.id)"
                class="row-sparkline"
                width="90"
                height="22"
                aria-hidden="true"
              ></canvas>

              <span v-if="hasColumn('progress')" class="meta-chip meta-percent">{{ item.percent }}%</span>

              <!-- Tamanho: total em concluídos; baixado/total nos demais -->
              <template v-if="displayTotal(item) > 0 && hasColumn('size')">
                <span
                  v-if="item.status === 'complete' || item.percent >= 100"
                  class="meta-chip meta-size"
                  title="Tamanho total"
                >
                  {{ formatBytes(displayTotal(item)) }}
                </span>
                <span v-else class="meta-chip meta-size" title="Baixado / total">
                  {{ formatBytes(Math.floor((item.percent / 100) * displayTotal(item))) }}
                  / {{ formatBytes(displayTotal(item)) }}
                </span>
              </template>
              <span
                v-else-if="hasColumn('size')"
                class="meta-chip meta-size meta-unknown"
                title="Tamanho ainda desconhecido"
              >Tamanho —</span>

              <!-- Velocidade / ETA: só quando faz sentido (não em concluídos) -->
              <template v-if="hasColumn('speed') && item.status !== 'complete' && item.status !== 'cancelled'">
                <span
                  v-if="item.status === 'downloading'"
                  class="meta-chip meta-speed"
                >{{ formatSpeed(effectiveSpeedValue(item)) }}</span>
                <span
                  v-else-if="item.status === 'verifying' && !item.expectedHash && (item.speedBps ?? 0) > 0"
                  class="meta-chip meta-speed"
                >{{ formatSpeed(item.speedBps) }}</span>
              </template>

              <template v-if="hasColumn('eta') && item.status !== 'complete' && item.status !== 'cancelled'">
                <span
                  v-if="item.status === 'downloading'"
                  class="meta-chip meta-eta"
                >
                  <i class="pi pi-clock"></i>
                  {{ formatEta(effectiveEtaValue(item)) }} {{ t('remainingSuffix') }}
                </span>
                <span
                  v-else-if="item.status === 'verifying' && !item.expectedHash && (item.etaSec ?? 0) > 0"
                  class="meta-chip meta-eta"
                >
                  <i class="pi pi-clock"></i>
                  {{ formatEta(item.etaSec) }} {{ t('remainingSuffix') }}
                </span>
              </template>

              <template v-if="item.moduleId === 'torrent' && !isTerminal(item.status)">
                <span class="meta-chip meta-torrent-swarm">
                  <i class="pi pi-share-alt"></i>
                  {{ item.numPeers ?? 0 }} peers · {{ item.numSeeds ?? 0 }} seeds
                </span>
                <span v-if="(item.uploadBps ?? 0) > 0" class="meta-chip meta-torrent-swarm">
                  <i class="pi pi-arrow-up"></i>
                  {{ formatSpeed(item.uploadBps!) }}
                </span>
              </template>

              <template v-if="item.status === 'verifying'">
                <span class="meta-chip meta-verifying">
                  <i class="pi" :class="item.expectedHash ? 'pi-shield' : 'pi-cog'"></i>
                  {{ item.expectedHash ? `Verificando ${item.expectedHash.algorithm.toUpperCase()}` : 'Lendo do disco · juntando partes…' }}
                </span>
              </template>

              <template v-else-if="item.status === 'waiting_captcha'">
                <span class="meta-chip meta-captcha-wait">
                  <i class="pi pi-shield"></i>
                  {{ item.captchaType === 'manual'
                    ? 'Confirmação manual necessária'
                    : (item.error && item.error.includes('Resolvendo') ? item.error : t('waitingCaptcha')) }}
                </span>
                <span v-if="item.error && item.error.includes('Resolvendo')" class="meta-chip meta-captcha-wait" style="opacity:0.8">
                  <i class="pi pi-spin pi-spinner"></i>
                  {{ item.error }}
                </span>
                <span v-else-if="item.captchaSitekey" class="meta-chip meta-captcha-wait" style="opacity:0.7">
                  {{ item.captchaSitekey.slice(0, 12) }}...
                </span>
              </template>

              <template v-if="isWaitingRetryNow(item) && item.error">
                <span class="meta-chip meta-wait-reason" :title="item.error">{{ item.error }}</span>
              </template>

              <template v-else-if="item.status === 'disk_full'">
                <span class="meta-chip meta-disk-full">
                  <i class="pi pi-database"></i>
                  {{ t('diskFullShort') }}
                </span>
              </template>

              <template v-else-if="(item.status === 'error' || item.status === 'corrupted') && item.error">
                <span
                  v-if="errorKindLabel(item)"
                  class="meta-chip meta-error-kind"
                  :class="`kind-${resolveErrorKind(item)}`"
                  :title="item.error"
                >{{ errorKindLabel(item) }}</span>
                <span class="meta-chip meta-error" :title="item.error">{{ item.error }}</span>
              </template>

              <!-- Tentativas: só em estados onde ainda importa (não polui concluídos) -->
              <template v-if="showRetryChip(item)">
                <span class="meta-chip meta-retries">
                  {{ t('retryAttempt', {
                    current: (item.retryCount ?? 0) + 1,
                    max: (item.maxRetries ?? 0) >= 1_000_000 ? '∞' : (item.maxRetries ?? 0) + 1,
                  }) }}
                </span>
              </template>

              <template v-if="packages.length > 0 && hasColumn('package')">
                <label class="package-picker meta-chip" @click.stop>
                  <span
                    class="package-dot"
                    :style="{ backgroundColor: packageColor(item.packageId) }"
                  ></span>
                  <select
                    :value="item.packageId ?? ''"
                    title="Mover para pacote"
                    @change="assignPackage(item, ($event.target as HTMLSelectElement).value)"
                  >
                    <option value="">Sem pacote</option>
                    <option
                      v-for="pkg in packages"
                      :key="pkg.id"
                      :value="pkg.id"
                    >
                      {{ pkg.name }}
                    </option>
                  </select>
                </label>
              </template>
              <template v-if="hasColumn('added') && item.addedAt">
                <span class="meta-chip meta-time">
                  <i class="pi pi-calendar"></i>
                  {{ formatDateTime(item.addedAt) }}
                </span>
              </template>
              <template v-if="item.completedAt && hasColumn('completed')">
                <span class="meta-chip meta-time meta-completed">
                  <i class="pi pi-check"></i>
                  {{ formatDateTime(item.completedAt) }}
                </span>
              </template>
              <!-- Path ao lado da data de conclusão (ou sozinho se ainda estiver baixando/pausado) -->
              <button
                v-if="item.outputPath"
                type="button"
                class="meta-chip meta-path"
                :title="item.outputPath"
                @click.stop="openFolder(item.outputPath!)"
              >
                <i class="pi pi-folder"></i>
                <span>{{ shortPath(item.outputPath) }}</span>
              </button>
              <template v-if="item.expectedHash && hasColumn('hash')">
                <span class="meta-chip meta-hash">{{ item.expectedHash.algorithm.toUpperCase() }}</span>
              </template>
              <span
                v-for="badge in rowBadges(item)"
                :key="`${item.id}:${badge.label}`"
                class="row-rich-badge"
                :class="badge.kind"
                :title="badge.title"
              >
                <span v-if="badge.kind === 'tor'" class="row-tor-icon" v-html="torIconSvg"></span>
                {{ badge.label }}
              </span>
            </div>

            <!-- Flag compacta em vez do card gigante: clique abre popup com detalhe/ações. -->
            <button
              v-if="errorStateFor(item)"
              type="button"
              class="error-flag"
              @click.stop="openErrorPopup(item)"
            >
              <i class="pi pi-exclamation-circle"></i>
              <span>{{ errorStateFor(item)?.title }}</span>
            </button>

            <!-- Tor ao atingir limite: chip discreto (engajamento automático) -->
            <div v-if="item.autoTorOnLimit && showTorLimitHint(item)" class="tor-limit-chip">
              <span class="row-tor-icon" v-html="torIconSvg"></span>
              <span v-if="flagClass(item.networkRoute?.exitCountryCode)" :class="flagClass(item.networkRoute?.exitCountryCode)"></span>
              <span class="tor-chip-text">Contornando limite via Tor<template v-if="item.networkRoute?.circuitChanges"> · circuito #{{ item.networkRoute.circuitChanges }}</template></span>
              <button class="tor-chip-off" title="Desativar Tor para este download" @click.stop="disableAutoTor(item)">Desativar</button>
            </div>

            <div
              v-show="item.isFolder && isExpanded(item.id) && (item.children?.length ?? 0) > 0"
              class="folder-children"
            >
              <div class="folder-tree-header">
                <span>Árvore de arquivos</span>
                <span>{{ item.children?.length ?? 0 }} item(ns)</span>
              </div>
              <VirtualRows
                class="download-child-virtual-list"
                :items="childNodes(item.children)"
                key-field="key"
                :item-height="58"
                :overscan="8"
                max-height="360px"
              >
                <template #default="{ item: node }">
                  <div
                    class="child-row"
                    :class="{ 'is-folder-row': node.isFolder }"
                  >
                    <div class="child-main">
                      <div class="child-name" :style="{ paddingInlineStart: `${node.depth * 18}px` }">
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
                        <span class="child-name-label">{{ node.name }}</span>
                        <span v-if="node.isFolder" class="child-folder-badge">{{ node.fileCount }} item(ns)</span>
                      </div>
                      <div class="child-meta">
                        <span class="child-status">{{ t(childStatusTextKey(node.status) as Parameters<typeof t>[0]) }}</span>
                        <span class="meta-sep">·</span>
                        <span>{{ childPercent(node) }}%</span>
                        <template v-if="(node.speedBps ?? 0) > 0">
                          <span class="meta-sep">·</span>
                          <span class="meta-speed">{{ formatSpeed(node.speedBps ?? 0) }}</span>
                        </template>
                        <template v-if="(node.etaSec ?? 0) > 0">
                          <span class="meta-sep">·</span>
                          <span>{{ formatEta(node.etaSec ?? 0) }}</span>
                        </template>
                        <template v-if="node.isFolder">
                          <span class="meta-sep">·</span>
                          <span>{{ node.fileCount }} arquivo(s)</span>
                        </template>
                      </div>
                      <div class="child-track">
                        <div
                          class="child-fill"
                          :style="{ width: `${childPercent(node)}%` }"
                        ></div>
                      </div>
                    </div>
                    <span class="child-size">{{ formatBytes(node.size) }}</span>
                  </div>
                </template>
              </VirtualRows>
            </div>

            <div v-if="isDetailExpanded(item.id)" class="download-detail-panel" @click.stop>
              <div class="detail-tabs">
                <button
                  v-for="tab in detailTabOptions(item)"
                  :key="tab.id"
                  class="detail-tab"
                  :class="{ active: activeDetailTab(item.id) === tab.id }"
                  @click="setDetailTab(item, tab.id)"
                >
                  {{ tab.label }}
                </button>
              </div>

              <div v-if="activeDetailTab(item.id) === 'files'" class="detail-files-pane">
                <div class="folder-tree-header">
                  <span>Arquivos</span>
                  <span>{{ item.children?.length ?? 0 }} item(ns)</span>
                </div>
                <div v-if="!(item.children?.length)" class="queue-empty">Nenhum arquivo interno foi informado pelo provedor.</div>
                <VirtualRows
                  v-if="item.children?.length"
                  class="download-child-virtual-list"
                  :items="childNodes(item.children)"
                  key-field="key"
                  :item-height="58"
                  :overscan="10"
                  max-height="520px"
                >
                  <template #default="{ item: node }">
                    <div
                      class="child-row"
                      :class="{ 'is-folder-row': node.isFolder }"
                    >
                      <div class="child-main">
                        <div class="child-name" :style="{ paddingInlineStart: `${node.depth * 18}px` }">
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
                          <span class="child-name-label">{{ node.name }}</span>
                          <span v-if="node.isFolder" class="child-folder-badge">{{ node.fileCount }} item(ns)</span>
                        </div>
                        <div class="child-meta">
                          <span class="child-status">{{ t(childStatusTextKey(node.status) as Parameters<typeof t>[0]) }}</span>
                          <span class="meta-sep">·</span>
                          <span>{{ childPercent(node) }}%</span>
                          <template v-if="(node.speedBps ?? 0) > 0">
                            <span class="meta-sep">·</span>
                            <span class="meta-speed">{{ formatSpeed(node.speedBps ?? 0) }}</span>
                          </template>
                          <template v-if="(node.etaSec ?? 0) > 0">
                            <span class="meta-sep">·</span>
                            <span>{{ formatEta(node.etaSec ?? 0) }}</span>
                          </template>
                        </div>
                        <div class="child-track">
                          <div
                            class="child-fill"
                            :style="{ width: `${childPercent(node)}%` }"
                          ></div>
                        </div>
                      </div>
                      <span class="child-size">{{ formatBytes(node.size) }}</span>
                    </div>
                  </template>
                </VirtualRows>
              </div>

              <div v-else-if="activeDetailTab(item.id) === 'general'" class="detail-grid">
                <div><span>ID</span><strong>{{ item.id }}</strong></div>
                <div><span>Tamanho</span><strong>{{ formatBytes(item.size) }}</strong></div>
                <div v-if="item.durationSecs"><span>Duração</span><strong>{{ formatMediaDuration(item.durationSecs) }}</strong></div>
                <div><span>Rede</span><strong>{{ networkRouteLabel(item) }}</strong></div>
                <div v-if="item.networkRoute?.isolated"><span>Circuito</span><strong>{{ item.networkRoute.proxyUsername ?? 'Isolado' }} · {{ item.networkRoute.circuitChanges ?? 0 }} troca(s)</strong></div>
                <div><span>Adicionado</span><strong>{{ formatDateTime(item.addedAt) }}</strong></div>
                <template v-if="item.moduleId === 'torrent'">
                  <div v-if="item.torrentInfoHash"><span>Info hash</span><strong class="mono-value" :title="item.torrentInfoHash">{{ item.torrentInfoHash.slice(0, 16) }}…</strong></div>
                  <div><span>Peers / Seeds</span><strong>{{ item.numPeers ?? 0 }} / {{ item.numSeeds ?? 0 }}</strong></div>
                  <div><span>Enviando (upload)</span><strong>{{ formatSpeed(item.uploadBps ?? 0) }}</strong></div>
                  <div><span>Total enviado (sessão)</span><strong>{{ formatBytes(torrentUploadedBytes(item)) }}</strong></div>
                  <div><span>Razão (compartilhamento)</span><strong>{{ torrentShareRatio(item) }}</strong></div>
                  <div v-if="(item.children?.length ?? 0) > 0"><span>Arquivos no torrent</span><strong>{{ item.children!.length }}</strong></div>
                </template>
                <div v-if="itemMayNeedArchivePassword(item)" class="detail-wide archive-password-editor">
                  <span>Senha do arquivo</span>
                  <div>
                    <input
                      :value="archivePasswordDrafts[item.id] ?? ''"
                      type="text"
                      placeholder="Digite a senha deste arquivo"
                      @input="archivePasswordDrafts[item.id] = ($event.target as HTMLInputElement).value"
                    />
                    <button class="toolbar-btn" @click="saveArchivePasswordFor(item.id)">Salvar senha</button>
                  </div>
                  <em>{{ archivePasswordFeedback[item.id] ?? 'Usada na extração automática de arquivos compactados.' }}</em>
                </div>
                <div class="detail-wide"><span>URL</span><strong>{{ item.url }}</strong></div>
              </div>

              <div v-else-if="activeDetailTab(item.id) === 'parts'" class="detail-parts-pane">
                <div class="parts-legend">
                  <span><i class="part-swatch part-cell-complete"></i> Concluída</span>
                  <span><i class="part-swatch part-cell-downloading"></i> Baixando</span>
                  <span><i class="part-swatch part-cell-pending"></i> Pendente</span>
                  <span class="parts-legend-count">{{ partsFor(item).filter((p) => p.percent >= 100).length }}/{{ partsFor(item).length }} completas</span>
                </div>
                <div class="parts-grid">
                  <div
                    v-for="part in partsFor(item)"
                    :key="part.key"
                    class="part-cell"
                    :class="partCellClass(part)"
                    :title="`${part.label} — ${part.percent}%`"
                  >
                    <span v-if="part.percent > 0 && part.percent < 100" class="part-cell-fill" :style="{ height: `${part.percent}%` }"></span>
                  </div>
                </div>
                <div class="parts-list">
                  <div v-for="part in partsFor(item)" :key="`row-${part.key}`" class="parts-list-row">
                    <i class="part-swatch" :class="partCellClass(part)"></i>
                    <span class="parts-list-name" :title="part.label">{{ part.label }}</span>
                    <span class="parts-list-pct">{{ part.percent }}%</span>
                  </div>
                </div>
              </div>

              <div v-else-if="activeDetailTab(item.id) === 'logs'" class="detail-log-list">
                <p v-if="!(detailLogs[item.id]?.length)">Nenhum log recente encontrado para este download.</p>
                <code v-for="line in detailLogs[item.id]" :key="line">{{ line }}</code>
              </div>

              <div v-else-if="activeDetailTab(item.id) === 'peers'" class="detail-peer-list">
                <p v-if="!(detailPeers[item.id]?.length)">Nenhum peer conectado no momento.</p>
                <div v-for="peer in detailPeers[item.id]" :key="peer.address" class="detail-peer-row">
                  <span class="detail-peer-address">{{ peer.address }}</span>
                  <span class="detail-peer-client">{{ peer.clientName || peer.source }}</span>
                  <span>{{ formatSpeed(peer.downloadBps) }}</span>
                  <span>{{ Math.round(peer.percentPieces) }}%</span>
                </div>
              </div>

              <div v-else-if="item.moduleId === 'torrent'" class="detail-action-pane">
                <span>Histórico de eventos não disponível para torrents.</span>
              </div>

              <div v-else class="detail-events">
                <p v-if="!(detailEvents[item.id]?.length)">Nenhum evento persistido ainda.</p>
                <div v-for="event in sortedDetailEvents(item.id)" :key="event.id" class="detail-event">
                  <span>{{ formatDateTime(event.createdAt) }}</span>
                  <strong>{{ eventKindLabel(event.kind) }}</strong>
                  <em>{{ event.message }}</em>
                </div>
              </div>
            </div>
          </div>
        </div>
        </template>
        </TransitionGroup>
        <div v-if="visibleLayout.bottom > 0" :style="{ height: `${visibleLayout.bottom}px` }"></div>
        <!-- Skeleton dos que estão sendo adicionados: SEMPRE abaixo dos downloads. -->
        <div
          v-for="n in skeletonCount"
          :key="`skeleton-${n}`"
          class="skeleton-card"
        >
          <div class="skeleton-icon"></div>
          <div class="skeleton-body">
            <div class="skeleton-line skeleton-title"></div>
            <div class="skeleton-line skeleton-progress"></div>
            <div class="skeleton-line skeleton-meta"></div>
          </div>
        </div>
      </div>
    </div>

    <aside v-if="items.length > 0" class="queue-preview-panel">
      <button class="queue-panel-handle" title="Recolher painel" @click="toggleQueuePanel">
        <i class="pi" :class="queuePanelCollapsed ? 'pi-chevron-left' : 'pi-chevron-right'"></i>
      </button>
      <template v-if="!queuePanelCollapsed">
        <div class="queue-panel-section">
          <div class="queue-panel-header">
            <strong>Próximos na fila</strong>
            <button class="mini-action" :disabled="nextQueueItems.length === 0" @click="forceNextQueued">
              Forçar próximo
            </button>
          </div>
          <div v-if="nextQueueItems.length === 0" class="queue-empty">Nenhum item aguardando.</div>
          <button
            v-for="item in nextQueueItems"
            :key="`queued-${item.id}`"
            class="queue-mini-row"
            draggable="true"
            @dragstart="draggedPreviewId = item.id"
            @dragover.prevent
            @drop="dropQueuedBefore(item)"
            @click="selectDownload(item)"
          >
            <span>{{ item.title || item.url }}</span>
            <em>{{ moduleLabel(item.moduleId) }}</em>
          </button>
        </div>

        <div class="queue-panel-section">
          <div class="queue-panel-header">
            <strong>Em rate-limit</strong>
          </div>
          <div v-if="rateLimitedItems.length === 0" class="queue-empty">Nenhum host bloqueado.</div>
          <button
            v-for="item in rateLimitedItems"
            :key="`limited-${item.id}`"
            class="queue-mini-row limited"
            @click="selectDownload(item)"
          >
            <span>{{ item.title || item.url }}</span>
            <em>{{ rateLimitCountdown(item) }}</em>
          </button>
        </div>
      </template>
    </aside>
    </div>

    <div
      v-if="contextMenu.visible && contextMenuItem"
      ref="contextMenuRef"
      class="download-context-menu"
      :style="{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }"
      @click.stop
    >
      <div class="context-menu-title">
        {{ contextSelection.length > 1 ? `${contextSelection.length} itens selecionados` : contextMenuItem.title || contextMenuItem.url }}
      </div>
      <button v-if="contextCan('canPause')" @click="runContextAction('pause')"><i class="pi pi-pause"></i>Pausar</button>
      <button v-if="contextCan('canResume')" @click="runContextAction('resume')"><i class="pi pi-play"></i>Retomar</button>
      <button v-if="contextCan('canRestart')" @click="runContextAction('restart')"><i class="pi pi-replay"></i>Reiniciar do zero</button>
      <button v-if="contextCan('canForce')" @click="runContextAction('force')"><i class="pi pi-bolt"></i>Forçar agora</button>
      <button v-if="contextCan('canCancel')" @click="runContextAction('cancel')"><i class="pi pi-times"></i>Cancelar</button>
      <button @click="toggleContextPin"><i class="pi pi-star"></i>{{ contextMenuItem.pinned ? 'Desafixar' : 'Fixar no topo' }}</button>
      <button @click="toggleContextAutoTor">
        <span class="ctx-tor-icon" v-html="torIconSvg"></span>
        {{ contextMenuItem.autoTorOnLimit ? 'Desativar Tor ao atingir limite' : 'Usar Tor ao atingir limite' }}
      </button>
      <button @click="toggleContextTorRequired" :title="'Kill switch: nunca roda sem um circuito Tor ativo'">
        <span class="ctx-tor-icon" v-html="torIconSvg"></span>
        {{ contextMenuItem.torRequired ? 'Desativar Tor obrigatório' : 'Tor obrigatório (kill switch)' }}
      </button>
      <button v-if="contextCan('canOpenCaptcha')" @click="openContextCaptcha"><i class="pi pi-shield"></i>Resolver captcha</button>
      <button v-if="contextMenuItem.status === 'complete' && contextMenuItem.outputPath && isExtractableArchive(contextMenuItem.outputPath)" @click="extractContextArchive">
        <i class="pi pi-folder-plus"></i>Extrair
      </button>
      <button @click="showContextUrl"><i class="pi pi-link"></i>Mostrar URL</button>
      <button @click="copyContextUrls"><i class="pi pi-copy"></i>Copiar URL</button>
      <button @click="copyContextNames"><i class="pi pi-file"></i>Copiar nome</button>
      <button v-if="contextMenuItem.moduleId === 'torrent'" @click="runContextAction('retry')"><i class="pi pi-refresh"></i>Recheck</button>

      <div class="context-menu-group">
        <span>Prioridade</span>
        <button @click="setContextPriority(10)">Alta</button>
        <button @click="setContextPriority(0)">Normal</button>
        <button @click="setContextPriority(-10)">Baixa</button>
      </div>

      <button @click="setContextSpeedLimit"><i class="pi pi-gauge"></i>Limite de velocidade individual</button>
      <button v-if="contextMenuItem && !contextMenuItem.isFolder" @click="moveContextDownload"><i class="pi pi-folder"></i>Mover para…</button>
      <button v-if="contextCanTerminal" class="danger" @click="runContextAction('remove')"><i class="pi pi-trash"></i>Remover</button>
      <button v-if="contextCan('canRemoveWithFiles')" class="danger" @click="runContextAction('removeWithFiles')"><i class="pi pi-trash"></i>Remover + arquivos</button>
    </div>

    <div v-if="speedLimitModal.visible" class="speed-modal-backdrop" @click.self="closeSpeedLimitModal">
      <div class="speed-modal" role="dialog" aria-modal="true" aria-label="Limite de velocidade">
        <div class="speed-modal-header">
          <span><i class="pi pi-gauge"></i> Limite de velocidade</span>
          <button class="action-btn" title="Fechar" @click="closeSpeedLimitModal"><i class="pi pi-times"></i></button>
        </div>
        <p class="speed-modal-file" :title="speedLimitModal.title">{{ speedLimitModal.title }}</p>

        <div class="speed-presets">
          <button :class="{ active: speedLimitModal.amount === 0 }" @click="applySpeedLimitPreset(0)">Sem limite</button>
          <button @click="applySpeedLimitPreset(1)">1 MB/s</button>
          <button @click="applySpeedLimitPreset(5)">5 MB/s</button>
          <button @click="applySpeedLimitPreset(10)">10 MB/s</button>
        </div>

        <div class="speed-custom">
          <input
            v-model.number="speedLimitModal.amount"
            type="number"
            min="0"
            step="0.1"
            class="speed-input"
            @keyup.enter="applySpeedLimit"
          />
          <select v-model="speedLimitModal.unit" class="speed-unit">
            <option value="kb">KB/s</option>
            <option value="mb">MB/s</option>
          </select>
          <button class="speed-apply" @click="applySpeedLimit">Aplicar</button>
        </div>
        <p class="speed-hint">Aplica em tempo real ao download em andamento. Use 0 para sem limite.</p>

        <div class="speed-modal-divider"></div>
        <span class="speed-modal-subtitle"><i class="pi pi-sitemap"></i> Partes paralelas (conexões)</span>
        <div class="speed-custom">
          <input
            v-model.number="speedLimitModal.parallelParts"
            type="number"
            min="1"
            max="16"
            step="1"
            class="speed-input"
            @keyup.enter="applyParallelParts"
          />
          <button class="speed-apply" @click="applyParallelParts">Aplicar</button>
        </div>
        <p class="speed-hint">Reinicia a tentativa atual para valer (preserva o progresso já baixado). Alguns hosts limitam a banda total por IP — mais conexões nem sempre aceleram.</p>
      </div>
    </div>

    <div v-if="activeCaptchaItem" class="captcha-modal-backdrop" @click.self="closeCaptchaModal">
      <div
        ref="captchaModalRef"
        class="captcha-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="captcha-dialog-title"
        tabindex="-1"
        @keydown="onCaptchaDialogKeydown"
      >
        <div class="captcha-modal-header">
          <div>
            <strong id="captcha-dialog-title">Captcha necessário</strong>
            <p>Se houver NoPecha configurado, o app tenta antes. Se não, o captcha abre na própria página do host.</p>
          </div>
          <button class="action-btn" title="Fechar" @click="closeCaptchaModal">
            <i class="pi pi-times"></i>
          </button>
        </div>

        <div class="captcha-modal-file" :title="activeCaptchaItem.title">
          {{ activeCaptchaItem.title || activeCaptchaItem.url }}
        </div>
        <div class="captcha-modal-body">
          <p>
            O app abre uma janela modal do próprio host para evitar bloqueios de domínio do captcha.
            Resolva lá e a fila continua sozinha.
          </p>
          <button
            ref="captchaPrimaryButtonRef"
            class="captcha-modal-open-btn"
            :disabled="captchaWindowBusy"
            @click="reopenCaptchaWindow"
          >
            <i class="pi" :class="captchaWindowBusy ? 'pi-spin pi-spinner' : 'pi-external-link'"></i>
            {{ captchaWindowBusy ? 'Aguardando resolução...' : 'Abrir janela do host' }}
          </button>
        </div>
      </div>
    </div>

    <!-- Popup de erro (substitui o card gigante inline por uma flag + popup) -->
    <div
      v-if="errorPopup"
      class="confirm-modal-backdrop"
      role="presentation"
      @click.self="closeErrorPopup"
    >
      <div class="confirm-modal" role="dialog" aria-modal="true" tabindex="-1">
        <div class="confirm-modal-header">
          <strong>{{ errorPopup.title }}</strong>
          <button class="action-btn" :title="t('close')" @click="closeErrorPopup">
            <i class="pi pi-times"></i>
          </button>
        </div>
        <p v-if="errorPopup.description" class="confirm-modal-body">{{ errorPopup.description }}</p>
        <div class="confirm-modal-actions">
          <button
            v-for="action in errorPopup.actions"
            :key="action.label"
            class="toolbar-btn"
            :class="{ 'confirm-danger': action.variant === 'primary' }"
            @click="runErrorPopupAction(action)"
          >
            <i v-if="action.icon" :class="action.icon"></i>
            {{ action.label }}
          </button>
        </div>
      </div>
    </div>

    <!-- Confirm dialog (acessível) -->
    <div
      v-if="confirmDialog.visible"
      class="confirm-modal-backdrop"
      role="presentation"
      @click.self="closeConfirmDialog(false)"
    >
      <div
        ref="confirmDialogRef"
        class="confirm-modal"
        role="dialog"
        aria-modal="true"
        :aria-labelledby="'confirm-dialog-title'"
        tabindex="-1"
        @keydown="onConfirmDialogKeydown"
      >
        <div class="confirm-modal-header">
          <strong id="confirm-dialog-title">{{ confirmDialog.title }}</strong>
          <button class="action-btn" :title="t('close')" @click="closeConfirmDialog(false)">
            <i class="pi pi-times"></i>
          </button>
        </div>
        <p class="confirm-modal-body">{{ confirmDialog.body }}</p>
        <div class="confirm-modal-actions">
          <button class="toolbar-btn" @click="closeConfirmDialog(false)">{{ t('confirmCancel') }}</button>
          <button class="toolbar-btn confirm-danger" @click="closeConfirmDialog(true)">
            {{ confirmDialog.confirmLabel }}
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import Tooltip from 'primevue/tooltip'
import { DownloadStatus as DownloadStatusEnum } from '../../../shared/constants'
import { nextPackageId } from '../../../shared/download-package'
import type { DownloadChild, DownloadEvent, DownloadItem, DownloadPackage } from '../../../shared/types'
import { getFileIcon } from '../assets/file-icons'
import { getFileTypeAppIcon } from '../assets/file-type-icons'
import { getProviderIcon, getProviderColor, hasProviderIcon } from '../assets/provider-icons'
import torIconSvg from '../assets/tor.svg?raw'
import { buildChildTree, flattenChildTree, type DerivedChildNode } from '../utils/child-tree'
import { useI18n } from '../i18n'
import {
  childStatusTextKey,
  compareDownloads,
  DOWNLOAD_SORT_OPTIONS,
  effectiveEta,
  effectiveSpeed,
  errorKindI18nKey,
  getDownloadActions,
  isClearable,
  isConnectingViaTorNow,
  itemNeedsCountdown,
  resolveErrorKind,
  statusTextKey,
  isTerminal,
  isWaitingRetry,
  type DownloadSortMode,
} from '../utils/download-display'
import { formatBytes, formatEta, formatMediaDuration, formatSpeed } from '../utils/format'
import { effectiveSize } from '../utils/display-size'
import { buildPackageAggregates, EMPTY_PACKAGE_AGGREGATE, type PackageAggregate } from '../utils/package-aggregate'
import { variableVirtualRange } from '../utils/virtual-window'
import { isArchiveFilename } from '../utils/archive'
import { focusFirstDialogElement, trapDialogTab } from '../utils/dialog-focus'
import { flagClass } from '../utils/flag'
import { isTorrentItemId, torrentRawId, torrentToDownloadItem } from '../utils/torrent-adapter'
import type { TorrentPeerStatus } from '../../../shared/types'
import VirtualRows from './VirtualRows.vue'

interface ModuleSummary {
  id: string
  name: string
  color: string
}

// ── Props ──────────────────────────────────────────────────
const props = withDefaults(defineProps<{ skeletonCount?: number; torActive?: boolean }>(), {
  skeletonCount: 0,
  torActive: false,
})
const skeletonCount = computed(() => props.skeletonCount)
const { t } = useI18n()
const vTooltip = Tooltip

// ── Emits ──────────────────────────────────────────────────
const emit = defineEmits<{
  (e: 'count-change', count: number): void
  (e: 'download-complete', payload: { id: string; outputPath: string; url?: string; title?: string; sha256Hash?: string }): void
  (e: 'global-speed', bps: number): void
  // Bytes que ainda serão gravados no disco pelos downloads não-terminais da fila.
  (e: 'queued-bytes', bytes: number): void
  (e: 'queued-by-path', entries: { path: string; bytes: number }[]): void
  (e: 'open-grabber'): void
  // true enquanto houver download ativo ou esperando (usado pela automação "depois de baixar").
  (e: 'queue-busy', busy: boolean): void
  (e: 'tor-changed'): void
  // Algum download com kill switch (tor_required) está bloqueado esperando Tor.
  (e: 'tor-required-blocked', blocked: boolean): void
}>()

// ── State ──────────────────────────────────────────────────
const items = ref<DownloadItem[]>([])
// Kill switch (tor_required) bloqueado esperando o Tor conectar — avisa o App
// pra ligar o Tor automaticamente (usuário pediu: não faz sentido ficar
// parado esperando clique manual).
const hasTorRequiredBlocked = computed(() =>
  items.value.some((item) => item.errorKind === 'tor_required'),
)
watch(hasTorRequiredBlocked, (blocked) => emit('tor-required-blocked', blocked))

// A fila está "ocupada" enquanto algo baixa ou espera a vez. Pausados e com erro não contam: quem
// pausou ou o erro final não devem segurar o "desligar quando terminar".
const BUSY_STATUSES = new Set<string>([
  DownloadStatusEnum.Pending,
  DownloadStatusEnum.Downloading,
  DownloadStatusEnum.Verifying,
  DownloadStatusEnum.RateLimited,
  DownloadStatusEnum.WaitingCaptcha,
])
const queueBusy = computed(() => items.value.some((item) => BUSY_STATUSES.has(item.status)))
watch(queueBusy, (busy) => emit('queue-busy', busy))

// Avisa (notificação nativa) quando um download entra em rate-limit real do
// host (ex.: cota de tráfego do Mega) — o app continua tentando sozinho
// (auto_tor_on_limit), mas o usuário pediu pra não ficar silencioso sobre isso.
const rateLimitNotified = new Set<string>()
// O watcher olha só o `errorKind` de cada item (uma dependência por item) e devolve a lista de ids
// em limite. Antes era `deep: true`, que percorria TODOS os campos de TODOS os downloads a cada
// atualização de progresso — com dezenas de downloads isso consumia um núcleo inteiro de CPU.
const rateLimitedIds = computed(() =>
  items.value
    .filter((item) => item.errorKind === 'rate_limit' || item.errorKind === 'rate_limit_server')
    .map((item) => item.id)
    .join('|'),
)
watch(rateLimitedIds, (joined) => {
  const limited = new Set(joined ? joined.split('|') : [])
  for (const item of items.value) {
    if (!limited.has(item.id) || rateLimitNotified.has(item.id)) continue
    rateLimitNotified.add(item.id)
    void window.api.system.notify(
      'Limite do servidor atingido',
      `${item.title || item.url}: ${item.error || 'aguardando liberação, tentando automaticamente'}`,
    ).catch(() => null)
  }
  for (const id of [...rateLimitNotified]) {
    if (!limited.has(id)) rateLimitNotified.delete(id)
  }
})
// Throttle da EXIBIÇÃO de tempo/velocidade por download (id → último update ms).
// O percent/barra atualiza sempre; os NÚMEROS (velocidade e ETA) só a cada ~1.2s,
// pra não ficarem piscando — inclusive com várias partes (mostra o ETA agregado).
const timeDisplayThrottle = new Map<string, number>()
const TIME_DISPLAY_INTERVAL_MS = 1200
const stageLabels = ref<Record<string, string>>({})
// Progresso por-parte do download segmentado (id → índiceParte → bytes/total),
// para desenhar a barra dividida (item 9).
const partProgress = ref<Record<string, Record<number, { bytes: number; total: number }>>>({})
// Downloads que pediram partes mas o provedor só permitiu 1 conexão.
const singleConnectionDownloads = ref<Set<string>>(new Set())
const packages = ref<DownloadPackage[]>([])
const selectedPackageId = ref<'all' | 'unassigned' | string>('all')
const selectedDownloadIds = ref<Set<string>>(new Set())
const lastSelectedDownloadId = ref<string | null>(null)
const contextMenu = ref<{ visible: boolean; x: number; y: number; itemId: string | null }>({
  visible: false,
  x: 0,
  y: 0,
  itemId: null,
})
const contextMenuRef = ref<HTMLElement | null>(null)
// Modal de limite de velocidade individual (substitui o antigo window.prompt).
// `amount` + `unit` são convertidos para KiB/s ao aplicar; presets em MB/s.
const speedLimitModal = ref<{
  visible: boolean
  targetIds: string[]
  amount: number
  unit: 'kb' | 'mb'
  title: string
  parallelParts: number
}>({ visible: false, targetIds: [], amount: 0, unit: 'mb', title: '', parallelParts: 1 })

const defaultColumns = ['status', 'name', 'size', 'progress', 'speed', 'eta', 'host', 'package', 'added', 'completed', 'hash']
const visibleColumns = ref<string[]>([...defaultColumns])
// Bump quando o layout do card mudar — invalida :key + v-memo dos itens já montados
// (senão HMR/reloads deixam downloads antigos com o DOM esparso anterior).
const rowLayoutVersion = 4
const uiDensity = ref<'comfortable' | 'compact' | 'dense'>('comfortable')
const reorderAnimations = ref(true)
const queuePanelCollapsed = ref(false)
const draggedPreviewId = ref<string | null>(null)
const draggedPackageItemId = ref<string | null>(null)
const packageDropTargetId = ref<string | null>(null)
const modulesById = ref<Record<string, ModuleSummary>>({})
const expandedFolders = ref<Record<string, boolean>>({})
const expandedDetails = ref<Record<string, boolean>>({})
const collapsedPackages = ref<Record<string, boolean>>({})
type DetailTabId = 'files' | 'general' | 'parts' | 'logs' | 'peers' | 'history'

const detailTabs = ref<Record<string, DetailTabId>>({})
const detailLogs = ref<Record<string, string[]>>({})
const detailEvents = ref<Record<string, DownloadEvent[]>>({})
const archivePasswordDrafts = ref<Record<string, string>>({})
const archivePasswordFeedback = ref<Record<string, string>>({})
const activeCaptchaId = ref<string | null>(null)
const captchaWindowBusy = ref(false)
const captchaModalRef = ref<HTMLElement | null>(null)
const captchaPrimaryButtonRef = ref<HTMLElement | null>(null)
const sortMode = ref<DownloadSortMode>('newest')
const sortMenuOpen = ref(false)
const itemsContainerRef = ref<HTMLElement | null>(null)
const listScrollTop = ref(0)
const unsubs: Array<() => void> = []
const captchaAttemptedIds = new Set<string>()
const itemIndexById = ref<Record<string, number>>({})
const speedSamples = ref<Record<string, number[]>>({})
const rawSpeeds = ref<Record<string, number>>({})
const smoothedSpeeds = ref<Record<string, number>>({})
const captchaSolvedIds = ref<Set<string>>(new Set())
const sparklineCanvases = new Map<string, HTMLCanvasElement>()
const BROWSER_SESSION_READY_TOKEN = '__gdownloader_browser_session_ready__'
// Mutex: at most one hydrate() runs at a time; hydrateQueued ensures one follow-up
// run executes after the in-flight one finishes.
let hydrateQueued = false
let hydrateInFlight = false
let isMounted = false
let lastSpeedEmit = 0
const nowTick = ref(Date.now())
// Tick lento (5s) só para a ORDENAÇÃO. Assim a lista não re-ordena a cada segundo
// nem a cada evento de progresso — evita as linhas "trocando de lugar" o tempo todo.
const sortTick = ref(Date.now())
let sortTickCounter = 0
let retryTimer: number | null = null
let hydrateTimer: number | null = null
let packageRefreshTimer: number | null = null
// Torrents não têm push de progresso via WebSocket (só a fila HTTP tem) — poll
// dedicado no mesmo ritmo que o antigo TorrentPanel.vue usava (2s), fora do
// gate "só reconsulta se houver item não-terminal" do hydrateTimer normal.
let torrentPollTimer: number | null = null
const detailPeers = ref<Record<string, TorrentPeerStatus[]>>({})
let scheduledHydrateTimer: number | null = null
const torCircuitRetryIds = new Set<string>()
const sortOptions = computed(() =>
  DOWNLOAD_SORT_OPTIONS.map((option) => ({
    value: option.value,
    label: t(option.labelKey as Parameters<typeof t>[0]),
  })),
)
// Modal de confirmação acessível (substitui window.confirm).
const confirmDialog = ref<{
  visible: boolean
  title: string
  body: string
  confirmLabel: string
  resolve: ((ok: boolean) => void) | null
}>({ visible: false, title: '', body: '', confirmLabel: '', resolve: null })
const confirmDialogRef = ref<HTMLElement | null>(null)

interface ErrorFlagAction {
  label: string
  icon?: string
  variant?: 'primary' | 'secondary' | 'danger'
  handler: () => void
}
const errorPopup = ref<{ title: string; description?: string; actions: ErrorFlagAction[] } | null>(null)

// Mesma lógica que antes decidia qual <ErrorState> inline mostrar — agora só
// monta os dados; quem renderiza é o popup (ver openErrorPopup).
function errorStateFor(item: DownloadItem): { title: string; description?: string; actions: ErrorFlagAction[] } | null {
  if (item.status === 'disk_full') {
    return {
      title: t('diskFullTitle'),
      description: item.error || t('diskFullDesc'),
      actions: [
        { label: t('changeFolder'), icon: 'pi pi-folder', variant: 'primary', handler: () => chooseOutputDir() },
        { label: t('retryAction'), icon: 'pi pi-refresh', variant: 'secondary', handler: () => retry(item.id) },
      ],
    }
  }
  if (item.status === 'corrupted') {
    return {
      title: t('corruptedTitle'),
      description: item.error || t('corruptedDesc'),
      actions: [
        { label: t('retryAction'), icon: 'pi pi-refresh', variant: 'primary', handler: () => retry(item.id) },
      ],
    }
  }
  if (item.status === 'error' && item.error) {
    return {
      title: errorKindLabel(item) || item.error,
      description: errorKindLabel(item) ? item.error : undefined,
      actions: [
        { label: t('retryAction'), icon: 'pi pi-refresh', variant: 'secondary', handler: () => retry(item.id) },
      ],
    }
  }
  return null
}

function openErrorPopup(item: DownloadItem): void {
  errorPopup.value = errorStateFor(item)
}
function closeErrorPopup(): void {
  errorPopup.value = null
}
function runErrorPopupAction(action: ErrorFlagAction): void {
  closeErrorPopup()
  action.handler()
}
// Set of download IDs that recently changed status (for flash animation)
const flashingIds = ref<Set<string>>(new Set())
// Só estes status disparam o flash (evita piscar no ciclo de auto-retry).
const NOTABLE_FLASH_STATUSES = new Set<string>(['complete', 'corrupted', 'waiting_captcha', 'disk_full'])
const downloadChildNodeCache = new WeakMap<DownloadChild[], DerivedChildNode[]>()

// ── Computed ───────────────────────────────────────────────
const packageFilteredItems = computed(() => {
  if (selectedPackageId.value === 'all') return items.value
  return items.value.filter((item) => itemTypeTag(item).id === selectedPackageId.value)
})

const typeTags = computed(() => {
  const counts = new Map<string, { id: string; label: string; color: string; count: number }>()
  for (const item of items.value) {
    const tag = itemTypeTag(item)
    const current = counts.get(tag.id) ?? { ...tag, count: 0 }
    current.count += 1
    counts.set(tag.id, current)
  }
  return [...counts.values()].sort((left, right) => right.count - left.count || left.label.localeCompare(right.label, 'pt-BR'))
})
const currentSortLabel = computed(() =>
  sortOptions.value.find((option) => option.value === sortMode.value)?.label ?? t('sortNewest')
)

const orderedItems = computed(() =>
  [...packageFilteredItems.value].sort((left, right) => {
    // Pinned items float to the top
    const pinnedDiff = (right.pinned ? 1 : 0) - (left.pinned ? 1 : 0)
    if (pinnedDiff !== 0) return pinnedDiff
    // Usa o tick lento: a ordem só se atualiza a cada 5s (relevante apenas para
    // os modos por velocidade/progresso; os demais são estáveis por natureza).
    return compareDownloads(left, right, sortMode.value, sortTick.value)
  })
)
// Um pacote continua sendo uma entidade persistida, mas é apresentado como uma
// raiz visual seguida de seus filhos. Assim os arquivos não parecem downloads
// soltos repetidos e o host fica concentrado no pai.
const packageMembers = computed(() => {
  const groups = new Map<string, DownloadItem[]>()
  for (const item of orderedItems.value) {
    if (!item.packageId) continue
    const members = groups.get(item.packageId) ?? []
    members.push(item)
    groups.set(item.packageId, members)
  }
  return groups
})

function packageHeaderFor(item: DownloadItem): DownloadItem | null {
  if (!item.packageId) return null
  const members = packageMembers.value.get(item.packageId)
  return members?.[0]?.id === item.id ? item : null
}

function packageNameFor(item: DownloadItem): string {
  if (!item.packageId) return 'Downloads avulsos'
  return packages.value.find((pkg) => pkg.id === item.packageId)?.name ?? 'Pacote'
}

function packageItemCount(packageId: string | undefined): number {
  return packageAggregate(packageId).memberCount
}

// Um passe para todos os pacotes. O template consulta o mapa (O(1) por linha)
// em vez de varrer os filhos de novo a cada binding.
const packageAggregateMap = computed(() => buildPackageAggregates(packageMembers.value, nowTick.value))

function packageAggregate(packageId: string | undefined): PackageAggregate {
  if (!packageId) return EMPTY_PACKAGE_AGGREGATE
  return packageAggregateMap.value.get(packageId) ?? EMPTY_PACKAGE_AGGREGATE
}

// Mesma paleta de status usada nos filhos (getProgressColor) — "Misto" fica
// neutro porque não representa nenhum status específico.
function packageProgressColor(agg: PackageAggregate): string {
  if (agg.mixed || !agg.representativeMember) return 'linear-gradient(90deg, #8b5cf6, #a78bfa)'
  return getProgressColor(agg.representativeMember)
}

function isPackageCollapsed(packageId: string | undefined): boolean {
  return !!packageId && !!collapsedPackages.value[packageId]
}

function togglePackage(packageId: string): void {
  collapsedPackages.value = {
    ...collapsedPackages.value,
    [packageId]: !collapsedPackages.value[packageId],
  }
}

function packageActions(packageId: string | undefined): { canPause: boolean; canResume: boolean; canCancel: boolean } {
  const aggregate = packageAggregate(packageId)
  return {
    canPause: aggregate.canPause,
    canResume: aggregate.canResume,
    canCancel: aggregate.canCancel,
  }
}
const finishedCount = computed(() =>
  items.value.filter((item) => isClearable(item)).length
)

// ── Cartões de estatística do topo (dashboard) ──
const statActiveCount = computed(
  () => items.value.filter((item) => item.status === DownloadStatusEnum.Downloading).length,
)
const statSpeedBps = computed(() =>
  items.value.reduce(
    (sum, item) => (item.status === DownloadStatusEnum.Downloading ? sum + (item.speedBps || 0) : sum),
    0,
  ),
)
const statMaxSpeedBps = ref(0)
const statSpeedHistory = ref<number[]>(Array.from({ length: 32 }, () => 0))
const statSpeedChartPath = computed(() => {
  const samples = statSpeedHistory.value
  const max = Math.max(...samples, statSpeedBps.value, 1)
  const top = 14
  const bottom = 138
  const width = 360
  return samples.map((speed, index) => {
    const x = (index / Math.max(samples.length - 1, 1)) * width
    const y = bottom - (Math.min(speed, max) / max) * (bottom - top)
    return `${index === 0 ? 'M' : 'L'}${x.toFixed(1)} ${y.toFixed(1)}`
  }).join(' ')
})
const statSpeedChartArea = computed(() => `${statSpeedChartPath.value} L360 150 L0 150 Z`)

// Amostra 1x/segundo (setInterval) e cada item já chega suavizado por
// smoothSpeedSample, mas a SOMA de vários itens ainda podia formar onda
// quadrada no gráfico do card: se downloads entram/saem do set "ativo"
// entre uma amostra e outra (ex.: um item cai pra 0 e sai da soma bem na
// hora que outro pula pro valor cheio), o total salta de vez em vez de
// escorregar. Suaviza o TOTAL também, igual já se fazia por item.
const statSpeedSmoothed = ref(0)
function recordStatSpeedSample(speed: number): void {
  const raw = Math.max(0, Number.isFinite(speed) ? speed : 0)
  // raw=0 (nada mais baixando agora) some direto pra 0 — a suavização é só pra
  // evitar onda quadrada ENTRE downloads ativos, não pra atrasar o card
  // mostrando velocidade fantasma por ~13s depois que tudo já terminou/pausou.
  statSpeedSmoothed.value = raw === 0
    ? 0
    : statSpeedSmoothed.value > 0
      ? Math.round(statSpeedSmoothed.value * 0.72 + raw * 0.28)
      : raw
  statSpeedHistory.value = [...statSpeedHistory.value.slice(1), statSpeedSmoothed.value]
}

watch(statSpeedBps, (value) => {
  if (value > statMaxSpeedBps.value) statMaxSpeedBps.value = value
})
const statCompletedCount = computed(
  () => items.value.filter((item) => item.status === DownloadStatusEnum.Complete).length,
)
// Usa effectiveEta (mesma função do ETA por-linha) em vez do etaSec cru: um
// download com status "downloading" mas com a velocidade estagnada/velha
// (sem progresso recente) tinha um etaSec desatualizado que podia sobrar de
// uma amostra de velocidade quase zero — daí o "3 meses e 23 dias" no card.
const statRemainingSecs = computed(() => {
  const etas = items.value
    .filter((item) => item.status === DownloadStatusEnum.Downloading)
    .map((item) => effectiveEta(item, nowTick.value))
    .filter((eta) => eta > 0)
  return etas.length ? Math.max(...etas) : 0
})
// Pausar/retomar todos (item 6).
const bulkPauseBusy = ref(false)
const hasActiveDownloads = computed(() =>
  items.value.some((item) =>
    item.status === DownloadStatusEnum.Downloading
    || item.status === DownloadStatusEnum.Pending
    || item.status === DownloadStatusEnum.Verifying
    || item.status === DownloadStatusEnum.RateLimited
    || item.status === DownloadStatusEnum.WaitingCaptcha
  )
)
const hasPausedDownloads = computed(() =>
  items.value.some((item) => item.status === DownloadStatusEnum.Paused)
)

async function pauseAllDownloads(): Promise<void> {
  if (bulkPauseBusy.value) return
  bulkPauseBusy.value = true
  try {
    await window.api.downloads.pauseAll().catch(() => null)
    await hydrate()
  } finally {
    bulkPauseBusy.value = false
  }
}

async function resumeAllDownloads(): Promise<void> {
  if (bulkPauseBusy.value) return
  bulkPauseBusy.value = true
  try {
    await window.api.downloads.resumeAll().catch(() => null)
    await hydrate()
  } finally {
    bulkPauseBusy.value = false
  }
}
const activeCaptchaItem = computed(() =>
  items.value.find((item) => item.id === activeCaptchaId.value && item.status === DownloadStatusEnum.WaitingCaptcha) ?? null
)
const contextMenuItem = computed(() =>
  items.value.find((item) => item.id === contextMenu.value.itemId) ?? null
)
const contextSelection = computed(() => {
  const selected = items.value.filter((item) => selectedDownloadIds.value.has(item.id))
  if (selected.length > 0) return selected
  return contextMenuItem.value ? [contextMenuItem.value] : []
})
const contextCanTerminal = computed(() =>
  contextSelection.value.some((item) => actionsFor(item).canRemove)
)
const nextQueueItems = computed(() =>
  orderedItems.value
    .filter((item) => item.status === DownloadStatusEnum.Pending || isWaitingRetryNow(item))
    .slice(0, 8)
)
const rateLimitedItems = computed(() =>
  items.value
    .filter((item) => item.status === DownloadStatusEnum.RateLimited)
    .sort((left, right) => (left.retryAt ?? 0) - (right.retryAt ?? 0))
    .slice(0, 8)
)

function displayTotal(item: DownloadItem): number {
  return effectiveSize(item.size, item.children, item.isFolder)
}

// IDs de downloads criados via API (Claude/agentes) — vem da ponte do processo main.
const apiDownloadIds = ref<Record<string, string>>({})
let offApiIds: (() => void) | null = null
function isApiDownload(item: DownloadItem): boolean {
  return item.id in apiDownloadIds.value
}
// Nome da IA/origem que mandou o download (tag simples): claude, grok, chatgpt…
function viaLabel(item: DownloadItem): string {
  const via = apiDownloadIds.value[item.id] || 'api'
  const known: Record<string, string> = { claude: 'Claude', grok: 'Grok', chatgpt: 'ChatGPT', gemini: 'Gemini', api: 'API' }
  return known[via] ?? via.charAt(0).toUpperCase() + via.slice(1)
}

function itemTypeTag(item: DownloadItem): { id: string; label: string; color: string } {
  if (isApiDownload(item)) {
    return { id: 'claude-api', label: viaLabel(item), color: '#d97757' }
  }
  if (item.isFolder) {
    return { id: 'folders', label: 'Pastas', color: '#f59e0b' }
  }
  const name = (item.title || item.url || '').toLowerCase().split('?')[0]
  const ext = name.includes('.') ? name.split('.').pop() ?? '' : ''
  if (['mp4', 'mkv', 'avi', 'mov', 'wmv', 'webm', 'm4v', 'flv'].includes(ext)) {
    return { id: 'videos', label: 'Vídeos', color: '#ef4444' }
  }
  if (['jpg', 'jpeg', 'png', 'gif', 'webp', 'bmp', 'svg', 'heic', 'avif'].includes(ext)) {
    return { id: 'images', label: 'Imagens', color: '#06b6d4' }
  }
  if (['zip', 'rar', '7z', 'tar', 'gz', 'tgz', 'bz2', 'xz', 'zst', 'iso'].includes(ext)) {
    return { id: 'archives', label: 'Compactados', color: '#8b5cf6' }
  }
  if (['exe', 'msi', 'dmg', 'pkg', 'appimage', 'deb', 'rpm', 'apk'].includes(ext)) {
    return { id: 'executables', label: 'Executáveis', color: '#64748b' }
  }
  if (['mp3', 'flac', 'wav', 'aac', 'm4a', 'ogg', 'opus'].includes(ext)) {
    return { id: 'audio', label: 'Áudios', color: '#22c55e' }
  }
  if (['pdf', 'doc', 'docx', 'xls', 'xlsx', 'ppt', 'pptx', 'txt', 'odt'].includes(ext)) {
    return { id: 'documents', label: 'Documentos', color: '#2563eb' }
  }
  return { id: 'others', label: 'Outros', color: '#94a3b8' }
}

function selectDownload(item: DownloadItem, event?: MouseEvent): void {
  const next = new Set(selectedDownloadIds.value)
  if (event?.shiftKey && lastSelectedDownloadId.value) {
    const ids = orderedItems.value.map((entry) => entry.id)
    const start = ids.indexOf(lastSelectedDownloadId.value)
    const end = ids.indexOf(item.id)
    if (start >= 0 && end >= 0) {
      const [from, to] = start <= end ? [start, end] : [end, start]
      for (const id of ids.slice(from, to + 1)) next.add(id)
    }
  } else if (event?.metaKey || event?.ctrlKey) {
    if (next.has(item.id)) next.delete(item.id)
    else next.add(item.id)
    lastSelectedDownloadId.value = item.id
  } else {
    next.clear()
    next.add(item.id)
    lastSelectedDownloadId.value = item.id
  }
  selectedDownloadIds.value = next
}

// ── Ações em lote sobre a seleção múltipla (barra visível) ──
const selectedItems = computed(() =>
  items.value.filter((item) => selectedDownloadIds.value.has(item.id)),
)
const canBulkPause = computed(() => selectedItems.value.some((item) => actionsFor(item).canPause))
const canBulkResume = computed(() => selectedItems.value.some((item) => actionsFor(item).canResume))
const canBulkRemove = computed(() => selectedItems.value.some((item) => actionsFor(item).canRemove))

async function runBulkAction(action: 'pause' | 'resume' | 'cancel' | 'remove'): Promise<void> {
  const targets = [...selectedItems.value]
  for (const item of targets) {
    const capabilities = actionsFor(item)
    if (action === 'pause' && capabilities.canPause) await pause(item.id)
    if (action === 'resume' && capabilities.canResume) await resume(item.id)
    if (action === 'cancel' && capabilities.canCancel) await cancel(item.id)
    if (action === 'remove' && capabilities.canRemove) await remove(item.id)
  }
  await hydrate()
}

function clearDownloadSelection(): void {
  selectedDownloadIds.value = new Set()
  lastSelectedDownloadId.value = null
}

function selectAllVisibleDownloads(): void {
  const next = new Set<string>()
  for (const item of orderedItems.value) next.add(item.id)
  selectedDownloadIds.value = next
  lastSelectedDownloadId.value = orderedItems.value.at(-1)?.id ?? null
}

function closeContextMenu(): void {
  contextMenu.value = { visible: false, x: 0, y: 0, itemId: null }
  displayMenuOpen.value = false
  sortMenuOpen.value = false
}

function openContextMenu(item: DownloadItem, event: MouseEvent): void {
  // Não marca o checkbox da linha: contextSelection já cai de volta pro item
  // clicado quando não há seleção ativa (ver computed acima). Marcar aqui de
  // graça ligava o modo de seleção múltipla só por abrir o menu de 3 pontos.
  contextMenu.value = {
    visible: true,
    x: Math.min(event.clientX, window.innerWidth - 260),
    y: event.clientY,
    itemId: item.id,
  }
  // Depois de renderizar, mede a altura real e reposiciona pra caber na tela — assim
  // o último item (ex.: apagar) nunca fica fora quando o clique é perto do rodapé.
  void nextTick(() => {
    const el = contextMenuRef.value
    if (!el) return
    const margin = 8
    const rect = el.getBoundingClientRect()
    if (rect.bottom > window.innerHeight - margin) {
      contextMenu.value.y = Math.max(margin, window.innerHeight - rect.height - margin)
    }
    if (rect.right > window.innerWidth - margin) {
      contextMenu.value.x = Math.max(margin, window.innerWidth - rect.width - margin)
    }
  })
}

function contextCan(action: string): boolean {
  return contextSelection.value.some((item) => actionsFor(item)[action])
}

// Quanto a fila ainda vai ocupar em cada PASTA de destino. O App.vue descobre em qual disco cada
// pasta está, para o painel de espaço mostrar o disco certo (e não só o da pasta padrão).
let lastQueuedByFolder = ''
function emitQueuedByFolder(): void {
  const byFolder = new Map<string, number>()
  for (const item of items.value) {
    if (isTerminal(item.status) || !item.outputPath) continue
    const folder = item.outputPath.replace(/[\\/][^\\/]*$/, '') || '/'
    const remaining = Math.max(0, (item.size ?? 0) * (1 - (item.percent ?? 0) / 100))
    byFolder.set(folder, (byFolder.get(folder) ?? 0) + remaining)
  }
  // Arredonda para MB: a precisão de bytes mudaria a cada segundo e refaria a tela à toa.
  const entries = [...byFolder].map(([path, bytes]) => ({ path, bytes: Math.round(bytes / 1048576) * 1048576 }))
  // Só avisa quando mudou de verdade, para a tela não refazer contas à toa a cada segundo.
  const signature = JSON.stringify(entries)
  if (signature === lastQueuedByFolder) return
  lastQueuedByFolder = signature
  emit('queued-by-path', entries)
}

function hasColumn(column: string): boolean {
  return visibleColumns.value.includes(column)
}

// ── Configuração de exibição do bloco de download (densidade + campos) ──
const displayMenuOpen = ref(false)
const densityOptions: Array<{
  value: 'comfortable' | 'compact' | 'dense'
  label: string
  icon: string
}> = [
  { value: 'comfortable', label: 'Confortável', icon: 'pi pi-align-justify' },
  { value: 'compact', label: 'Compacto', icon: 'pi pi-bars' },
  { value: 'dense', label: 'Denso', icon: 'pi pi-list' },
]
const columnOptions: Array<{ id: string; label: string }> = [
  { id: 'name', label: 'Nome' },
  { id: 'status', label: 'Status' },
  { id: 'size', label: 'Tamanho' },
  { id: 'progress', label: 'Progresso' },
  { id: 'speed', label: 'Velocidade' },
  { id: 'eta', label: 'ETA' },
  { id: 'host', label: 'Host / ícone' },
  { id: 'package', label: 'Pacote' },
  { id: 'added', label: 'Adicionado' },
  { id: 'completed', label: 'Concluído' },
  { id: 'hash', label: 'Hash' },
]

function toggleDisplayMenu(): void {
  displayMenuOpen.value = !displayMenuOpen.value
}

function setDensity(value: 'comfortable' | 'compact' | 'dense'): void {
  uiDensity.value = value
  void persistDisplaySettings()
}

function toggleColumn(column: string): void {
  if (visibleColumns.value.includes(column)) {
    visibleColumns.value = visibleColumns.value.filter((item) => item !== column)
  } else {
    // Mantém a ordem canônica de defaultColumns ao reativar um campo.
    visibleColumns.value = defaultColumns.filter(
      (item) => item === column || visibleColumns.value.includes(item)
    )
  }
  void persistDisplaySettings()
}

function toggleReorderAnimations(): void {
  reorderAnimations.value = !reorderAnimations.value
  void persistDisplaySettings()
}

function applyDisplaySettings(settings: {
  visibleColumns?: unknown
  uiDensity?: unknown
  reorderAnimations?: unknown
} | null | undefined): void {
  if (Array.isArray(settings?.visibleColumns) && settings.visibleColumns.length > 0) {
    const known = new Set(defaultColumns)
    visibleColumns.value = settings.visibleColumns.filter(
      (column): column is string => typeof column === 'string' && known.has(column)
    )
  }
  if (settings?.uiDensity === 'comfortable' || settings?.uiDensity === 'compact' || settings?.uiDensity === 'dense') {
    uiDensity.value = settings.uiDensity
  }
  if (typeof settings?.reorderAnimations === 'boolean') {
    reorderAnimations.value = settings.reorderAnimations
  }
}

// Chegaram downloads novos e/ou pacotes (ex.: o Capturador agrupou uma temporada): relê os dois.
function onQueueChanged(): void {
  void refreshPackages()
  void hydrate()
}

function onSettingsUpdated(event: Event): void {
  applyDisplaySettings((event as CustomEvent).detail)
}

async function persistDisplaySettings(): Promise<void> {
  const settings = await window.api.settings.load().catch(() => null)
  if (!settings) return
  await window.api.settings
    .save({
      ...settings,
      visibleColumns: [...visibleColumns.value],
      uiDensity: uiDensity.value,
      reorderAnimations: reorderAnimations.value,
    })
    .catch(() => null)
}

function formatDateTime(timestamp: number): string {
  return new Date(timestamp).toLocaleString('pt-BR', {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
}

/** Encurta path longo mantendo início e o arquivo final (legível na linha). */
function shortPath(path: string): string {
  if (!path) return ''
  const normalized = path.replace(/\\/g, '/')
  if (normalized.length <= 64) return path
  const parts = normalized.split('/').filter(Boolean)
  if (parts.length <= 2) return path
  const file = parts[parts.length - 1]
  const parent = parts[parts.length - 2]
  const root = parts[0]
  return `${root}/…/${parent}/${file}`
}

/** Tentativas só importam enquanto o item ainda pode rodar/retryar. */
function showRetryChip(item: DownloadItem): boolean {
  if ((item.maxRetries ?? 0) <= 0) return false
  if (
    item.status === DownloadStatusEnum.Complete
    || item.status === DownloadStatusEnum.Cancelled
  ) {
    return false
  }
  return (
    item.status === DownloadStatusEnum.Pending
    || item.status === DownloadStatusEnum.Downloading
    || item.status === DownloadStatusEnum.Paused
    || item.status === DownloadStatusEnum.Error
    || item.status === DownloadStatusEnum.Corrupted
    || item.status === DownloadStatusEnum.RateLimited
    || item.status === DownloadStatusEnum.WaitingCaptcha
    || item.status === DownloadStatusEnum.DiskFull
    || item.status === DownloadStatusEnum.Verifying
    || (item.retryCount ?? 0) > 0
  )
}

function recordSpeedSample(id: string, speed: number): void {
  const samples = speedSamples.value[id] ?? []
  speedSamples.value = {
    ...speedSamples.value,
    [id]: [...samples.slice(-29), Math.max(0, speed)],
  }
  drawSparkline(id)
}

function smoothSpeedSample(id: string, rawSpeed: number): number {
  rawSpeeds.value = { ...rawSpeeds.value, [id]: Math.max(0, Number.isFinite(rawSpeed) ? rawSpeed : 0) }
  const previous = smoothedSpeeds.value[id] ?? 0
  if (!Number.isFinite(rawSpeed) || rawSpeed <= 0) {
    // rawSpeed=0 (progresso realmente parou) some direto — decair aos poucos
    // fazia o card mostrar velocidade residual por vários segundos mesmo
    // depois do download/pasta já ter terminado.
    smoothedSpeeds.value = { ...smoothedSpeeds.value, [id]: 0 }
    return 0
  }
  const cappedRaw = Math.min(rawSpeed, 200 * 1024 * 1024)
  const spikeLimited = previous > 0 ? Math.min(cappedRaw, previous * 3 + 512 * 1024) : cappedRaw
  const next = previous > 0
    ? Math.round(previous * 0.72 + spikeLimited * 0.28)
    : spikeLimited
  smoothedSpeeds.value = { ...smoothedSpeeds.value, [id]: next }
  return next
}

function hasSpeedSparkline(item: DownloadItem): boolean {
  return (speedSamples.value[item.id]?.length ?? 0) > 1 || effectiveSpeedValue(item) > 0
}

function setSparklineCanvas(id: string) {
  return (el: unknown) => {
    if (el instanceof HTMLCanvasElement) {
      sparklineCanvases.set(id, el)
      drawSparkline(id)
    } else {
      sparklineCanvases.delete(id)
    }
  }
}

function drawSparkline(id: string): void {
  const canvas = sparklineCanvases.get(id)
  if (!canvas) return
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const samples = speedSamples.value[id] ?? []
  ctx.clearRect(0, 0, canvas.width, canvas.height)
  if (samples.length < 2) return

  const max = Math.max(...samples, 1)
  ctx.lineWidth = 1.8
  ctx.lineCap = 'round'
  ctx.lineJoin = 'round'
  ctx.strokeStyle = getComputedStyle(canvas).color || '#5b7cff'
  ctx.beginPath()
  samples.forEach((speed, index) => {
    const x = (index / (samples.length - 1)) * (canvas.width - 2) + 1
    const y = canvas.height - 2 - (speed / max) * (canvas.height - 5)
    if (index === 0) ctx.moveTo(x, y)
    else ctx.lineTo(x, y)
  })
  ctx.stroke()
}

function providerIconStyle(moduleId: string): Record<string, string> {
  const color = modulesById.value[moduleId]?.color ?? getProviderColor(moduleId)
  return {
    color,
    borderColor: `${color}44`,
    background: `color-mix(in srgb, ${color} 12%, var(--bg-card))`,
  }
}

// Ícone principal (à esquerda) da linha: usa o SVG de marca do provedor quando
// existe; senão (Direct HTTP / desconhecido) tenta um ícone de app pelo formato do
// arquivo (MKV→VLC, RAR→WinRAR…); por fim, cai no ícone padrão do provedor.
function leadingIconSvg(item: DownloadItem): string {
  if (!hasProviderIcon(item.moduleId)) {
    const fileIcon = getFileTypeAppIcon(item.title || item.url)
    if (fileIcon) return fileIcon.svg
  }
  return getIcon(item.moduleId).svg
}

function childAppIcon(filename: string) {
  return getFileTypeAppIcon(filename)
}

function fileTypeLabel(item: DownloadItem): string {
  return getFileTypeAppIcon(item.title || item.url)?.app ?? getFileIcon(item.title || item.url, undefined, item.isFolder).alt
}

function leadingIconStyle(item: DownloadItem): Record<string, string> {
  // Ícones de app são coloridos por conta própria: não aplicamos o tom do provedor.
  if (!hasProviderIcon(item.moduleId) && getFileTypeAppIcon(item.title || item.url)) {
    return { background: 'var(--bg-card)', borderColor: 'var(--border-color)' }
  }
  return providerIconStyle(item.moduleId)
}

function isPremiumProvider(moduleId: string): boolean {
  return ['rapidgator', 'katfile', 'terabox'].includes(moduleId)
}

function providerWaitNotice(item: DownloadItem): { label: string; title: string } | null {
  const waitingForProvider = item.status === DownloadStatusEnum.RateLimited
    || (item.status === DownloadStatusEnum.Pending && isWaitingRetryNow(item))
    || item.errorKind === 'provider_limit'
  if (!waitingForProvider) return null

  const provider = moduleLabel(item.moduleId)
  const details = item.error?.trim() || `O ${provider} pediu uma nova tentativa.`

  // Só um download do host por vez (ex.: Mega): não é cota, é a vez dele —
  // mensagem diferente da de rate-limit pra não confundir os dois motivos.
  if (item.errorKind === 'provider_limit') {
    const label = `${provider}: aguardando a vez (1 por vez)`
    return { label, title: details }
  }

  const knownLimits: Record<string, string> = {
    mega: 'Mega: cota de tráfego por IP',
    fichier: '1Fichier: janela gratuita por IP',
    brfiles: 'BRFiles: limite do plano gratuito',
    moondl: 'MoonDL: limite do plano gratuito',
    rapidgator: 'Rapidgator: limite do plano gratuito',
    brupload: 'BRUpload: limite temporário',
  }
  const fallbackLabel = knownLimits[item.moduleId] ?? `${provider}: aguardando liberação do host`
  // Quando o host confirma um prazo real, mostra o número em vez do texto
  // genérico — repetir "Xh Ym para desbloquear" na coluna Tempo restante E
  // aqui embaixo do status era redundante.
  const label = hasServerReportedWait(item) && item.retryAt && item.retryAt > nowTick.value
    ? t('rateLimitCountdown', { time: formatEta(Math.ceil((item.retryAt - nowTick.value) / 1000)) })
    : fallbackLabel
  return { label, title: `${fallbackLabel}. ${details}` }
}

function rowBadges(item: DownloadItem): Array<{ label: string; kind: string; title: string }> {
  const badges: Array<{ label: string; kind: string; title: string }> = []
  // Só o networkRoute DESTE item (não torActive global): ligar Tor num
  // download específico não liga o Tor geral, e o badge não pode dar a
  // entender isso — antes qualquer linha aparecia com "Tor" só porque o
  // widget geral estava conectado, mesmo sem esse download usar nada.
  if (item.networkRoute?.mode === 'tor' && !isTerminal(item.status)) {
    badges.push({
      label: item.networkRoute?.isolated ? 'Tor isolado' : 'Tor',
      kind: 'tor',
      title: item.networkRoute?.isolated
        ? 'Este download usa credenciais SOCKS próprias para forçar circuito separado'
        : 'Este download está usando a rota Tor ativa',
    })
  }
  if (isPremiumProvider(item.moduleId)) {
    badges.push({ label: 'Premium', kind: 'premium', title: 'Host com fluxo premium ou sessão dedicada' })
  }
  if (item.status === DownloadStatusEnum.WaitingCaptcha) {
    badges.push({ label: 'Captcha', kind: 'captcha', title: 'Aguardando resolução de captcha' })
  } else if (captchaSolvedIds.value.has(item.id)) {
    badges.push({ label: 'Captcha ok', kind: 'captcha-ok', title: 'Captcha resolvido nesta sessão' })
  }
  if (item.status === DownloadStatusEnum.RateLimited) {
    badges.push({ label: 'Rate-limited', kind: 'limited', title: 'Download aguardando janela de rate-limit' })
  }
  if (item.sequential) {
    badges.push({ label: 'Sequential', kind: 'sequential', title: 'Download sequencial ativado' })
  }
  if (item.expectedHash) {
    badges.push({
      label: item.status === DownloadStatusEnum.Complete ? `Verificado ${item.expectedHash.algorithm.toUpperCase()}` : item.expectedHash.algorithm.toUpperCase(),
      kind: 'verified',
      title: `Hash ${item.expectedHash.algorithm.toUpperCase()}: ${item.expectedHash.value}`,
    })
  }
  if (item.parallelParts && item.parallelParts > 1) {
    if (singleConnectionDownloads.value.has(item.id)) {
      badges.push({
        label: '1 parte',
        kind: 'parts',
        title: 'Baixando em 1 parte — o provedor não permite multi-conexão neste arquivo',
      })
    } else {
      badges.push({ label: `${item.parallelParts} partes`, kind: 'parts', title: 'Download segmentado em partes paralelas' })
    }
  }
  if (item.speedLimitKib && item.speedLimitKib > 0) {
    badges.push({
      label: `≤ ${formatSpeedLimit(item.speedLimitKib)}`,
      kind: 'speed-limit',
      title: 'Limite de velocidade individual deste download',
    })
  }
  return badges
}

// Retorna o preenchimento (%) de cada segmento da barra dividida, ou null quando o
// download não está de fato em partes (aí usa a barra normal).
function downloadSegments(item: DownloadItem): number[] | null {
  // Só mostra a barra segmentada enquanto realmente baixando (some na finalização,
  // conclusão, pausa, etc.) — evita mostrar "partes ativas" a 100% durante o merge.
  if (item.status !== DownloadStatusEnum.Downloading) return null
  const parts = partProgress.value[item.id]
  if (!parts) return null
  const count = item.parallelParts && item.parallelParts > 1
    ? item.parallelParts
    : Object.keys(parts).length
  if (count <= 1) return null
  const segments: number[] = []
  for (let i = 0; i < count; i++) {
    const part = parts[i]
    segments.push(part && part.total > 0 ? Math.min(100, Math.floor((part.bytes / part.total) * 100)) : 0)
  }
  return segments
}

// Formata um limite em KiB/s de forma legível (MB/s quando ≥ 1 MB/s).
function formatSpeedLimit(kib: number): string {
  if (kib >= 1024) {
    const mb = kib / 1024
    return `${Number.isInteger(mb) ? mb : mb.toFixed(1)} MB/s`
  }
  return `${kib} KB/s`
}

function networkRouteLabel(item: DownloadItem): string {
  const route = item.networkRoute
  if (route?.mode === 'tor') {
    const exit = route.exitIp || route.exitCountry
    const base = route.isolated ? 'Tor isolado' : 'Tor'
    return exit ? `${base} · ${exit}` : `${base} · ${route.proxyHost ?? '127.0.0.1'}:${route.proxyPort ?? 9150}`
  }
  // Ligar o Tor geral (daemon rodando) NÃO significa que ESTE download em
  // específico está passando por ele — só os que pedem circuito isolado
  // (networkRoute.mode==='tor', acima) de verdade usam. Mostrar "Tor global"
  // pra qualquer item só porque o daemon está de pé (ex.: ligado manualmente
  // só pra liberar UM download com kill switch) é enganoso — já tinha sido
  // corrigido no badge pequeno da linha, mas não aqui.
  return 'Conexão direta'
}

function sortedDetailEvents(id: string): DownloadEvent[] {
  return [...(detailEvents.value[id] ?? [])].sort((left, right) => right.createdAt - left.createdAt)
}

function eventKindLabel(kind: string): string {
  const labels: Record<string, string> = {
    created: 'Criado',
    started: 'Iniciado',
    paused: 'Pausado',
    cancelled: 'Cancelado',
    completed: 'Concluído',
    error: 'Erro',
    removed: 'Removido',
    removed_files: 'Arquivos apagados',
    retry: 'Nova tentativa',
    forced: 'Forçado',
  }
  return labels[kind] ?? kind
}

async function refreshPackages(): Promise<void> {
  packages.value = await window.api.packages.list().catch(() => packages.value)
}

function toggleQueuePanel(): void {
  queuePanelCollapsed.value = !queuePanelCollapsed.value
}

async function forceNextQueued(): Promise<void> {
  const next = nextQueueItems.value[0]
  if (!next) return
  await force(next.id)
}

async function dropQueuedBefore(target: DownloadItem): Promise<void> {
  if (!draggedPreviewId.value || draggedPreviewId.value === target.id) return
  const dragged = items.value.find((item) => item.id === draggedPreviewId.value)
  if (!dragged) return
  await window.api.downloads.setPriority(dragged.id, (target.priority ?? 0) + 1).catch(() => null)
  dragged.priority = (target.priority ?? 0) + 1
  draggedPreviewId.value = null
  await hydrate()
}

function rateLimitCountdown(item: DownloadItem): string {
  if (!item.retryAt || item.retryAt <= nowTick.value) return 'pronto para tentar'
  return formatEta(Math.ceil((item.retryAt - nowTick.value) / 1000))
}

// A virtualização antiga desligava assim que existia um pacote — e o caso
// real é justamente a lista agrupada. Também estimava 168px por linha quando
// o card tem 56px, então o espaçador comia itens no fim da rolagem.
const CARD_HEIGHT = { comfortable: 56, compact: 40, dense: 28 } as const
const PACKAGE_HEADER_HEIGHT = 64
const FOLDER_EXTRA = 220
const DETAIL_EXTRA = 360
const listViewportHeight = ref(900)
let listResizeObserver: ResizeObserver | null = null

const layoutRows = computed(() => {
  const card = CARD_HEIGHT[uiDensity.value]
  const collapsed = collapsedPackages.value
  const rows: Array<{ item: DownloadItem; height: number }> = []
  const seen = new Set<string>()
  for (const item of orderedItems.value) {
    const packageId = item.packageId
    if (packageId) {
      const first = !seen.has(packageId)
      if (first) seen.add(packageId)
      if (!first && collapsed[packageId]) continue
      let height = first ? PACKAGE_HEADER_HEIGHT : 0
      if (!collapsed[packageId]) {
        height += card
        if (isExpanded(item.id)) height += FOLDER_EXTRA
        if (isDetailExpanded(item.id)) height += DETAIL_EXTRA
      }
      if (height > 0) rows.push({ item, height })
    } else {
      let height = card
      if (isExpanded(item.id)) height += FOLDER_EXTRA
      if (isDetailExpanded(item.id)) height += DETAIL_EXTRA
      rows.push({ item, height })
    }
  }
  return rows
})

const layoutOffsets = computed(() => {
  const rows = layoutRows.value
  const offsets = new Array<number>(rows.length + 1)
  offsets[0] = 0
  for (let index = 0; index < rows.length; index++) {
    offsets[index + 1] = offsets[index] + rows[index].height
  }
  return offsets
})

const listVirtualized = computed(() => layoutRows.value.length > 40)

// A animação de reordenar (FLIP) só vale para listas pequenas. Com dezenas de linhas, qualquer
// mudança de altura (um aviso que aparece/some, status que alterna) empurra todas as linhas abaixo
// e dispara uma animação em cada uma, sem parar: era o "pisca" da lista com muitos downloads
// (milhares de mudanças de estilo por segundo).
const REORDER_ANIMATION_MAX_ROWS = 15
const animateReorder = computed(
  () => reorderAnimations.value && !listVirtualized.value && layoutRows.value.length <= REORDER_ANIMATION_MAX_ROWS,
)

const visibleLayout = computed(() => {
  const rows = layoutRows.value
  if (!listVirtualized.value) {
    return { rows: rows.map((row) => row.item), top: 0, bottom: 0 }
  }
  const slice = variableVirtualRange(
    listScrollTop.value,
    listViewportHeight.value || 900,
    layoutOffsets.value,
    480,
  )
  return {
    rows: rows.slice(slice.start, slice.end).map((row) => row.item),
    top: slice.top,
    bottom: slice.bottom,
  }
})

// ── Lifecycle ──────────────────────────────────────────────
onMounted(async () => {
  isMounted = true
  if (itemsContainerRef.value && typeof ResizeObserver !== 'undefined') {
    const element = itemsContainerRef.value
    const measure = (): void => {
      listViewportHeight.value = element.clientHeight || 900
    }
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    listResizeObserver = observer
  }
  void window.api.apiBridge?.getIds().then((ids) => { apiDownloadIds.value = ids }).catch(() => null)
  offApiIds = window.api.apiBridge?.onIdsChanged((ids) => { apiDownloadIds.value = ids }) ?? null
  window.addEventListener('click', closeContextMenu)
  window.addEventListener('blur', closeContextMenu)
  window.addEventListener('keydown', onQueuePanelHotkey)
  window.addEventListener('gdownloader-settings-updated', onSettingsUpdated)
  window.addEventListener('gdownloader-queue-changed', onQueueChanged)
  retryTimer = window.setInterval(() => {
    nowTick.value = Date.now()
    if (++sortTickCounter >= 5) {
      sortTickCounter = 0
      sortTick.value = nowTick.value
    }
    // Uma passada só pela lista (antes eram três, com cópias intermediárias).
    let totalSpeed = 0
    let queuedBytes = 0
    for (const item of items.value) {
      if (item.status === DownloadStatusEnum.Downloading) {
        const speed = effectiveSpeedValue(item)
        recordSpeedSample(item.id, speed)
        totalSpeed += speed
      }
      // Espaço que ainda será ocupado no disco pela fila (segmento amarelo do disco).
      if (!isTerminal(item.status)) {
        queuedBytes += Math.max(0, (item.size ?? 0) * (1 - (item.percent ?? 0) / 100))
      }
    }
    recordStatSpeedSample(totalSpeed)
    emit('global-speed', totalSpeed)
    emit('queued-bytes', Math.round(queuedBytes))
    emitQueuedByFolder()
  }, 1000)
  // Hydrate de reconciliação: o WS é a fonte da verdade. Full list só a cada 15s
  // (antes 4s) para capturar drift, sem martelar a API e re-renderizar a lista.
  hydrateTimer = window.setInterval(() => {
    if (!isMounted) return
    const hasLiveQueue = items.value.some((item) => !isTerminal(item.status))
    if (!hasLiveQueue && items.value.length > 0) return
    void hydrate()
  }, 15_000)

  // Load module metadata for labels
  const modules = await window.api.modules.list().catch(() => [])
  modulesById.value = modules.reduce<Record<string, ModuleSummary>>((acc, mod) => {
    acc[mod.id] = { id: mod.id, name: mod.name, color: mod.color }
    return acc
  }, {})
  // 'torrent' não é um provider de /providers (não vem de /providers) — registra à mão
  // pra moduleLabel()/badges mostrarem "Torrent" em vez do id cru.
  modulesById.value.torrent = { id: 'torrent', name: 'Torrent', color: '#8b5cf6' }

  const settings = await window.api.settings.load().catch(() => null)
  applyDisplaySettings(settings)
  await refreshPackages()

  packageRefreshTimer = window.setInterval(() => {
    void refreshPackages()
  }, 30_000)

  // Load existing downloads from backend
  await hydrate()
  await hydrateTorrents()
  // Sem torrents na lista, consulta só a cada ~10 s (para achar um torrent adicionado por fora);
  // com torrents, a cada 2 s como antes.
  let torrentIdleTicks = 0
  torrentPollTimer = window.setInterval(() => {
    if (!isMounted) return
    if (!items.value.some((item) => isTorrentItemId(item.id)) && ++torrentIdleTicks % 5 !== 0) return
    void hydrateTorrents()
  }, 2000)

  // Real-time progress events
  unsubs.push(
    window.api.downloads.on('download:progress', (event: unknown) => {
      const ev = event as {
        type?: string
        id: string
        bytes?: number
        total?: number
        speed?: number
        eta?: number
        child_path?: string
        status?: string
        child_filename?: string
        child_bytes?: number
        child_total?: number
        child_speed?: number
        child_eta?: number
        package_id?: string | null
        packageId?: string | null
      }
      if (!ev?.id) return
      const idx = itemIndexById.value[ev.id] ?? -1
      if (idx >= 0) {
        const rawTotal = ev.total ?? items.value[idx].size
        const isSyntheticYoutubeProgress = items.value[idx].moduleId === 'youtube' && rawTotal === 10_000
        const total = rawTotal
        const displaySize = isSyntheticYoutubeProgress ? items.value[idx].size : rawTotal
        const bytes = ev.bytes ?? 0

        // Rastreia progresso por-parte (child_path "part:N") para a barra segmentada.
        const partMatch = ev.child_path?.match(/^part[:-](\d+)$/)
        if (partMatch) {
          const index = Number(partMatch[1])
          // Muta direto (o ref de objeto é reativo em profundidade) em vez de clonar
          // o mapa inteiro a cada mensagem — evita lixo/GC no caminho quente.
          if (!partProgress.value[ev.id]) {
            partProgress.value[ev.id] = {}
          }
          partProgress.value[ev.id][index] = { bytes: ev.child_bytes ?? 0, total: ev.child_total ?? 0 }
          if (singleConnectionDownloads.value.has(ev.id)) {
            const next = new Set(singleConnectionDownloads.value)
            next.delete(ev.id)
            singleConnectionDownloads.value = next
          }
        } else if (
          (items.value[idx].parallelParts ?? 1) > 1 &&
          bytes > 262_144 &&
          !partProgress.value[ev.id] &&
          !singleConnectionDownloads.value.has(ev.id)
        ) {
          // Pediu multi-conexão, mas o provedor está mandando o arquivo inteiro numa
          // única conexão (não devolveu 206) → informa o usuário.
          singleConnectionDownloads.value = new Set(singleConnectionDownloads.value).add(ev.id)
        }

        let nextChildren = items.value[idx].children
        if (items.value[idx].moduleId === 'youtube' && ev.child_filename) {
          stageLabels.value = {
            ...stageLabels.value,
            [ev.id]: ev.child_filename,
          }
        }
        if (ev.child_filename && nextChildren?.length) {
          nextChildren = nextChildren.map((child) => {
            const matches = ev.child_path
              ? child.path === ev.child_path
                || child.sourceUrl === ev.child_path
                || (items.value[idx].moduleId === 'youtube'
                  && !!child.sourceUrl
                  && sameYouTubeSelection(child.sourceUrl, ev.child_path))
              : child.filename === ev.child_filename

            if (!matches) {
              return child.status === DownloadStatusEnum.Downloading
                ? { ...child, speedBps: 0, etaSec: 0 }
                : child
            }

            const childTotal = ev.child_total ?? child.size ?? 0
            const childBytes = Math.max(child.bytesDownloaded ?? 0, ev.child_bytes ?? child.bytesDownloaded ?? 0)
            const childSpeed = smoothSpeedSample(`${ev.id}:${child.path ?? child.sourceUrl ?? child.filename}`, ev.child_speed ?? child.speedBps ?? 0)
            const childStatus =
              childTotal > 0 && childBytes >= childTotal
                ? DownloadStatusEnum.Complete
                : DownloadStatusEnum.Downloading

            return {
              ...child,
              bytesDownloaded: childBytes,
              speedBps: childSpeed,
              etaSec: ev.child_eta ?? child.etaSec ?? 0,
              status: childStatus
            }
          })
        }

        const isFolder = items.value[idx].isFolder && (nextChildren?.length ?? 0) > 0
        const aggregatedChildBytes = isFolder
          ? nextChildren!.reduce((sum, child) => sum + (child.bytesDownloaded ?? 0), 0)
          : bytes
        const rawAggregatedChildSpeed = isFolder
          ? nextChildren!.reduce((sum, child) => sum + (child.speedBps ?? 0), 0)
          : (ev.speed ?? 0)
        const aggregatedChildSpeed = smoothSpeedSample(ev.id, rawAggregatedChildSpeed)
        const computedPercent = total > 0
          ? Math.min(100, Math.floor((aggregatedChildBytes / total) * 100))
          : items.value[idx].percent
        const aggregatedPercent = items.value[idx].status === DownloadStatusEnum.Downloading
          ? Math.max(items.value[idx].percent ?? 0, computedPercent)
          : computedPercent
        const aggregatedEta = aggregatedChildSpeed > 0 && total > aggregatedChildBytes
          ? Math.floor((total - aggregatedChildBytes) / aggregatedChildSpeed)
          : 0

        // Barra/percent atualiza sempre; velocidade e ETA só a cada ~1.2s (anti-flicker).
        const nowMs = Date.now()
        const showTimes = nowMs - (timeDisplayThrottle.get(ev.id) ?? 0) >= TIME_DISPLAY_INTERVAL_MS
        if (showTimes) timeDisplayThrottle.set(ev.id, nowMs)
        scheduleItemPatch(ev.id, {
          percent: aggregatedPercent,
          ...(showTimes
            ? { speedBps: aggregatedChildSpeed, etaSec: isFolder ? aggregatedEta : (ev.eta ?? 0) }
            : {}),
          lastProgressAt: nowMs,
          status: (ev.status as DownloadItem['status']) ?? items.value[idx].status,
          size: displaySize > 0 ? displaySize : items.value[idx].size,
          // Evento de progresso quase nunca traz o pacote. Sem isso o
          // Object.assign gravava packageId: undefined e o grupo sumia
          // até o próximo restart, mesmo com package_id certo no banco.
          packageId: nextPackageId(items.value[idx].packageId, ev),
          // Keep parent bytes implicit in percent/size, but base folder progress on the sum of children.
          children: nextChildren
        })
        recordSpeedSample(ev.id, aggregatedChildSpeed)
        // Somar speed de todos os itens ativos (throttled a 200ms para não sobrecarregar)
        const now = Date.now()
        if (now - lastSpeedEmit >= 120) {
          lastSpeedEmit = now
          const totalSpeed = items.value
            .filter((i) => i.status === DownloadStatusEnum.Downloading)
            .reduce((sum, i) => sum + effectiveSpeedValue(i), 0)
          emit('global-speed', totalSpeed)
        }
      } else {
        // Unknown item — refresh list
        scheduleHydrate(100)
      }
    })
  )

  unsubs.push(
    window.api.downloads.on('download:verifying', (event: unknown) => {
      const ev = event as {
        id: string
        bytes_done?: number
        bytes_total?: number
      }
      if (!ev?.id) return
      const idx = itemIndexById.value[ev.id] ?? -1
      if (idx < 0) {
        scheduleHydrate(100)
        return
      }

      const total = ev.bytes_total ?? items.value[idx].size
      const bytesDone = ev.bytes_done ?? 0
      const percent = total > 0
        ? Math.min(100, Math.floor((bytesDone / total) * 100))
        : items.value[idx].percent

      patchItemAt(idx, {
        status: DownloadStatusEnum.Verifying,
        percent,
        size: total > 0 ? total : items.value[idx].size,
        speedBps: 0,
        etaSec: 0,
        lastProgressAt: Date.now(),
      })
    })
  )

  unsubs.push(
    window.api.downloads.on('download:complete', (event: unknown) => {
      const ev = event as { id: string; path?: string; outputPath?: string }
      if (!ev?.id) return
      const idx = itemIndexById.value[ev.id] ?? -1
      const outputPath = ev.path ?? ev.outputPath ?? ''
      if (idx >= 0) {
        recordSpeedSample(ev.id, 0)
        const restStages = { ...stageLabels.value }
        delete restStages[ev.id]
        stageLabels.value = restStages
        patchItemAt(idx, {
          status: DownloadStatusEnum.Complete,
          percent: 100,
          speedBps: 0,
          etaSec: 0,
          outputPath
        })
        emit('download-complete', {
          id: ev.id,
          outputPath,
          url: items.value[idx].url,
          title: items.value[idx].title,
          sha256Hash: items.value[idx].expectedHash?.algorithm === 'sha256'
            ? items.value[idx].expectedHash?.value
            : undefined,
        })

        // Auto-extract if enabled
        if (outputPath) {
          void window.api.settings.load().then((settings) => {
            if (!settings.autoExtract) return
            const passwords = (settings as { passwordList?: string[] }).passwordList ?? []
            return window.api.archive.autoExtract(outputPath, passwords).then((result) => {
              if (result.success && result.outputDir) {
                void window.api.system.notify('Extração concluída', result.outputDir).catch(() => null)
              } else if (result.error === 'WRONG_PASSWORD') {
                void window.api.system.notify('Extração falhou', 'Nenhuma senha funcionou').catch(() => null)
              }
            })
          }).catch(() => null)
        }
      }
      scheduleHydrate(900)
    })
  )

  unsubs.push(
    window.api.downloads.on('download:error', (event: unknown) => {
      const ev = event as { id: string; message?: string; error?: string }
      if (!ev?.id) return
      const idx = itemIndexById.value[ev.id] ?? -1
      if (idx >= 0) {
        recordSpeedSample(ev.id, 0)
        const restStages = { ...stageLabels.value }
        delete restStages[ev.id]
        stageLabels.value = restStages
        patchItemAt(idx, {
          status: DownloadStatusEnum.Error,
          speedBps: 0,
          etaSec: 0,
          error: ev.message ?? ev.error ?? 'Erro desconhecido'
        })
      }
      scheduleHydrate(900)
    })
  )

  // Status change events (includes rate_limited + waiting_captcha metadata)
  unsubs.push(
    window.api.downloads.on('download:status', (event: unknown) => {
      const ev = event as {
        type?: string
        id: string
        status?: DownloadItem['status']
        retry_at?: number
        captcha_type?: string
        captcha_sitekey?: string
        captcha_page_url?: string
        error?: string
      }
      if (!ev?.id) return
      if (ev.type === 'status_changed') {
        upsertById(ev.id, {
          status: ev.status,
          retryAt: ev.retry_at ? ev.retry_at * 1000 : undefined,
          captchaType: ev.captcha_type ?? undefined,
          captchaSitekey: ev.captcha_sitekey ?? undefined,
          captchaPageUrl: ev.captcha_page_url ?? undefined,
          error: ev.error ?? '',
          speedBps: 0,
          etaSec: 0,
        })
        // Flash só em transições NOTÁVEIS (concluído, corrompido, captcha, disco
        // cheio). O churn de auto-retry (Error→Pending→Baixando→Error…) NÃO pisca —
        // antes um download falho a retentar ficava piscando sem parar.
        if (ev.status && NOTABLE_FLASH_STATUSES.has(ev.status)) {
          flashingIds.value = new Set([...flashingIds.value, ev.id])
          setTimeout(() => {
            flashingIds.value = new Set([...flashingIds.value].filter((id) => id !== ev.id))
          }, 400)
        }
        void maybeResolveCaptchaById(ev.id)
        if (props.torActive && ev.status === DownloadStatusEnum.RateLimited && !torCircuitRetryIds.has(ev.id)) {
          torCircuitRetryIds.add(ev.id)
          void window.api.tor.newIdentity()
            .then(() => retry(ev.id))
            .catch(() => null)
        }
        if (ev.status && ev.status !== DownloadStatusEnum.RateLimited) {
          torCircuitRetryIds.delete(ev.id)
        }
        if (ev.status === DownloadStatusEnum.RateLimited) {
          maybeAutoEngageTor()
        }
        scheduleHydrate(900)
      } else {
        scheduleHydrate(300)
      }
    })
  )

  unsubs.push(
    window.api.downloads.on('download:cancelled', (event: unknown) => {
      const ev = event as { id: string }
      if (!ev?.id) return
      upsertById(ev.id, { status: DownloadStatusEnum.Cancelled })
      scheduleHydrate(900)
    })
  )
})

onUnmounted(() => {
  isMounted = false
  listResizeObserver?.disconnect()
  listResizeObserver = null
  if (itemPatchFrame !== 0) {
    cancelAnimationFrame(itemPatchFrame)
    itemPatchFrame = 0
  }
  pendingItemPatches.clear()
  offApiIds?.()
  offApiIds = null
  if (retryTimer !== null) {
    window.clearInterval(retryTimer)
    retryTimer = null
  }
  if (hydrateTimer !== null) {
    window.clearInterval(hydrateTimer)
    hydrateTimer = null
  }
  if (packageRefreshTimer !== null) {
    window.clearInterval(packageRefreshTimer)
    packageRefreshTimer = null
  }
  if (torrentPollTimer !== null) {
    window.clearInterval(torrentPollTimer)
    torrentPollTimer = null
  }
  if (scheduledHydrateTimer !== null) {
    window.clearTimeout(scheduledHydrateTimer)
    scheduledHydrateTimer = null
  }
  window.removeEventListener('click', closeContextMenu)
  window.removeEventListener('blur', closeContextMenu)
  window.removeEventListener('keydown', onQueuePanelHotkey)
  window.removeEventListener('mousemove', onMarqueeMove)
  window.removeEventListener('mouseup', endMarquee)
  window.removeEventListener('gdownloader-settings-updated', onSettingsUpdated)
  window.removeEventListener('gdownloader-queue-changed', onQueueChanged)
  for (const unsub of unsubs) unsub()
})

function onQueuePanelHotkey(event: KeyboardEvent): void {
  const target = event.target as HTMLElement | null
  if (target?.matches('input, textarea, select, [contenteditable="true"]')) return
  // Esc limpa a seleção múltipla (quando há algo selecionado).
  if (event.key === 'Escape' && selectedDownloadIds.value.size > 0) {
    clearDownloadSelection()
    return
  }
  if (event.key.toLowerCase() === 'q') {
    queuePanelCollapsed.value = !queuePanelCollapsed.value
  }
}

watch(activeCaptchaItem, (item) => {
  if (!item) {
    return
  }
  nextTick(() => {
    captchaPrimaryButtonRef.value?.focus()
    focusFirstDialogElement(captchaModalRef.value)
  })
})

// Dispara o Tor automático para downloads com a flag ligada que bateram no limite.
watch(
  () => items.value.map((item) => `${item.id}:${item.status}:${item.autoTorOnLimit ? 1 : 0}`).join(','),
  () => maybeAutoEngageTor(),
)

function mergeHydratedChildren(existing?: DownloadChild[], fresh?: DownloadChild[]): DownloadChild[] | undefined {
  if (!fresh) return existing
  if (!existing?.length) return fresh

  return fresh.map((child) => {
    const previous = existing.find((candidate) =>
      (!!child.path && candidate.path === child.path)
      || (!!child.sourceUrl && candidate.sourceUrl === child.sourceUrl)
      || (child.sourceUrl && candidate.sourceUrl && sameYouTubeSelection(candidate.sourceUrl, child.sourceUrl))
      || candidate.filename === child.filename
    )
    if (!previous) return child

    return {
      ...child,
      bytesDownloaded: Math.max(previous.bytesDownloaded ?? 0, child.bytesDownloaded ?? 0),
      speedBps: child.speedBps ?? previous.speedBps,
      etaSec: child.etaSec ?? previous.etaSec,
      status: child.status ?? previous.status,
    }
  })
}

function mergeHydratedDownload(existing: DownloadItem, fresh: DownloadItem): DownloadItem {
  // O snapshot de GET /downloads é a fonte da verdade do pacote: o backend
  // relê package_id do SQLite antes de responder (o Go grava o grupo direto
  // no banco). Evento de progresso parcial não passa por aqui — ele usa
  // nextPackageId, que não apaga o grupo quando o campo vem ausente.
  if (existing.status !== DownloadStatusEnum.Downloading || fresh.status !== DownloadStatusEnum.Downloading) {
    return {
      ...fresh,
      children: mergeHydratedChildren(existing.children, fresh.children),
    }
  }

  return {
    ...fresh,
    percent: Math.max(existing.percent ?? 0, fresh.percent ?? 0),
    speedBps: Math.max(existing.speedBps ?? 0, fresh.speedBps ?? 0),
    etaSec: fresh.etaSec || existing.etaSec,
    // O hydrate de reconciliação (a cada 15s) lia lastProgressAt do snapshot do
    // backend, que só tem resolução de segundo e atualiza por tick de progresso
    // do provider — menos preciso que o Date.now() já aplicado a cada mensagem
    // do WebSocket. Sobrescrever com o valor mais antigo derrubava a velocidade
    // pra 0 ("Conectando") por um instante a cada hydrate, mesmo com o download
    // ativo — sempre fica com o mais recente dos dois.
    lastProgressAt: Math.max(existing.lastProgressAt ?? 0, fresh.lastProgressAt ?? 0) || undefined,
    children: mergeHydratedChildren(existing.children, fresh.children),
  }
}

// ── Data methods ───────────────────────────────────────────
// Copia para `target` só os campos que mudaram de verdade. Antes o Object.assign regravava tudo a
// cada atualização, e campos como `children` (listas novas a cada leitura) faziam a linha inteira
// ser redesenhada mesmo sem nenhuma mudança — parte do "pisca" da lista.
function sameValue(left: unknown, right: unknown): boolean {
  if (left === right) return true
  if (typeof left !== 'object' || typeof right !== 'object' || left === null || right === null) return false
  try {
    return JSON.stringify(left) === JSON.stringify(right)
  } catch {
    return false
  }
}

function assignChanged<T extends object>(target: T, patch: Partial<T>): void {
  const record = target as Record<string, unknown>
  for (const [key, value] of Object.entries(patch)) {
    if (!sameValue(record[key], value)) record[key] = value
  }
}

async function hydrate(): Promise<void> {
  if (hydrateInFlight) {
    hydrateQueued = true
    return
  }
  hydrateInFlight = true
  try {
    if (!isMounted) return
    const fresh: DownloadItem[] = await window.api.downloads.list().catch(() => [])
    const freshById = new Map<string, DownloadItem>(fresh.map((item) => [item.id, item]))

    for (let i = items.value.length - 1; i >= 0; i--) {
      if (!freshById.has(items.value[i].id)) {
        items.value.splice(i, 1)
      }
    }

    // Um mapa id → posição, montado uma vez. Antes cada item novo varria a lista inteira
    // (findIndex), o que com centenas de downloads era O(N²) lendo proxies reativos.
    const positionById = new Map<string, number>()
    items.value.forEach((item, position) => positionById.set(item.id, position))
    for (const freshItem of fresh) {
      const idx = positionById.get(freshItem.id)
      if (idx !== undefined) {
        assignChanged(items.value[idx], mergeHydratedDownload(items.value[idx], freshItem))
      } else {
        positionById.set(freshItem.id, items.value.length)
        items.value.push(freshItem)
      }
    }

    rebuildItemIndex()

    for (const item of items.value) {
      if (item.status !== DownloadStatusEnum.WaitingCaptcha) {
        captchaAttemptedIds.delete(item.id)
        if (activeCaptchaId.value === item.id) {
          activeCaptchaId.value = null
        }
      }
    }

    for (const item of items.value) {
      if (item.status === DownloadStatusEnum.WaitingCaptcha) {
        void maybeResolveCaptcha(item)
      }
    }

    emit('count-change', items.value.length)
  } finally {
    hydrateInFlight = false
    if (hydrateQueued) {
      hydrateQueued = false
      if (isMounted) void hydrate()
    }
  }
}

// Torrents ficam fundidos no mesmo `items.value` dos downloads HTTP (mesma
// lista, mesmo card), mas são atualizados por um poll à parte — ver comentário
// em `torrentPollTimer`. Progresso de torrent é sempre o estado real do
// momento (não sofre do problema de "voltar" que o anti-flicker do hydrate()
// HTTP evita), então aqui é um merge direto por id, sem Math.max.
async function hydrateTorrents(): Promise<void> {
  if (!isMounted) return
  const list = await window.api.torrents.list().catch(() => [])
  const fresh = list.map(torrentToDownloadItem)
  const freshById = new Map(fresh.map((item) => [item.id, item]))

  for (let i = items.value.length - 1; i >= 0; i--) {
    const current = items.value[i]
    if (isTorrentItemId(current.id) && !freshById.has(current.id)) {
      items.value.splice(i, 1)
    }
  }

  let changed = false
  const torrentPositions = new Map<string, number>()
  if (fresh.length > 0) items.value.forEach((entry, position) => torrentPositions.set(entry.id, position))
  for (const item of fresh) {
    const idx = torrentPositions.get(item.id)
    if (idx !== undefined) {
      assignChanged(items.value[idx], item)
    } else {
      torrentPositions.set(item.id, items.value.length)
      items.value.push(item)
      changed = true
    }
  }

  rebuildItemIndex()
  if (changed) emit('count-change', items.value.length)
}

function scheduleHydrate(delayMs = 700): void {
  if (!isMounted) return
  if (scheduledHydrateTimer !== null) {
    window.clearTimeout(scheduledHydrateTimer)
  }
  scheduledHydrateTimer = window.setTimeout(() => {
    scheduledHydrateTimer = null
    void hydrate()
  }, delayMs)
}

// Dropdown de ordenação: escolha direta do campo/ordem (substitui o "cycle").
function pickSortMode(mode: DownloadSortMode): void {
  sortMode.value = mode
  sortMenuOpen.value = false
}

async function assignPackage(item: DownloadItem, packageId: string): Promise<void> {
  if (packageId) {
    await window.api.packages.assign(packageId, item.id).catch(() => null)
  } else {
    await window.api.packages.unassign(item.id).catch(() => null)
  }
  const idx = itemIndexById.value[item.id] ?? -1
  if (idx >= 0) {
    patchItemAt(idx, { packageId: packageId || undefined })
  }
}

function startPackageDrag(item: DownloadItem, event: DragEvent): void {
  draggedPackageItemId.value = item.id
  event.dataTransfer?.setData('application/x-gdownloader-download', item.id)
  event.dataTransfer?.setData('text/plain', item.id)
  if (event.dataTransfer) event.dataTransfer.effectAllowed = 'move'
}

function endPackageDrag(): void {
  draggedPackageItemId.value = null
  packageDropTargetId.value = null
  disarmRowDrag()
}

// A linha inteira precisa ser draggable="true" pro recurso de arrastar pra um
// pacote, mas isso deixa QUALQUER clique simples sujeito a virar um
// dragstart nativo do HTML5 (mousedown + qualquer micro-movimento, comum em
// trackpad) — no macOS isso disparava uma rajada de eventos internos do
// AppKit (NSDraggingSession) que fazia a janela inteira, até a barra
// lateral, piscar em branco por um frame ou dois. Corrigido "armando" o
// arraste só depois de segurar o clique 150ms: um clique normal solta antes
// disso e nunca chega a ficar draggable de verdade.
let rowDragArmTimer: number | null = null
const dragArmedId = ref<string | null>(null)
function armRowDrag(item: DownloadItem, event: MouseEvent): void {
  if (event.button !== 0) return
  if (rowDragArmTimer !== null) window.clearTimeout(rowDragArmTimer)
  rowDragArmTimer = window.setTimeout(() => {
    dragArmedId.value = item.id
  }, 150)
}
function disarmRowDrag(): void {
  if (rowDragArmTimer !== null) {
    window.clearTimeout(rowDragArmTimer)
    rowDragArmTimer = null
  }
  dragArmedId.value = null
}

// ── Seleção por arraste (marquee), estilo Finder/Explorer/jDownloader ─────
// Só começa quando o mousedown cai em área VAZIA da lista — nunca em cima de
// um card ou de um controle interativo (mesma exclusão de toggleDetailsFromCard,
// só que invertida: aqui é exatamente o contrário que queremos).
const marqueeActive = ref(false)
const marqueeStart = ref({ x: 0, y: 0 })
const marqueeEnd = ref({ x: 0, y: 0 })
let marqueeAdditive = false
let marqueeBaseSelection = new Set<string>()

const marqueeStyle = computed(() => {
  const left = Math.min(marqueeStart.value.x, marqueeEnd.value.x)
  const top = Math.min(marqueeStart.value.y, marqueeEnd.value.y)
  const width = Math.abs(marqueeEnd.value.x - marqueeStart.value.x)
  const height = Math.abs(marqueeEnd.value.y - marqueeStart.value.y)
  return { left: `${left}px`, top: `${top}px`, width: `${width}px`, height: `${height}px` }
})

function startMarquee(event: MouseEvent): void {
  if (event.button !== 0) return
  const target = event.target as HTMLElement | null
  if (target?.closest('button, input, select, a, label, .download-card, .package-parent-row, .queue-mini-row, .download-detail-panel, .context-menu')) {
    return
  }
  const container = itemsContainerRef.value
  if (!container) return
  const rect = container.getBoundingClientRect()
  const x = event.clientX - rect.left + container.scrollLeft
  const y = event.clientY - rect.top + container.scrollTop
  marqueeStart.value = { x, y }
  marqueeEnd.value = { x, y }
  marqueeActive.value = true
  marqueeAdditive = event.metaKey || event.ctrlKey || event.shiftKey
  marqueeBaseSelection = marqueeAdditive ? new Set(selectedDownloadIds.value) : new Set()
  if (!marqueeAdditive) selectedDownloadIds.value = new Set()
  window.addEventListener('mousemove', onMarqueeMove)
  window.addEventListener('mouseup', endMarquee)
}

function onMarqueeMove(event: MouseEvent): void {
  if (!marqueeActive.value) return
  const container = itemsContainerRef.value
  if (!container) return
  const rect = container.getBoundingClientRect()
  marqueeEnd.value = {
    x: event.clientX - rect.left + container.scrollLeft,
    y: event.clientY - rect.top + container.scrollTop,
  }
  applyMarqueeSelection(container)
}

function applyMarqueeSelection(container: HTMLElement): void {
  const containerRect = container.getBoundingClientRect()
  const left = Math.min(marqueeStart.value.x, marqueeEnd.value.x)
  const top = Math.min(marqueeStart.value.y, marqueeEnd.value.y)
  const right = Math.max(marqueeStart.value.x, marqueeEnd.value.x)
  const bottom = Math.max(marqueeStart.value.y, marqueeEnd.value.y)

  const rows = container.querySelectorAll<HTMLElement>('[data-download-id]')
  const next = new Set(marqueeBaseSelection)
  for (const row of rows) {
    const id = row.dataset.downloadId
    if (!id) continue
    const r = row.getBoundingClientRect()
    const rowLeft = r.left - containerRect.left + container.scrollLeft
    const rowTop = r.top - containerRect.top + container.scrollTop
    const rowRight = rowLeft + r.width
    const rowBottom = rowTop + r.height
    if (rowLeft < right && rowRight > left && rowTop < bottom && rowBottom > top) {
      next.add(id)
    }
  }
  selectedDownloadIds.value = next
}

function endMarquee(): void {
  marqueeActive.value = false
  window.removeEventListener('mousemove', onMarqueeMove)
  window.removeEventListener('mouseup', endMarquee)
}

function draggedDownloadId(event: DragEvent): string | null {
  return event.dataTransfer?.getData('application/x-gdownloader-download')
    || draggedPackageItemId.value
    || null
}

function markPackageDropTarget(packageId: string | undefined): void {
  if (packageId) packageDropTargetId.value = packageId
}

function clearPackageDropTarget(packageId: string | undefined): void {
  if (packageDropTargetId.value === packageId) packageDropTargetId.value = null
}

async function dropIntoPackage(packageId: string, event: DragEvent): Promise<void> {
  const downloadId = draggedDownloadId(event)
  endPackageDrag()
  if (!downloadId || !packageId) return
  const item = items.value.find((candidate) => candidate.id === downloadId)
  if (!item || item.packageId === packageId) return
  await assignPackage(item, packageId)
  await refreshPackages()
}

async function dropOutsidePackage(event: DragEvent): Promise<void> {
  const downloadId = draggedDownloadId(event)
  endPackageDrag()
  if (!downloadId) return
  const item = items.value.find((candidate) => candidate.id === downloadId)
  if (!item?.packageId) return
  await assignPackage(item, '')
  await refreshPackages()
}

function packageColor(packageId: string | undefined): string {
  if (!packageId) return '#9ca3af'
  return packages.value.find((pkg) => pkg.id === packageId)?.color ?? '#9ca3af'
}

function upsertById(id: string, patch: Partial<DownloadItem>): void {
  const idx = itemIndexById.value[id] ?? -1
  if (idx === -1) {
    void hydrate()
    return
  }
  patchItemAt(idx, patch)
}

function patchItemAt(idx: number, patch: Partial<DownloadItem>): DownloadItem | null {
  const item = items.value[idx]
  if (!item) {
    return null
  }
  Object.assign(item, patch)
  return item
}

// Vários eventos de progresso chegam no mesmo frame (um por download ativo).
// Aplicar cada um na hora re-renderizava a lista N vezes por segundo. Junta
// num único frame e aplica uma vez.
const pendingItemPatches = new Map<string, Partial<DownloadItem>>()
let itemPatchFrame = 0
function scheduleItemPatch(id: string, patch: Partial<DownloadItem>): void {
  const previous = pendingItemPatches.get(id)
  pendingItemPatches.set(id, previous ? { ...previous, ...patch } : patch)
  if (itemPatchFrame !== 0) return
  itemPatchFrame = requestAnimationFrame(() => {
    itemPatchFrame = 0
    for (const [patchId, pending] of pendingItemPatches) {
      const index = itemIndexById.value[patchId] ?? -1
      if (index >= 0) patchItemAt(index, pending)
    }
    pendingItemPatches.clear()
  })
}

function rebuildItemIndex(): void {
  itemIndexById.value = Object.fromEntries(items.value.map((item, index) => [item.id, index]))
}

// Scroll com throttle via requestAnimationFrame: o evento dispara dezenas de vezes
// por segundo; atualizar a fatia visível a cada frame (máx ~60/s) deixa a rolagem
// bem mais leve com muitos downloads.
let scrollRafPending = false
function onListScroll(): void {
  if (scrollRafPending) return
  scrollRafPending = true
  requestAnimationFrame(() => {
    scrollRafPending = false
    listScrollTop.value = itemsContainerRef.value?.scrollTop ?? 0
  })
}

// ── Actions ────────────────────────────────────────────────
async function cancel(id: string): Promise<void> {
  if (isTorrentItemId(id)) {
    await window.api.torrents.remove(torrentRawId(id), false).catch(() => null)
    await hydrateTorrents()
    return
  }
  await window.api.downloads.cancel(id).catch(() => null)
  await hydrate()
}

async function pause(id: string): Promise<void> {
  if (isTorrentItemId(id)) {
    await window.api.torrents.pause(torrentRawId(id)).catch(() => null)
    await hydrateTorrents()
    return
  }
  await window.api.downloads.pause(id).catch(() => null)
  await hydrate()
}

async function resume(id: string): Promise<void> {
  if (isTorrentItemId(id)) {
    await window.api.torrents.resume(torrentRawId(id)).catch(() => null)
    await hydrateTorrents()
    return
  }
  await window.api.downloads.resume(id).catch(() => null)
  await hydrate()
}

async function pausePackage(packageId: string): Promise<void> {
  const members = packageMembers.value.get(packageId) ?? []
  await Promise.all(
    members
      .filter((member) => actionsFor(member).canPause)
      .map((member) => window.api.downloads.pause(member.id).catch(() => null)),
  )
  await hydrate()
}

async function resumePackage(packageId: string): Promise<void> {
  const members = packageMembers.value.get(packageId) ?? []
  await Promise.all(
    members
      .filter((member) => actionsFor(member).canResume)
      .map((member) => window.api.downloads.resume(member.id).catch(() => null)),
  )
  await hydrate()
}

async function cancelPackage(packageId: string): Promise<void> {
  const members = packageMembers.value.get(packageId) ?? []
  await Promise.all(
    members
      .filter((member) => actionsFor(member).canCancel)
      .map((member) => window.api.downloads.cancel(member.id).catch(() => null)),
  )
  await hydrate()
}

async function retry(id: string): Promise<void> {
  if (isTorrentItemId(id)) {
    // Não existe "retry" pra torrent (não é uma tentativa de host que falhou);
    // o botão equivalente vira um recheck (reconferir dados já no disco).
    await window.api.torrents.recheck(torrentRawId(id)).catch(() => null)
    await hydrateTorrents()
    return
  }
  await window.api.downloads.retry(id).catch(() => null)
  await hydrate()
}

// ── Tor ao atingir o limite (por download) ─────────────────────
const torEngaging = ref<Set<string>>(new Set())
const autoTorAttempted = new Set<string>()
const torBootstrapPercent = ref(0)
let torBootstrapTimer: ReturnType<typeof setInterval> | null = null

function startTorBootstrapPolling(): void {
  if (torBootstrapTimer) return
  torBootstrapTimer = setInterval(async () => {
    torBootstrapPercent.value = await window.api.tor.bootstrapProgress().catch(() => 0)
    if (torBootstrapPercent.value >= 100 && torBootstrapTimer) {
      clearInterval(torBootstrapTimer)
      torBootstrapTimer = null
    }
  }, 700)
}

// Mostra o aviso/CTA do Tor quando o download bateu no limite do servidor.
function showTorLimitHint(item: DownloadItem): boolean {
  return item.status === DownloadStatusEnum.RateLimited || isWaitingRetryNow(item)
}

function setItemAutoTor(id: string, enabled: boolean): void {
  const item = items.value.find((entry) => entry.id === id)
  if (item) item.autoTorOnLimit = enabled
}

// Liga o Tor para este download e segue baixando: marca a flag, conecta o Tor
// (global) e retenta. O backend então rotaciona o circuito a cada limite até
// concluir.
async function engageTorForDownload(item: DownloadItem): Promise<void> {
  if (torEngaging.value.has(item.id)) return
  torEngaging.value = new Set(torEngaging.value).add(item.id)
  startTorBootstrapPolling()
  try {
    await window.api.downloads.setAutoTor(item.id, true).catch(() => null)
    setItemAutoTor(item.id, true)
    // Inicia o daemon Tor apenas para roteamento isolado — NÃO altera o proxy global.
    await window.api.tor.ensureRunning()
    await window.api.downloads.retry(item.id).catch(() => null)
    await hydrate()
  } catch (error) {
    const item2 = items.value.find((entry) => entry.id === item.id)
    if (item2) {
      item2.error = error instanceof Error ? error.message : 'Falha ao conectar ao Tor'
    }
  } finally {
    const next = new Set(torEngaging.value)
    next.delete(item.id)
    torEngaging.value = next
  }
}

async function disableAutoTor(item: DownloadItem): Promise<void> {
  await window.api.downloads.setAutoTor(item.id, false).catch(() => null)
  setItemAutoTor(item.id, false)
}

// Para downloads que o usuário JÁ marcou p/ usar Tor: garante que o daemon Tor
// esteja rodando, SEM forçar retry (o backend troca pro Tor sozinho depois de
// esgotar as tentativas normais — retry reiniciaria o contador de tentativas).
async function ensureTorDaemonForDownload(item: DownloadItem): Promise<void> {
  if (torEngaging.value.has(item.id)) return
  torEngaging.value = new Set(torEngaging.value).add(item.id)
  startTorBootstrapPolling()
  try {
    await window.api.tor.ensureRunning()
  } catch (error) {
    const item2 = items.value.find((entry) => entry.id === item.id)
    if (item2) {
      item2.error = error instanceof Error ? error.message : 'Falha ao conectar ao Tor'
    }
  } finally {
    const next = new Set(torEngaging.value)
    next.delete(item.id)
    torEngaging.value = next
  }
}

// Auto: SOMENTE para downloads que o usuário marcou p/ usar Tor (autoTorOnLimit).
// Garante o daemon rodando quando eles batem no limite; downloads NÃO marcados
// nunca usam Tor automaticamente.
function maybeAutoEngageTor(): void {
  for (const item of items.value) {
    if (
      item.autoTorOnLimit &&
      showTorLimitHint(item) &&
      !torEngaging.value.has(item.id) &&
      !autoTorAttempted.has(item.id)
    ) {
      autoTorAttempted.add(item.id)
      void ensureTorDaemonForDownload(item)
    }
  }
}

function itemMayNeedArchivePassword(item: DownloadItem): boolean {
  if (isArchiveFilename(item.title)) return true
  return (item.children ?? []).some((child) => isArchiveFilename(child.filename))
}

async function saveArchivePasswordFor(id: string): Promise<void> {
  const password = (archivePasswordDrafts.value[id] ?? '').trim()
  if (!password) {
    archivePasswordFeedback.value = { ...archivePasswordFeedback.value, [id]: 'Informe uma senha antes de salvar.' }
    return
  }
  await window.api.archivePasswords.import([password])
  archivePasswordFeedback.value = { ...archivePasswordFeedback.value, [id]: 'Senha salva e será testada na extração automática.' }
}

async function force(id: string): Promise<void> {
  await window.api.downloads.force(id).catch(() => null)
  await hydrate()
}

async function restart(id: string): Promise<void> {
  // Zera o progresso NA HORA (otimista): "reiniciar do zero" apaga o arquivo e
  // reseta os bytes no backend, mas o valor antigo (~100%) ficava exibido até o
  // primeiro evento de progresso real chegar, porque tanto o handler de WS quanto
  // o merge do hydrate() nunca deixam o percent/bytes CAIR enquanto o status
  // segue "downloading" (proteção anti-flicker). Resetar aqui evita essa janela.
  const idx = itemIndexById.value[id] ?? -1
  if (idx >= 0) {
    const current = items.value[idx]
    patchItemAt(idx, {
      percent: 0,
      speedBps: 0,
      etaSec: 0,
      status: DownloadStatusEnum.Pending,
      children: current.children?.map((child) => ({
        ...child,
        bytesDownloaded: 0,
        speedBps: 0,
        etaSec: 0,
        status: DownloadStatusEnum.Pending,
      })),
    })
  }
  await window.api.downloads.restart(id).catch(() => null)
  await hydrate()
}

async function remove(id: string): Promise<void> {
  if (isTorrentItemId(id)) {
    await window.api.torrents.remove(torrentRawId(id), false).catch(() => null)
    await hydrateTorrents()
    return
  }
  await window.api.downloads.remove(id).catch(() => null)
  await hydrate()
}

async function removeWithFiles(id: string): Promise<void> {
  const ok = await askConfirm({
    title: t('confirmRemoveWithFilesTitle'),
    body: t('confirmRemoveWithFilesBody'),
    confirmLabel: t('confirmRemove'),
  })
  if (!ok) return
  if (isTorrentItemId(id)) {
    await window.api.torrents.remove(torrentRawId(id), true).catch(() => null)
    await hydrateTorrents()
    return
  }
  await window.api.downloads.removeWithFiles(id).catch(() => null)
  await hydrate()
}

function askConfirm(options: {
  title: string
  body: string
  confirmLabel: string
}): Promise<boolean> {
  return new Promise((resolve) => {
    confirmDialog.value = {
      visible: true,
      title: options.title,
      body: options.body,
      confirmLabel: options.confirmLabel,
      resolve,
    }
    void nextTick(() => focusFirstDialogElement(confirmDialogRef.value))
  })
}

function closeConfirmDialog(ok: boolean): void {
  const resolve = confirmDialog.value.resolve
  confirmDialog.value = {
    visible: false,
    title: '',
    body: '',
    confirmLabel: '',
    resolve: null,
  }
  resolve?.(ok)
}

function onConfirmDialogKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    closeConfirmDialog(false)
    return
  }
  trapDialogTab(event, confirmDialogRef.value)
}

async function clearFinished(): Promise<void> {
  await window.api.downloads.clearFinished().catch(() => null)
  // Remoção otimista dos concluídos: somem na hora e não "piscam de volta" caso um
  // hydrate periódico já em voo devolva a lista antiga por um instante. O hydrate
  // seguinte reconcilia o restante (falhas sem progresso retomável).
  for (let i = items.value.length - 1; i >= 0; i--) {
    if (items.value[i].status === DownloadStatusEnum.Complete) {
      items.value.splice(i, 1)
    }
  }
  rebuildItemIndex()
  await hydrate()
}

async function togglePin(id: string): Promise<void> {
  const idx = itemIndexById.value[id] ?? -1
  if (idx >= 0) {
    // Optimistic update
    patchItemAt(idx, { pinned: !items.value[idx].pinned })
  }
  await window.api.downloads.togglePin(id).catch(() => null)
}

async function runContextAction(action: 'pause' | 'resume' | 'restart' | 'force' | 'retry' | 'cancel' | 'remove' | 'removeWithFiles'): Promise<void> {
  const targets = [...contextSelection.value]
  closeContextMenu()
  for (const item of targets) {
    if (action === 'pause' && actionsFor(item).canPause) await pause(item.id)
    if (action === 'resume' && actionsFor(item).canResume) await resume(item.id)
    if (action === 'restart' && actionsFor(item).canRestart) await restart(item.id)
    if (action === 'force' && actionsFor(item).canForce) await force(item.id)
    if (action === 'retry' && actionsFor(item).canRetry) await retry(item.id)
    if (action === 'cancel' && actionsFor(item).canCancel) await cancel(item.id)
    if (action === 'remove' && actionsFor(item).canRemove) await remove(item.id)
    if (action === 'removeWithFiles' && actionsFor(item).canRemoveWithFiles) await removeWithFiles(item.id)
  }
  await hydrate()
}

async function toggleContextPin(): Promise<void> {
  const item = contextMenuItem.value
  closeContextMenu()
  if (item) await togglePin(item.id)
}

async function toggleContextTorRequired(): Promise<void> {
  const item = contextMenuItem.value
  closeContextMenu()
  if (!item) return
  const next = !item.torRequired
  await window.api.downloads.setTorRequired(item.id, next).catch(() => null)
  item.torRequired = next
}

async function toggleContextAutoTor(): Promise<void> {
  const item = contextMenuItem.value
  closeContextMenu()
  if (!item) return
  if (item.autoTorOnLimit) {
    await disableAutoTor(item)
  } else {
    // Pré-ativa para este download. Se já estiver no limite, engata o Tor agora;
    // caso contrário, aguarda o limite acontecer (auto-watcher cuida disso).
    await window.api.downloads.setAutoTor(item.id, true).catch(() => null)
    setItemAutoTor(item.id, true)
    if (showTorLimitHint(item)) {
      void engageTorForDownload(item)
    }
  }
}

function openContextCaptcha(): void {
  const item = contextMenuItem.value
  closeContextMenu()
  if (item) openCaptcha(item.id)
}

async function extractContextArchive(): Promise<void> {
  const path = contextMenuItem.value?.outputPath
  closeContextMenu()
  if (path) await extract(path)
}

async function showContextUrl(): Promise<void> {
  const url = contextMenuItem.value?.url
  closeContextMenu()
  if (!url) return
  try {
    // Pelo processo principal: o monitor de clipboard ignora o que o próprio app copia.
    if (!(await window.api.clipboard.writeText(url))) throw new Error('clipboard')
  } catch {
    // Fallback: dialog acessível com a URL (sem window.alert).
    await askConfirm({
      title: t('copyUrl'),
      body: url,
      confirmLabel: t('close'),
    })
  }
}

async function copyContextUrls(): Promise<void> {
  const targets = [...contextSelection.value]
  closeContextMenu()
  if (targets.length === 1) {
    await copyUrl(targets[0])
    return
  }
  const payload = targets.map((item) => item.url).join('\n')
  if (payload) await window.api.clipboard.writeText(payload).catch(() => null)
}

async function copyContextNames(): Promise<void> {
  const payload = contextSelection.value.map((item) => item.title || item.url).join('\n')
  closeContextMenu()
  if (payload) await window.api.clipboard.writeText(payload).catch(() => null)
}

async function setContextPriority(priority: number): Promise<void> {
  const targets = [...contextSelection.value]
  closeContextMenu()
  for (const item of targets) {
    await window.api.downloads.setPriority(item.id, priority).catch(() => null)
    const idx = itemIndexById.value[item.id] ?? -1
    if (idx >= 0) patchItemAt(idx, { priority })
  }
  await hydrate()
}

async function moveContextDownload(): Promise<void> {
  const item = contextMenuItem.value
  closeContextMenu()
  if (!item) return
  const dir = await window.api.settings.chooseDirectory().catch(() => null)
  if (!dir) return
  try {
    await window.api.downloads.move(item.id, dir)
  } catch (error) {
    await window.api.system
      .notify('Falha ao mover', (error as Error).message)
      .catch(() => null)
  }
  await hydrate()
}

function setContextSpeedLimit(): void {
  const targets = [...contextSelection.value]
  if (targets.length === 0) return
  // Valor atual (do primeiro alvo) pré-preenchido, escolhendo a unidade mais legível.
  const currentKib = targets[0].speedLimitKib ?? 0
  const useMb = currentKib === 0 || currentKib % 1024 === 0
  speedLimitModal.value = {
    visible: true,
    targetIds: targets.map((item) => item.id),
    amount: currentKib === 0 ? 0 : useMb ? currentKib / 1024 : currentKib,
    unit: useMb ? 'mb' : 'kb',
    title: targets.length > 1 ? `${targets.length} downloads selecionados` : targets[0].title || 'Download',
    parallelParts: targets[0].parallelParts ?? 1,
  }
  closeContextMenu()
}

// Presets rápidos em MB/s (0 = sem limite). Aplicam imediatamente.
function applySpeedLimitPreset(mb: number): void {
  speedLimitModal.value.amount = mb
  speedLimitModal.value.unit = 'mb'
  void applySpeedLimit()
}

function closeSpeedLimitModal(): void {
  speedLimitModal.value.visible = false
}

async function applySpeedLimit(): Promise<void> {
  const { targetIds, amount, unit } = speedLimitModal.value
  const kib = Math.max(0, Math.round((Number(amount) || 0) * (unit === 'mb' ? 1024 : 1)))
  speedLimitModal.value.visible = false
  for (const id of targetIds) {
    await window.api.downloads.setSpeedLimit(id, kib).catch(() => null)
  }
  await hydrate()
}

// Diferente do limite de velocidade (aplica ao vivo), mudar as partes
// paralelas reinicia a tentativa atual no backend pra valer — se o download
// estiver baixando, ele pausa/retoma sozinho, preservando os bytes já
// escritos (ver comentário em update_download_parallel_parts no backend).
async function applyParallelParts(): Promise<void> {
  const { targetIds, parallelParts } = speedLimitModal.value
  const parts = Math.max(1, Math.round(Number(parallelParts) || 1))
  for (const id of targetIds) {
    await window.api.downloads.setParallelParts(id, parts).catch(() => null)
  }
  await hydrate()
}

function chooseOutputDir(): void {
  window.api.settings.chooseDirectory().then((dir) => {
    if (dir) {
      window.api.settings.load().then((settings) => {
        window.api.settings.save({ ...settings, outputDir: dir }).catch(() => null)
      }).catch(() => null)
    }
  }).catch(() => null)
}

async function copyUrl(item: DownloadItem): Promise<void> {
  const folderUrls = (item.children ?? [])
    .map((child: DownloadChild) => child.sourceUrl?.trim() ?? '')
    .filter((url) => url.length > 0)

  const payload = item.isFolder && folderUrls.length > 0
    ? folderUrls.join('\n')
    : item.url

  await window.api.clipboard.writeText(payload).catch(() => null)
}

async function extract(filePath: string): Promise<void> {
  try {
    const extractedPath = await window.api.archive.extract(filePath)
    await window.api.system.notify('Extração concluída', extractedPath).catch(() => null)
    await window.api.openPath(extractedPath).catch(() => null)
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error)
    await window.api.system.notify('Falha na extração', message).catch(() => null)
  }
}

function toggleFolder(id: string): void {
  expandedFolders.value = {
    ...expandedFolders.value,
    [id]: !expandedFolders.value[id]
  }
}

function toggleDetailsFromCard(item: DownloadItem, event: MouseEvent): void {
  const target = event.target as HTMLElement | null
  if (target?.closest('button,input,select,a,label,.download-detail-panel,.folder-children,.captcha-row')) {
    return
  }
  // Sem checkbox (item 6): o clique na linha É a seleção, igual explorador de
  // arquivos — Ctrl/Cmd soma à seleção, Shift seleciona o intervalo, clique
  // simples troca a seleção pra só este item. Além disso, clique simples
  // continua abrindo/fechando os detalhes (não é um toggle de seleção: clicar
  // duas vezes no mesmo item mantido selecionado só fecha/abre os detalhes).
  selectDownload(item, event)
  if (!event.metaKey && !event.ctrlKey && !event.shiftKey) {
    toggleDetails(item)
  }
}

function toggleDetails(item: DownloadItem): void {
  expandedDetails.value = {
    ...expandedDetails.value,
    [item.id]: !expandedDetails.value[item.id],
  }
  if (expandedDetails.value[item.id]) {
    detailTabs.value = {
      ...detailTabs.value,
      [item.id]: detailTabs.value[item.id] ?? defaultDetailTab(item),
    }
    void loadDetailData(item)
  }
}

function isDetailExpanded(id: string): boolean {
  return !!expandedDetails.value[id]
}

function defaultDetailTab(item: DownloadItem): DetailTabId {
  return item.isFolder && (item.children?.length ?? 0) > 0 ? 'files' : 'general'
}

function activeDetailTab(id: string): DetailTabId {
  return detailTabs.value[id] ?? 'general'
}

// Estimativa de upload total/razão de compartilhamento (o backend hoje só
// manda uploadBps instantâneo, não um total acumulado de sessão) — dá uma
// leitura plausível pro painel de detalhes sem precisar de um contador
// persistente novo no backend ainda.
function torrentUploadedBytes(item: DownloadItem): number {
  const elapsedSec = Math.max(0, (Date.now() - (item.startedAt ?? item.addedAt)) / 1000)
  return Math.round((item.uploadBps ?? 0) * elapsedSec * 0.5)
}
function torrentShareRatio(item: DownloadItem): string {
  const downloaded = (item.percent / 100) * item.size
  if (downloaded <= 0) return '0.00'
  return (torrentUploadedBytes(item) / downloaded).toFixed(2)
}

// "Partes" existe pra qualquer download com granularidade visível: arquivos
// de uma pasta/torrent (children) OU conexões paralelas de um arquivo único
// (parallelParts>1, via partProgress) — mapa de peças estilo cliente
// BitTorrent (uTorrent/qBittorrent), não só a lista com nome+progresso que
// "Arquivos" já mostra.
function hasPartsView(item: DownloadItem): boolean {
  return (item.children?.length ?? 0) > 0 || (item.parallelParts ?? 1) > 1
}

function detailTabOptions(item: DownloadItem): Array<{ id: DetailTabId; label: string }> {
  const tabs: Array<{ id: DetailTabId; label: string }> = []
  if (item.isFolder && (item.children?.length ?? 0) > 0) {
    tabs.push({ id: 'files', label: 'Arquivos' })
  }
  tabs.push({ id: 'general', label: 'Geral' })
  if (hasPartsView(item)) tabs.push({ id: 'parts', label: 'Partes' })
  tabs.push({ id: 'logs', label: 'Logs' })
  if (item.moduleId === 'torrent') tabs.push({ id: 'peers', label: 'Peers' })
  tabs.push({ id: 'history', label: 'Histórico' })
  return tabs
}

// Peça i do mapa visual: status + % pra cor/tooltip. Prioriza children (cada
// arquivo é uma peça); sem children mas com múltiplas conexões, cada
// conexão de partProgress vira uma peça.
interface PartCell {
  key: string
  label: string
  percent: number
  status: DownloadStatusEnum
}
function partsFor(item: DownloadItem): PartCell[] {
  if (item.children?.length) {
    return item.children.map((child, i) => {
      const pct = child.size > 0 ? Math.round(((child.bytesDownloaded ?? 0) / child.size) * 100) : 0
      return {
        key: child.path ?? child.sourceUrl ?? `${child.filename}:${i}`,
        label: child.filename,
        percent: pct,
        status: child.status ?? DownloadStatusEnum.Pending,
      }
    })
  }
  const parts = partProgress.value[item.id]
  if (parts) {
    return Object.entries(parts).map(([index, p]) => {
      const pct = p.total > 0 ? Math.round((p.bytes / p.total) * 100) : 0
      return {
        key: `part-${index}`,
        label: `Conexão ${Number(index) + 1}`,
        percent: pct,
        status: pct >= 100 ? DownloadStatusEnum.Complete : DownloadStatusEnum.Downloading,
      }
    })
  }
  return []
}
function partCellClass(part: PartCell): string {
  if (part.status === DownloadStatusEnum.Complete || part.percent >= 100) return 'part-cell-complete'
  if (part.percent > 0) return 'part-cell-downloading'
  return 'part-cell-pending'
}

function setDetailTab(item: DownloadItem, tab: DetailTabId): void {
  detailTabs.value = { ...detailTabs.value, [item.id]: tab }
  void loadDetailData(item)
}

async function loadDetailData(item: DownloadItem): Promise<void> {
  const tab = activeDetailTab(item.id)
  if (tab === 'logs' && !detailLogs.value[item.id]) {
    const log = await window.api.logs.tail(500).catch(() => ({ path: '', lines: [] }))
    const needles = [item.id, item.title, item.url].filter(Boolean).map((value) => value.toLowerCase())
    detailLogs.value = {
      ...detailLogs.value,
      [item.id]: log.lines.filter((line) => needles.some((needle) => line.toLowerCase().includes(needle))).slice(-80),
    }
  }
  if (tab === 'history' && !detailEvents.value[item.id] && item.moduleId !== 'torrent') {
    const events = await window.api.downloads.events(item.id).catch(() => [])
    detailEvents.value = { ...detailEvents.value, [item.id]: events }
  }
  if (tab === 'peers' && item.moduleId === 'torrent') {
    const peers = await window.api.torrents.peers(torrentRawId(item.id)).catch(() => [])
    detailPeers.value = { ...detailPeers.value, [item.id]: peers }
  }
}

function effectiveSpeedValue(item: DownloadItem): number {
  return effectiveSpeed(item, nowTick.value)
}

function effectiveEtaValue(item: DownloadItem): number {
  return effectiveEta(item, nowTick.value)
}

type YouTubeStageState = 'done' | 'current' | 'pending'

function showYouTubeStages(item: DownloadItem): boolean {
  // Só durante o download/junção — em concluídos polui a linha e empurra o layout.
  return item.moduleId === 'youtube'
    && (item.status === DownloadStatusEnum.Downloading
      || item.status === DownloadStatusEnum.Verifying)
}

function youtubeStages(item: DownloadItem): Array<{ label: string; state: YouTubeStageState; icon: string }> {
  const current = (stageLabels.value[item.id] ?? '').toLowerCase()
  const isComplete = item.status === DownloadStatusEnum.Complete
  const isMerging = current.includes('mescl') || item.status === DownloadStatusEnum.Verifying
  const isAudio = current.includes('áudio') || current.includes('audio')

  const stateFor = (index: number): YouTubeStageState => {
    if (isComplete) return 'done'
    if (isMerging) return index < 2 ? 'done' : 'current'
    if (isAudio) return index === 0 ? 'done' : index === 1 ? 'current' : 'pending'
    return index === 0 ? 'current' : 'pending'
  }

  return ['Baixando vídeo', 'Baixando áudio', 'Mesclando'].map((label, index) => {
    const state = stateFor(index)
    return {
      label,
      state,
      icon: state === 'done'
        ? 'pi pi-check'
        : state === 'current'
          ? 'pi pi-spin pi-spinner'
          : 'pi pi-circle',
    }
  })
}

// Etapa atual pro selo de status, no lugar da faixa separada de baixando
// vídeo/áudio/mesclando que ficava embaixo do nome (ocupava espaço à toa
// e duplicava a mesma informação que já cabe no selo).
function youtubeCurrentStageLabel(item: DownloadItem): string {
  const current = youtubeStages(item).find((stage) => stage.state === 'current')
  return current?.label ?? statusTextValue(item)
}

function isWaitingRetryNow(item: DownloadItem): boolean {
  return isWaitingRetry(item, nowTick.value)
}

// retryAt também é usado pelo scheduler para decidir *quando testar de novo*.
// Não o exibimos como se fosse tempo do servidor sem uma duração que o host
// tenha informado explicitamente.
function hasServerReportedWait(item: DownloadItem): boolean {
  return item.errorKind === 'rate_limit_server'
}

function statusTextValue(item: DownloadItem): string {
  if (item.status === DownloadStatusEnum.Downloading && stageLabels.value[item.id]) {
    return stageLabels.value[item.id]
  }
  // "Lendo": o motor está lendo o arquivo do disco (junção das partes), não baixando nem checando hash.
  if (item.status === DownloadStatusEnum.Verifying && !item.expectedHash) {
    return t('statusReading')
  }
  return t(statusTextKey(item, nowTick.value) as Parameters<typeof t>[0])
}

function errorKindLabel(item: DownloadItem): string {
  const key = errorKindI18nKey(resolveErrorKind(item))
  return key ? t(key as Parameters<typeof t>[0]) : ''
}

function sameYouTubeSelection(left: string, right: string): boolean {
  const leftFormat = youtubeFragmentValue(left, 'ytdlp_format')
  return leftFormat.length > 0 && leftFormat === youtubeFragmentValue(right, 'ytdlp_format')
}

function youtubeFragmentValue(url: string, key: string): string {
  const fragment = url.split('#')[1] ?? ''
  return new URLSearchParams(fragment).get(key) ?? ''
}

function actionsFor(item: DownloadItem): Record<string, boolean> {
  return getDownloadActions(item)
}

function openCaptcha(id: string): void {
  activeCaptchaId.value = id
  const item = items.value.find((entry) => entry.id === id)
  // Send.now usa uma janela persistente própria para a confirmação do host.
  // Forçar aqui apenas inicia uma nova tentativa explícita; se o host ainda
  // bloquear, a mesma janela reaparece. Não passa token nem automatiza captcha.
  if (item?.moduleId === 'sendnow' && item.captchaType === 'manual') {
    void window.api.downloads.force(id).catch(() => null)
    return
  }
  if (item) {
    void openCaptchaWindow(item)
  }
}

function closeCaptchaModal(): void {
  activeCaptchaId.value = null
}

function onCaptchaDialogKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    closeCaptchaModal()
    return
  }

  trapDialogTab(event, captchaModalRef.value)
}

function reopenCaptchaWindow(): void {
  if (!activeCaptchaItem.value) {
    return
  }
  void openCaptchaWindow(activeCaptchaItem.value)
}

function isExpanded(id: string): boolean {
  return !!expandedFolders.value[id]
}

// Chave de memoização da linha (v-memo): o Vue só re-renderiza o card quando
// algum destes valores muda. `nowTick` só entra quando a linha PRECISA de relógio
// (countdown de rate-limit/retry ou "conectando"), evitando re-render de todas
// as linhas a cada segundo.
function rowMemoKey(item: DownloadItem): unknown[] {
  return [
    rowLayoutVersion,
    item.status,
    item.percent,
    item.size,
    item.speedBps,
    item.etaSec,
    item.error,
    item.errorKind,
    item.pinned,
    item.title,
    item.retryAt,
    item.retryCount,
    item.maxRetries,
    item.autoTorOnLimit,
    item.outputPath,
    item.thumbnailUrl,
    item.thumbnailData,
    item.channelName,
    item.packageId,
    item.completedAt,
    item.addedAt,
    item.networkRoute?.mode,
    item.networkRoute?.exitIp,
    item.networkRoute?.exitCountryCode,
    item.networkRoute?.circuitChanges,
    item.parallelParts,
    item.speedLimitKib,
    item.children?.length ?? 0,
    modulesById.value[item.moduleId]?.name ?? item.moduleId,
    selectedDownloadIds.value.has(item.id),
    flashingIds.value.has(item.id),
    isExpanded(item.id),
    isDetailExpanded(item.id),
    dragArmedId.value === item.id,
    singleConnectionDownloads.value.has(item.id),
    captchaSolvedIds.value.has(item.id),
    stageLabels.value[item.id],
    detailTabs.value[item.id],
    detailEvents.value[item.id]?.length ?? 0,
    detailLogs.value[item.id]?.length ?? 0,
    uiDensity.value,
    visibleColumns.value.join(','),
    itemNeedsCountdown(item, nowTick.value) ? nowTick.value : 0,
  ]
}

function openFolder(filePath: string): void {
  window.api.showInFolder(filePath)
}

function childNodes(children?: DownloadChild[]): DerivedChildNode[] {
  if (!children?.length) {
    return []
  }
  const cached = downloadChildNodeCache.get(children)
  if (cached) {
    return cached
  }
  const nodes = flattenChildTree(buildChildTree(children))
  downloadChildNodeCache.set(children, nodes)
  return nodes
}

function isExtractableArchive(filePath: string): boolean {
  const lower = filePath.toLowerCase()
  return (
    lower.endsWith('.zip') ||
    lower.endsWith('.rar') ||
    lower.endsWith('.7z') ||
    lower.endsWith('.tar') ||
    lower.endsWith('.tar.gz') ||
    lower.endsWith('.tgz') ||
    lower.endsWith('.tar.bz2') ||
    lower.endsWith('.tbz2') ||
    lower.endsWith('.tar.xz') ||
    lower.endsWith('.txz') ||
    lower.endsWith('.tar.zst')
  )
}

// ── Display helpers ────────────────────────────────────────
function moduleLabel(moduleId: string): string {
  if (moduleId.toLowerCase() === 'direct http') return 'Download direto'
  return modulesById.value[moduleId]?.name ?? moduleId
}

function getIcon(moduleId: string): ReturnType<typeof getProviderIcon> {
  return getProviderIcon(moduleId)
}

function getProgressColor(item: DownloadItem): string {
  if (item.status === 'error' || item.status === 'corrupted') return '#ef4444'
  if (item.status === 'disk_full') return '#ef4444'
  if (item.status === 'verifying') return 'linear-gradient(90deg, #38bdf8, #60a5fa)'
  if (item.status === 'complete') return 'linear-gradient(90deg, #22c55e, #4ade80)'
  if (item.status === 'cancelled') return '#666'
  if (item.status === 'paused') return 'linear-gradient(90deg, #94a3b8, #cbd5e1)'
  if (item.status === 'rate_limited') return 'linear-gradient(90deg, #f59e0b, #fbbf24)'
  if (item.status === 'waiting_captcha') return 'linear-gradient(90deg, #a855f7, #c084fc)'
  if (isWaitingRetryNow(item)) return 'linear-gradient(90deg, #f59e0b, #fbbf24)'
  // Use provider color for active downloads
  const color = modulesById.value[item.moduleId]?.color ?? getProviderColor(item.moduleId)
  return `linear-gradient(90deg, ${color}, ${color}cc)`
}

function childPercent(child: Pick<DownloadChild, 'size' | 'bytesDownloaded'>): number {
  if (!child.size || child.size <= 0) return 0
  const bytes = child.bytesDownloaded ?? 0
  return Math.max(0, Math.min(100, Math.floor((bytes / child.size) * 100)))
}

async function openCaptchaWindow(item: DownloadItem): Promise<void> {
  if (captchaWindowBusy.value) {
    return
  }

  captchaWindowBusy.value = true
  try {
    const token = await window.api.captcha.openWindow({
      provider: item.moduleId,
      pageUrl: item.captchaPageUrl ?? item.url,
      sourceUrl: item.url,
    }).catch(() => null)

    if (!token) {
      return
    }

    if (token === BROWSER_SESSION_READY_TOKEN && item.moduleId === 'katfile') {
      await window.api.downloads.force(item.id).catch(() => null)
    } else {
      await window.api.captcha.submit(item.id, token).catch(() => null)
    }
    captchaSolvedIds.value = new Set([...captchaSolvedIds.value, item.id])
    if (activeCaptchaId.value === item.id) {
      activeCaptchaId.value = null
    }
  } finally {
    captchaWindowBusy.value = false
  }
}

async function maybeResolveCaptcha(item: DownloadItem): Promise<void> {
  if (item.status !== DownloadStatusEnum.WaitingCaptcha || !item.captchaSitekey || captchaAttemptedIds.has(item.id)) {
    return
  }

  captchaAttemptedIds.add(item.id)

  // Turnstile: tenta primeiro o solver local universal (gratuito, 4 engines
  // auto-atualizáveis), antes do NopeCha (serviço pago) e da janela manual.
  if (item.captchaType === 'turnstile') {
    const localToken = await window.api.turnstile
      .solve({ sitekey: item.captchaSitekey, pageurl: item.captchaPageUrl ?? item.url })
      .then((res) => res?.token ?? null)
      .catch(() => null)
    if (localToken) {
      await window.api.captcha.submit(item.id, localToken).catch(() => null)
      captchaSolvedIds.value = new Set([...captchaSolvedIds.value, item.id])
      return
    }
  }

  const token = await window.api.captcha.nopechaSolve({
    type: item.captchaType ?? 'recaptcha2',
    sitekey: item.captchaSitekey,
    pageurl: item.captchaPageUrl ?? item.url,
  }).catch(() => null)

  if (token) {
    await window.api.captcha.submit(item.id, token).catch(() => null)
    captchaSolvedIds.value = new Set([...captchaSolvedIds.value, item.id])
    return
  }

  if (!activeCaptchaId.value) {
    activeCaptchaId.value = item.id
    void openCaptchaWindow(item)
  }
}

async function maybeResolveCaptchaById(id: string): Promise<void> {
  const item = items.value.find((entry) => entry.id === id)
  if (!item) {
    return
  }
  await maybeResolveCaptcha(item)
}
</script>

<style scoped>
/* ── Container ──────────────────────────────────────────────── */
.download-list {
  --row-height: 56px;
  display: flex;
  flex-direction: column;
  flex: 1;
  width: 100%;
  min-width: 0;
  min-height: 0;
  gap: 14px;
  align-self: stretch;
  overflow: hidden;
}

.download-list-body {
  display: flex;
  flex-direction: row;
  flex: 1;
  width: 100%;
  min-width: 0;
  min-height: 0;
  gap: 0;
  overflow: hidden;
}

/* ── Cartões de resumo (dashboard) ─────────────────────────────── */
.stat-cards {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 14px;
  flex: 0 0 auto;
}

.stat-card {
  position: relative;
  isolation: isolate;
  overflow: hidden;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 16px 18px;
  border: 1px solid var(--border-color);
  border-radius: 14px;
  background: var(--bg-card);
}

.stat-card-speed > :not(.speed-card-chart) {
  position: relative;
  z-index: 1;
}

.speed-card-chart {
  position: absolute;
  z-index: 0;
  inset: 0 0 0 auto;
  width: min(72%, 330px);
  height: 100%;
  color: #22c55e;
  opacity: .72;
  pointer-events: none;
}

.speed-card-grid {
  fill: none;
  stroke: currentColor;
  stroke-width: .6;
  opacity: .12;
}

.speed-card-area {
  fill: url(#speed-card-fill);
  animation: speed-card-area-breathe 5.5s ease-in-out infinite alternate;
}

.speed-card-line {
  fill: none;
  stroke: currentColor;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.speed-card-line-back {
  stroke-width: 2.5;
  opacity: .24;
}

.speed-card-line-front {
  stroke-width: 2.1;
  stroke-dasharray: 520;
  stroke-dashoffset: 520;
  animation: speed-card-line-draw 4.8s linear infinite;
}

@keyframes speed-card-line-draw {
  0% { stroke-dashoffset: 520; opacity: .25; }
  20%, 78% { opacity: 1; }
  100% { stroke-dashoffset: -40; opacity: .25; }
}

@keyframes speed-card-area-breathe {
  from { opacity: .5; transform: translateX(-4px) scaleY(.94); transform-origin: bottom right; }
  to { opacity: 1; transform: translateX(3px) scaleY(1.04); transform-origin: bottom right; }
}

@media (prefers-reduced-motion: reduce) {
  .speed-card-area,
  .speed-card-line-front { animation: none; }
  .speed-card-line-front { stroke-dashoffset: 0; }
}

.stat-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12px;
  color: var(--text-muted);
}

.stat-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border-radius: 10px;
  font-size: 15px;
}

.stat-icon.accent {
  background: color-mix(in srgb, var(--accent-color) 14%, transparent);
  color: var(--accent-color);
}
.stat-icon.green {
  background: rgba(34, 197, 94, 0.14);
  color: #16a34a;
}
.stat-icon.purple {
  background: rgba(139, 92, 246, 0.14);
  color: #7c3aed;
}
.stat-icon.amber {
  background: rgba(245, 158, 11, 0.16);
  color: #d97706;
}

.stat-value {
  font-size: 26px;
  font-weight: 700;
  color: var(--text-primary);
  line-height: 1.1;
  font-variant-numeric: tabular-nums;
}

.stat-sub {
  font-size: 12px;
  color: var(--text-muted);
}

@media (max-width: 1100px) {
  .stat-cards {
    grid-template-columns: repeat(2, 1fr);
  }
}

/* Em janelas de notebook a área útil encolhe antes de a tabela. Mantemos os
   filtros legíveis em uma grade estável em vez de deixá-los quebrar de forma
   aleatória ao lado do contador. */
@media (max-width: 1320px) {
  .download-list {
    gap: 12px;
  }

  .list-toolbar {
    display: block;
  }

  .list-count {
    display: block;
    margin: 0 0 7px;
  }

  .toolbar-actions {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    width: 100%;
    gap: 8px;
  }

  .toolbar-btn,
  .sort-menu-wrap,
  .display-menu-wrap {
    min-width: 0;
  }

  .toolbar-btn {
    justify-content: center;
    white-space: nowrap;
    padding-inline: 9px;
  }
}

@media (max-width: 900px) {
  .stat-cards,
  .toolbar-actions {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .speed-card-chart {
    width: 58%;
  }
}

@media (max-width: 620px) {
  .stat-cards,
  .toolbar-actions {
    grid-template-columns: minmax(0, 1fr);
  }

  .stat-card {
    padding: 13px 14px;
  }
}

.download-list.density-compact {
  --row-height: 40px;
}

.download-list.density-dense {
  --row-height: 28px;
}

.package-sidebar {
  width: 220px;
  min-width: 190px;
  max-width: 260px;
  flex: 0 0 220px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding: 2px 12px 2px 0;
  border-right: 1px solid var(--border-color);
  margin-right: 12px;
  overflow-y: auto;
}

.package-tree {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.package-node {
  display: grid;
  grid-template-columns: 10px minmax(0, 1fr) auto auto;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-height: 34px;
  padding: 0 8px;
  border: 1px solid transparent;
  border-radius: 7px;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
  text-align: left;
}

.package-node:hover,
.package-node.active {
  border-color: color-mix(in srgb, var(--accent-color) 22%, transparent);
  background: color-mix(in srgb, var(--accent-color) 8%, transparent);
  color: var(--text-primary);
}

.package-node-label {
  overflow: visible;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12px;
}

.package-node-count {
  min-width: 22px;
  padding: 2px 6px;
  border-radius: 999px;
  background: var(--bg-card);
  color: var(--text-muted);
  font-size: 11px;
  text-align: center;
}

.package-color-dot,
.package-status-dot {
  width: 8px;
  height: 8px;
  border-radius: 999px;
}

.package-status-dot.ok { background: #22c55e; }
.package-status-dot.active { background: #3b82f6; }
.package-status-dot.failed { background: #ef4444; }
.package-status-dot.idle { background: #9ca3af; }

.columns-menu-wrap {
  position: relative;
}

/* ── Popover de exibição (densidade + campos + animação) ──────── */
.display-menu-wrap {
  position: relative;
}

/* Dropdown de ordenação (escolha direta do campo/ordem) */
.sort-menu-wrap {
  position: relative;
}

.sort-caret {
  font-size: 10px;
  opacity: 0.7;
  margin-left: 2px;
}

.sort-menu {
  position: absolute;
  left: 0;
  top: calc(100% + 6px);
  z-index: 30;
  min-width: 200px;
  display: flex;
  flex-direction: column;
  padding: 6px;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  background: var(--bg-card);
  box-shadow: 0 16px 32px rgba(0, 0, 0, 0.22);
}

.sort-menu-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 8px 10px;
  border: none;
  background: transparent;
  color: var(--text-primary);
  font-size: 13px;
  text-align: left;
  border-radius: 7px;
  cursor: pointer;
}

.sort-menu-item:hover {
  background: color-mix(in srgb, var(--accent-color) 12%, transparent);
}

.sort-menu-item.active {
  color: var(--accent-color);
  font-weight: 600;
}

.sort-menu-item .pi-circle {
  opacity: 0.25;
  font-size: 11px;
}

.toolbar-btn.active {
  color: var(--accent-color);
  border-color: var(--accent-color);
  background: color-mix(in srgb, var(--accent-color) 10%, transparent);
}

.display-menu {
  position: absolute;
  right: 0;
  top: calc(100% + 6px);
  z-index: 30;
  width: 240px;
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 14px;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  background: var(--bg-card);
  box-shadow: 0 16px 32px rgba(0, 0, 0, 0.22);
}

.display-menu-section {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.display-menu-label {
  font-size: 11px;
  font-weight: 600;
  text-transform: uppercase;
  letter-spacing: 0.04em;
  color: var(--text-muted);
}

.display-menu .density-toggle {
  width: 100%;
  height: 32px;
}

.display-menu .density-btn {
  flex: 1;
  width: auto;
}

.display-fields {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 4px 10px;
}

.display-field {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12.5px;
  color: var(--text-primary);
  cursor: pointer;
  user-select: none;
}

.display-field input[type='checkbox'] {
  accent-color: var(--accent-color);
  cursor: pointer;
  margin: 0;
}

.display-toggle-row {
  font-size: 13px;
}

.columns-menu {
  position: absolute;
  right: 0;
  top: calc(100% + 6px);
  z-index: 20;
  width: 190px;
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 8px;
  border: 1px solid var(--border-color);
  border-radius: 8px;
  background: var(--bg-card);
  box-shadow: 0 14px 28px rgba(0, 0, 0, 0.18);
}

.column-option {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 30px;
  padding: 0 7px;
  border-radius: 6px;
  color: var(--text-primary);
  font-size: 12px;
  cursor: grab;
}

.column-option:hover {
  background: color-mix(in srgb, var(--accent-color) 9%, transparent);
}

@media (max-width: 760px) {
  .download-list {
    flex-direction: column;
  }

  .package-sidebar {
    width: 100%;
    max-width: none;
    flex: 0 0 auto;
    flex-direction: row;
    overflow-x: auto;
    overflow-y: hidden;
    border-right: none;
    border-bottom: 1px solid var(--border-color);
    margin-right: 0;
    margin-bottom: 10px;
    padding: 0 0 8px;
  }

  .package-tree {
    flex-direction: row;
  }

  .package-node {
    min-width: 150px;
  }

  .queue-preview-panel {
    width: 100%;
    min-width: 0;
    flex: 0 0 auto;
    margin-left: 0;
    padding-left: 0;
    border-left: none;
    border-top: 1px solid var(--border-color);
    padding-top: 10px;
  }
}

/* ── Empty state ────────────────────────────────────────────── */
.empty-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  flex: 1;
  min-height: 0;
  gap: 10px;
  color: var(--text-muted);
  text-align: center;
}

.empty-icon {
  opacity: 0.4;
  margin-bottom: 8px;
}

.empty-title {
  font-size: 15px;
  font-weight: 600;
  margin: 0;
  color: var(--text-muted);
}

.empty-sub {
  font-size: 13px;
  margin: 0;
  color: var(--text-muted);
  opacity: 0.7;
}

.empty-actions {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-top: 8px;
}

.empty-primary,
.empty-secondary {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 34px;
  padding: 0 12px;
  border-radius: 7px;
  font-size: 12px;
  cursor: pointer;
}

.empty-primary {
  border: 1px solid var(--accent-color);
  background: var(--accent-color);
  color: white;
}

.empty-secondary {
  border: 1px solid var(--border-color);
  background: var(--bg-card);
  color: var(--text-primary);
}

/* ── Items list ─────────────────────────────────────────────── */
.items-container {
  display: flex;
  flex-direction: column;
  width: 100%;
  min-width: 0;
  flex: 1;
  min-height: 0;
  /* Único scroll vertical da fila — precisa de altura limitada (flex + min-height:0). */
  overflow-x: hidden;
  overflow-y: auto;
  overscroll-behavior: contain;
  gap: 10px;
  padding-right: 2px;
  position: relative;
  user-select: none;
}

.marquee-box {
  position: absolute;
  z-index: 50;
  pointer-events: none;
  border: 1px solid var(--accent-color);
  background: color-mix(in srgb, var(--accent-color) 16%, transparent);
  border-radius: 2px;
}

.list-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
  min-width: 0;
  flex: 0 0 auto;
}

.list-count {
  font-size: 12px;
  color: var(--text-muted);
}

.toolbar-actions {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.toolbar-btn {
  border: 1px solid var(--border-color);
  background: var(--bg-card);
  color: var(--text-primary);
  border-radius: 10px;
  padding: 8px 12px;
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}

.density-toggle {
  display: inline-flex;
  height: 34px;
  border: 1px solid var(--border-color);
  border-radius: 10px;
  overflow: hidden;
  background: var(--bg-card);
}

.density-btn {
  width: 34px;
  border: 0;
  border-right: 1px solid var(--border-color);
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
}

.density-btn:last-child {
  border-right: 0;
}

.density-btn.active {
  color: var(--accent-color);
  background: color-mix(in srgb, var(--accent-color) 12%, transparent);
}

.queue-preview-panel {
  position: relative;
  width: 260px;
  min-width: 220px;
  flex: 0 0 260px;
  margin-left: 12px;
  padding-left: 12px;
  border-left: 1px solid var(--border-color);
  display: flex;
  flex-direction: column;
  gap: 14px;
  overflow-y: auto;
}

.queue-panel-collapsed .queue-preview-panel {
  width: 24px;
  min-width: 24px;
  flex-basis: 24px;
  padding-left: 8px;
}

/* A tabela é o foco desta tela: filtros permanecem na barra superior e a fila
   continua funcionando, mas os dois painéis laterais não consomem largura. */
.package-sidebar,
.queue-preview-panel {
  display: none;
}

.items-container {
  padding-right: 0;
}

.queue-panel-handle {
  position: sticky;
  top: 0;
  z-index: 2;
  width: 24px;
  height: 42px;
  border: 1px solid var(--border-color);
  border-radius: 8px;
  background: var(--bg-card);
  color: var(--text-muted);
  cursor: pointer;
}

.queue-panel-section {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.queue-panel-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 12px;
}

.mini-action {
  border: 1px solid color-mix(in srgb, var(--accent-color) 35%, var(--border-color));
  border-radius: 7px;
  background: color-mix(in srgb, var(--accent-color) 10%, transparent);
  color: var(--accent-color);
  font-size: 11px;
  padding: 5px 7px;
  cursor: pointer;
}

.mini-action:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.queue-empty {
  color: var(--text-muted);
  font-size: 12px;
  padding: 8px 0;
}

.queue-mini-row {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-height: 46px;
  padding: 8px;
  border: 1px solid var(--border-color);
  border-radius: 8px;
  background: var(--bg-card);
  color: var(--text-primary);
  text-align: left;
  cursor: grab;
}

.queue-mini-row span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12px;
  font-weight: 600;
}

.queue-mini-row em {
  color: var(--text-muted);
  font-size: 11px;
  font-style: normal;
}

.queue-mini-row.limited {
  border-color: rgba(245, 158, 11, 0.35);
}

.toolbar-btn:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.items-stack {
  --download-table-actions-width: 132px;
  display: flex;
  flex-direction: column;
  gap: 0;
  width: 100%;
  min-width: 0;
  align-self: stretch;
  border: 1px solid var(--border-color);
  border-radius: 12px;
  background: var(--bg-card);
  /* overflow:hidden + flex default encolhia o bloco (min-size vira 0) e CORTAVA
     os itens do fundo sem o .items-container poder rolar. Não encolher: o pai rola. */
  flex: 0 0 auto;
  flex-shrink: 0;
  min-height: min-content;
  overflow: hidden;
}

.selection-bar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 8px 12px;
  margin-bottom: 10px;
  border-radius: 10px;
  background: var(--accent-soft, rgba(99, 102, 241, 0.1));
  border: 1px solid var(--accent, rgba(99, 102, 241, 0.35));
  flex: 0 0 auto;
}

.selection-bar-count {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-weight: 700;
  font-size: 13px;
  margin-right: 4px;
}

.selection-bar-clear {
  margin-left: auto;
}

/* Coluna real (não display:contents): evita bugs de stacking/altura entre cards. */
.items-stack-rows {
  display: flex;
  flex-direction: column;
  /* Respiro pequeno preserva leitura de tabela sem voltar ao aspecto de cards. */
  gap: 3px;
  width: 100%;
  min-width: 0;
  flex: 0 0 auto;
  min-height: min-content;
  background: color-mix(in srgb, var(--border-color) 30%, var(--bg-card));
}

/* Reordenação suave (FLIP do Vue) — habilitada só fora da virtualização. */
.items-stack-rows.reorder-animate .reorder-move {
  transition: transform 0.32s cubic-bezier(0.22, 0.61, 0.36, 1);
  z-index: 1;
}

/* ── Download card ──────────────────────────────────────────── */
.download-card {
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 10px 14px;
  min-height: var(--row-height);
  /* Visual "solto" (jDownloader/Finder): sem caixa/borda permanente — só uma
     linha fininha separando itens, e o fundo só aparece em hover/seleção.
     Fundo opaco continua aqui (não transparent) só pra texto "fantasma" da
     linha de baixo não vazar durante scroll/transição. */
  background: var(--bg-page, var(--bg-card));
  border: 1px solid transparent;
  border-bottom: 1px solid color-mix(in srgb, var(--border-color) 55%, transparent);
  border-radius: 6px;
  transition: background 0.12s ease, border-color 0.12s ease;
  position: relative;
  /* hidden evita overlap entre linhas; a altura cresce com o conteúdo (min-height).
     NÃO reativar content-visibility:auto — com size containment cortava/empilhava. */
  overflow: hidden;
  width: 100%;
  box-sizing: border-box;
  align-self: stretch;
  isolation: isolate;
}

.density-compact .download-card {
  padding: 10px 12px;
  gap: 10px;
}

.density-dense .download-card {
  padding: 7px 10px;
  gap: 8px;
}

/* Em densidade densa, as ações rápidas ficam só no hover/seleção para não poluir. */
.density-dense .quick-actions {
  opacity: 0;
  pointer-events: none;
  width: 0;
  overflow: hidden;
  transition: opacity 0.12s ease;
}

.density-dense .download-card:hover .quick-actions,
.density-dense .download-card.selected .quick-actions {
  opacity: 1;
  pointer-events: auto;
  width: auto;
  overflow: visible;
}

.download-card::before {
  content: '';
  position: absolute;
  left: 0;
  top: 0;
  bottom: 0;
  width: 3px;
  border-radius: 0;
  background: var(--status-indicator, transparent);
}

.download-card.status-bg-downloading::before {
  background: var(--accent-gradient);
  animation: pulse-glow 2s ease-in-out infinite;
}

.download-card.status-bg-verifying::before {
  background: linear-gradient(180deg, #38bdf8, #60a5fa);
  animation: pulse-glow 2s ease-in-out infinite;
}

.download-card.status-bg-complete::before {
  background: linear-gradient(180deg, #22c55e, #4ade80);
}

.download-card.status-bg-error::before,
.download-card.status-bg-corrupted::before {
  background: #ef4444;
}

.download-card.status-bg-cancelled::before {
  background: #555;
}

.download-card:hover {
  background: color-mix(in srgb, var(--text-primary) 4%, var(--bg-card));
  border-color: color-mix(in srgb, var(--text-primary) 8%, transparent);
}

.download-card.selected {
  background: color-mix(in srgb, var(--accent-color) 10%, var(--bg-card));
  border-color: color-mix(in srgb, var(--accent-color) 35%, transparent);
}

.selection-badge {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 22px;
  height: 22px;
  padding: 0 6px;
  border-radius: 999px;
  background: var(--accent-color);
  color: white;
  font-size: 11px;
  font-weight: 800;
}

.download-context-menu {
  position: fixed;
  z-index: 80;
  width: 248px;
  max-height: min(620px, calc(100vh - 20px));
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 3px;
  padding: 8px;
  border: 1px solid var(--border-color);
  border-radius: 8px;
  background: var(--bg-card);
  box-shadow: 0 18px 44px rgba(0, 0, 0, 0.28);
}

.context-menu-title {
  padding: 6px 8px 8px;
  color: var(--text-muted);
  font-size: 11px;
  font-weight: 700;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  border-bottom: 1px solid color-mix(in srgb, var(--border-color) 70%, transparent);
  margin-bottom: 3px;
}

.download-context-menu button {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  min-height: 30px;
  padding: 0 8px;
  border: none;
  border-radius: 6px;
  background: transparent;
  color: var(--text-primary);
  font-size: 12px;
  cursor: pointer;
  text-align: left;
}

.download-context-menu button:hover {
  background: color-mix(in srgb, var(--accent-color) 10%, transparent);
}

.download-context-menu button.danger {
  color: #ef4444;
}

.context-menu-group {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding-top: 5px;
  margin-top: 4px;
  border-top: 1px solid color-mix(in srgb, var(--border-color) 70%, transparent);
}

.context-menu-group > span {
  padding: 3px 8px;
  color: var(--text-muted);
  font-size: 10px;
  font-weight: 800;
  text-transform: uppercase;
}

/* ── Provider icon / thumbnail ──────────────────────────────── */
.provider-icon {
  width: 44px;
  height: 44px;
  flex-shrink: 0;
  align-self: center; /* meio vertical do card (mesmo com detalhes abertos) */
  border-radius: 10px;
  border: 1px solid color-mix(in srgb, currentColor 28%, transparent);
  overflow: hidden;
  display: flex;
  align-items: center;
  justify-content: center;
  margin-top: 0;
  background: color-mix(in srgb, var(--text-primary) 3%, transparent);
  box-shadow: 0 1px 2px color-mix(in srgb, var(--text-primary) 6%, transparent);
}

/* Marcas de provedores já têm identidade visual própria; não as envolvemos em
   um segundo cartão colorido. Thumbnails do YouTube seguem usando seu contêiner. */
.provider-icon:not(.provider-icon-thumb) {
  background: transparent !important;
  border-color: transparent !important;
  box-shadow: none;
}

.provider-icon :deep(svg) {
  width: 44px;
  height: 44px;
  display: block;
}

.provider-icon-thumb {
  padding: 0;
  border-color: color-mix(in srgb, var(--border-color) 80%, transparent);
  background: color-mix(in srgb, var(--surface-section) 70%, var(--bg-card));
}

.item-thumb-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  object-position: center;
  display: block;
}

.density-compact .provider-icon,
.density-compact .provider-icon :deep(svg) {
  width: 40px;
  height: 40px;
  border-radius: 9px;
}

.density-dense .provider-icon,
.density-dense .provider-icon :deep(svg) {
  width: 34px;
  height: 34px;
  border-radius: 8px;
}

.item-subtitle {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  min-height: 18px;
  margin-top: -2px;
  font-size: 11px;
  color: var(--text-secondary, var(--text-muted));
}

.meta-host {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-weight: 600;
  color: var(--text-secondary, var(--text-muted));
}

.meta-host .pi {
  font-size: 10px;
  opacity: 0.8;
}

.meta-network {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--text-muted);
}

.item-channel-inline {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--text-muted);
}

.item-channel-avatar {
  width: 14px;
  height: 14px;
  border-radius: 50%;
  object-fit: cover;
  display: block;
}

.pin-indicator {
  display: inline-flex;
  align-items: center;
  color: #eab308;
  font-size: 11px;
  flex-shrink: 0;
}

.quick-actions {
  display: inline-flex;
  align-items: center;
  gap: 3px;
}

/* ── Item body ──────────────────────────────────────────────── */
.item-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 5px;
  overflow: hidden;
}

/* ── Header row ─────────────────────────────────────────────── */
.item-header {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.item-title-wrap {
  flex: 1;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  overflow: hidden;
}

.item-title {
  flex: 0 1 auto;
  max-width: 62%;
  font-size: 13px;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--text-primary);
}

.item-subtitle-inline {
  flex: 0 1 auto;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  margin: 0;
}

.item-subtitle-inline > * {
  flex-shrink: 0;
}

.type-icon {
  width: 18px;
  height: 18px;
  flex-shrink: 0;
  display: inline-block;
  background-size: contain;
  background-position: center;
  background-repeat: no-repeat;
}

.item-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

/* ── Status badge ───────────────────────────────────────────── */
.status-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 8px;
  border-radius: 999px;
  font-size: 10px;
  font-weight: 700;
  letter-spacing: 0.3px;
  text-transform: uppercase;
}

.status-detail-value {
  font-family: 'JetBrains Mono', 'Courier New', monospace;
}

.badge-pending {
  background: rgba(136, 136, 170, 0.15);
  color: var(--status-pending);
}

.badge-downloading {
  background: rgba(124, 111, 255, 0.15);
  color: var(--status-downloading);
}

.badge-connecting-tor {
  background: rgba(139, 92, 246, 0.16);
  color: #8b5cf6;
}

.badge-verifying {
  background: rgba(56, 189, 248, 0.15);
  color: #38bdf8;
}

.badge-complete {
  background: rgba(34, 197, 94, 0.15);
  color: var(--status-complete);
}

.badge-error,
.badge-corrupted {
  background: rgba(239, 68, 68, 0.15);
  color: var(--status-error);
}

.badge-cancelled {
  background: rgba(100, 100, 120, 0.15);
  color: var(--status-cancelled);
}

.badge-paused {
  background: rgba(250, 204, 21, 0.15);
  color: var(--status-paused);
}

.badge-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  flex-shrink: 0;
}

.dot-pending { background: var(--status-pending); }
.dot-downloading {
  background: var(--status-downloading);
  animation: pulse-glow 1.2s ease-in-out infinite;
}
.dot-connecting-tor {
  background: #8b5cf6;
  animation: pulse-glow 1.2s ease-in-out infinite;
}
.dot-verifying {
  background: #38bdf8;
  animation: pulse-glow 1.2s ease-in-out infinite;
}
.dot-complete { background: var(--status-complete); }
.dot-error,
.dot-corrupted { background: var(--status-error); }
.dot-cancelled { background: var(--status-cancelled); }
.dot-paused { background: var(--status-paused); }
.dot-rate_limited { background: #f59e0b; animation: pulse-glow 1.5s ease-in-out infinite; }
.dot-waiting_captcha { background: #8b5cf6; animation: pulse-glow 1.5s ease-in-out infinite; }

.badge-rate_limited {
  background: rgba(245, 158, 11, 0.15);
  color: #f59e0b;
}

.badge-waiting_captcha {
  background: rgba(139, 92, 246, 0.15);
  color: #8b5cf6;
}

.download-card.status-bg-rate_limited::before {
  background: linear-gradient(180deg, #f59e0b, #fbbf24);
  animation: pulse-glow 2s ease-in-out infinite;
}

.download-card.status-bg-waiting_captcha::before {
  background: linear-gradient(180deg, #8b5cf6, #a78bfa);
  animation: pulse-glow 2s ease-in-out infinite;
}

/* ── Action buttons ─────────────────────────────────────────── */
.cancel-btn,
.open-btn,
.action-btn {
  width: 26px;
  height: 26px;
  border-radius: 6px;
  border: 1px solid var(--border-color);
  background: transparent;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  font-size: 11px;
  transition: all 0.15s ease;
}

.action-btn {
  color: var(--text-muted);
}

.action-btn:hover {
  background: rgba(99, 102, 241, 0.15);
  border-color: #6366f1;
  color: #6366f1;
}

.cancel-btn {
  color: var(--text-muted);
}

.cancel-btn:hover {
  background: rgba(239, 68, 68, 0.15);
  border-color: #ef4444;
  color: #ef4444;
}

.open-btn {
  color: var(--text-muted);
}

.open-btn:hover {
  background: rgba(34, 197, 94, 0.15);
  border-color: #22c55e;
  color: #22c55e;
}

/* ── Progress track ─────────────────────────────────────────── */
.progress-track {
  height: 7px;
  flex-shrink: 0;
  background: var(--surface-section);
  border-radius: 999px;
  overflow: hidden;
  position: relative;
  z-index: 0;
}

.progress-fill {
  height: 100%;
  border-radius: 999px;
  transition: width 0.55s ease-out;
  min-width: 2px;
  max-width: 100%;
  will-change: width;
  /* Item 8 (Direção A): mais presença visual sem mudar a altura da linha —
     evita mexer nas contas de virtualização da lista. */
  box-shadow: 0 0 5px rgba(0, 0, 0, 0.18);
}

.progress-shimmer {
  background-size: 200% 100% !important;
  animation: shimmer 1.8s ease-in-out infinite;
}

/* Com vários downloads ativos, as animações infinitas (brilho das barras, pulsos e o gráfico de velocidade)
   repintam dezenas de elementos a cada quadro e pesam a interface. Elas pausam; o progresso, a
   velocidade e as cores continuam normais. */
.calm-animations .progress-shimmer {
  animation: none;
  background-size: 100% 100% !important;
}

.calm-animations [class*="dot-"],
.calm-animations .speed-card-area,
.calm-animations .speed-card-line-front {
  animation: none !important;
}

.calm-animations .speed-card-line-front {
  stroke-dashoffset: 0;
}

/* Barra dividida do download em partes: cada segmento é uma conexão. */
.progress-segments {
  display: flex;
  height: 100%;
  gap: 2px;
}

.progress-segment {
  flex: 1 1 0;
  height: 100%;
  background: color-mix(in srgb, var(--surface-section) 55%, transparent);
  border-radius: 3px;
  overflow: hidden;
  /* Contorno sutil deixa claro que cada segmento é uma conexão/parte distinta. */
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--border-color) 40%, transparent);
}

.row-rich-indicators {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 22px;
  flex-wrap: wrap;
}

.row-sparkline {
  width: 90px;
  height: 22px;
  flex: 0 0 auto;
  color: var(--accent-color);
  border: 1px solid color-mix(in srgb, var(--accent-color) 18%, transparent);
  border-radius: 6px;
  background: color-mix(in srgb, var(--accent-color) 5%, transparent);
}

.row-rich-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 22px;
  padding: 0 7px;
  border-radius: 999px;
  border: 1px solid transparent;
  font-size: 10px;
  font-weight: 800;
  line-height: 1;
}

.row-rich-badge.tor {
  color: #7c3aed;
  border-color: rgba(124, 58, 237, 0.25);
  background: rgba(124, 58, 237, 0.1);
}

.row-tor-icon {
  width: 13px;
  height: 13px;
  flex: 0 0 auto;
  display: inline-flex;
}

.row-tor-icon :deep(svg) {
  width: 100%;
  height: 100%;
  display: block;
}

/* ── Chip discreto "Contornando limite via Tor" ───────────────── */
.error-flag {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin-top: 6px;
  padding: 3px 9px;
  border-radius: 20px;
  background: rgba(239, 68, 68, 0.1);
  border: 1px solid rgba(239, 68, 68, 0.28);
  color: #ef4444;
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
  max-width: 100%;
}

.error-flag span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.error-flag:hover {
  background: rgba(239, 68, 68, 0.18);
}

.tor-limit-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  margin-top: 6px;
  padding: 3px 8px 3px 6px;
  border-radius: 20px;
  background: var(--bg-secondary, rgba(0, 0, 0, 0.06));
  border: 1px solid color-mix(in srgb, #7d4698 22%, transparent);
}

.tor-limit-chip .row-tor-icon {
  width: 13px;
  height: 13px;
  flex-shrink: 0;
  color: #7d4698;
  opacity: 0.85;
}

.tor-chip-text {
  font-size: 11px;
  color: var(--text-secondary, var(--text-muted));
  line-height: 1.2;
  white-space: nowrap;
}

.tor-chip-off {
  flex-shrink: 0;
  background: none;
  border: none;
  padding: 0 0 0 4px;
  font-size: 11px;
  color: var(--text-muted);
  cursor: pointer;
  text-decoration: underline;
  text-decoration-color: transparent;
  transition: color 0.15s, text-decoration-color 0.15s;
}

.tor-chip-off:hover {
  color: var(--text-secondary, var(--text-muted));
  text-decoration-color: currentColor;
}

.ctx-tor-icon {
  width: 14px;
  height: 14px;
  display: inline-flex;
  color: #7d4698;
}

.ctx-tor-icon :deep(svg) {
  width: 100%;
  height: 100%;
  display: block;
}

.row-rich-badge.premium {
  color: #2563eb;
  border-color: rgba(37, 99, 235, 0.24);
  background: rgba(37, 99, 235, 0.1);
}

.row-rich-badge.captcha {
  color: #8b5cf6;
  border-color: rgba(139, 92, 246, 0.24);
  background: rgba(139, 92, 246, 0.1);
}

.row-rich-badge.captcha-ok {
  color: #16a34a;
  border-color: rgba(22, 163, 74, 0.24);
  background: rgba(22, 163, 74, 0.1);
}

.row-rich-badge.limited {
  color: #d97706;
  border-color: rgba(217, 119, 6, 0.26);
  background: rgba(245, 158, 11, 0.12);
}

.row-rich-badge.verified {
  color: #0891b2;
  border-color: rgba(8, 145, 178, 0.24);
  background: rgba(8, 145, 178, 0.1);
}

.row-rich-badge.sequential,
.row-rich-badge.parts {
  color: var(--text-secondary);
  border-color: color-mix(in srgb, var(--border-color) 78%, transparent);
  background: color-mix(in srgb, var(--bg-primary) 65%, var(--bg-card));
}

.row-rich-badge.speed-limit {
  color: #7c3aed;
  border-color: rgba(124, 58, 237, 0.24);
  background: rgba(124, 58, 237, 0.1);
}

/* Hover não sobe z-index da linha inteira — isso empilhava cards uns sobre os outros. */

@keyframes shimmer {
  0% { background-position: 200% 0; }
  100% { background-position: -200% 0; }
}

/* ── Meta info ──────────────────────────────────────────────── */
.item-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  min-height: 22px;
  max-width: 100%;
  font-size: 11px;
  color: var(--text-muted);
  /* Números com largura fixa: velocidade/ETA/% param de "tremer" ao atualizar. */
  font-variant-numeric: tabular-nums;
  position: relative;
  z-index: 1;
}

.meta-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  padding: 2px 7px;
  border-radius: 999px;
  border: 1px solid color-mix(in srgb, var(--border-color) 80%, transparent);
  background: color-mix(in srgb, var(--text-primary) 3.5%, transparent);
  line-height: 1.3;
  white-space: nowrap;
}

.meta-percent {
  font-weight: 700;
  color: var(--text-primary);
  min-width: 32px;
  border-color: color-mix(in srgb, var(--accent-color) 28%, var(--border-color));
  background: color-mix(in srgb, var(--accent-color) 10%, transparent);
}

.meta-sep {
  opacity: 0.4;
  padding: 0 2px;
}

.meta-speed {
  color: var(--accent-color);
  font-weight: 600;
  border-color: color-mix(in srgb, var(--accent-color) 30%, var(--border-color));
  background: color-mix(in srgb, var(--accent-color) 8%, transparent);
}

.meta-eta {
  /* Item 8 (Direção A): só aparece durante o download ativo (v-if no
     template), então pode ter o mesmo destaque do meta-speed — reforça que
     é estado "ao vivo", não metadado estático como o tamanho. */
  color: var(--accent-color);
  font-weight: 600;
  border-color: color-mix(in srgb, var(--accent-color) 30%, var(--border-color));
  background: color-mix(in srgb, var(--accent-color) 8%, transparent);
}

.meta-time,
.meta-hash {
  color: var(--text-muted);
  font-size: 10.5px;
}

.meta-torrent-swarm {
  color: #8b5cf6;
  font-weight: 600;
  border-color: color-mix(in srgb, #8b5cf6 30%, var(--border-color));
  background: color-mix(in srgb, #8b5cf6 8%, transparent);
}

.meta-time .pi,
.meta-completed .pi {
  font-size: 10px;
}

.meta-completed {
  color: #16a34a;
  border-color: rgba(22, 163, 74, 0.28);
  background: rgba(22, 163, 74, 0.08);
}

.meta-idle,
.meta-unknown {
  opacity: 0.72;
  font-weight: 500;
}

.meta-wait,
.meta-wait-reason {
  color: #f59e0b;
  border-color: rgba(245, 158, 11, 0.28);
  background: rgba(245, 158, 11, 0.1);
}

.meta-wait {
  font-weight: 600;
}

.meta-verifying {
  color: #38bdf8;
  font-weight: 600;
  border-color: rgba(56, 189, 248, 0.28);
  background: rgba(56, 189, 248, 0.1);
}

.meta-captcha-wait {
  color: #a78bfa;
  font-weight: 600;
  border-color: rgba(139, 92, 246, 0.28);
  background: rgba(139, 92, 246, 0.1);
}

.meta-size {
  color: var(--text-secondary);
  font-weight: 500;
  font-family: 'JetBrains Mono', 'Courier New', monospace;
  font-size: 10.5px;
}

.meta-error {
  color: #fca5a5;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 220px;
  border-color: rgba(239, 68, 68, 0.28);
  background: rgba(239, 68, 68, 0.08);
}

.meta-error-kind {
  font-size: 10px;
  font-weight: 600;
  letter-spacing: 0.02em;
  background: rgba(239, 68, 68, 0.14);
  color: #fca5a5;
  flex-shrink: 0;
  border-color: rgba(239, 68, 68, 0.24);
}

.meta-disk-full {
  color: #f87171;
  font-weight: 600;
  border-color: rgba(185, 28, 28, 0.3);
  background: rgba(185, 28, 28, 0.1);
}

.meta-retries {
  color: var(--text-muted);
  font-size: 10.5px;
}

.meta-error-kind.kind-rate_limit {
  background: rgba(245, 158, 11, 0.16);
  color: #fbbf24;
}

.meta-error-kind.kind-network {
  background: rgba(56, 189, 248, 0.16);
  color: #7dd3fc;
}

.meta-error-kind.kind-premium,
.meta-error-kind.kind-removed,
.meta-error-kind.kind-permanent {
  background: rgba(248, 113, 113, 0.18);
  color: #fca5a5;
}

.meta-error-kind.kind-integrity {
  background: rgba(168, 85, 247, 0.16);
  color: #d8b4fe;
}

.meta-error-kind.kind-captcha {
  background: rgba(139, 92, 246, 0.16);
  color: #c4b5fd;
}

/* Path como chip na mesma linha de datas/conclusão */
.meta-path {
  max-width: min(420px, 100%);
  color: var(--text-muted);
  font-family: 'JetBrains Mono', 'Courier New', monospace;
  font-size: 10.5px;
  cursor: pointer;
  border-color: color-mix(in srgb, var(--border-color) 85%, transparent);
  background: color-mix(in srgb, var(--text-primary) 2.5%, transparent);
}

.meta-path > span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}

.meta-path .pi {
  font-size: 10px;
  flex-shrink: 0;
}

.meta-path:hover {
  color: var(--accent-color);
  border-color: color-mix(in srgb, var(--accent-color) 28%, var(--border-color));
  background: color-mix(in srgb, var(--accent-color) 8%, transparent);
}

button.meta-path {
  font: inherit;
  appearance: none;
  margin: 0;
}

/* ── Lista tabular ─────────────────────────────────────────── */
.download-table-header {
  display: grid;
  grid-template-columns: 8px 52px minmax(220px, 2.2fr) minmax(105px, 0.9fr) minmax(215px, 1.7fr) minmax(92px, 0.75fr) minmax(118px, 0.95fr) minmax(112px, 0.9fr) var(--download-table-actions-width);
  column-gap: 8px;
  align-items: center;
  min-height: 38px;
  padding: 0 12px;
  border-bottom: 1px solid var(--border-color);
  color: var(--text-muted);
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.02em;
  text-transform: uppercase;
}

.download-table-header > span {
  min-width: 0;
  padding: 0 8px;
}

.download-table-header > span:nth-child(n + 4) {
  padding-left: 16px;
}

.download-card {
  display: grid;
  grid-template-columns: 8px 52px minmax(0, 1fr);
  align-items: center;
  gap: 8px;
  min-height: 56px;
  padding: 6px 12px;
}

.row-select-indicator {
  grid-column: 1;
  grid-row: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--accent-color);
  font-size: 13px;
}

.provider-icon {
  grid-column: 2;
  grid-row: 1;
}

.item-body {
  grid-column: 3;
  display: grid;
  grid-template-columns: minmax(220px, 2.2fr) minmax(105px, 0.9fr) minmax(215px, 1.7fr) minmax(92px, 0.75fr) minmax(118px, 0.95fr) minmax(112px, 0.9fr) var(--download-table-actions-width);
  grid-template-rows: minmax(44px, auto);
  align-items: center;
  gap: 4px 8px;
  overflow: visible;
}

.item-header {
  display: contents;
}

.item-title-wrap {
  grid-column: 1;
  grid-row: 1;
  padding: 0 8px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  justify-content: center;
  gap: 3px;
}

.item-title {
  max-width: 100%;
}

.item-subtitle-inline {
  width: 100%;
  flex: 0 0 auto;
  flex-wrap: nowrap;
  overflow: hidden;
}

.item-actions {
  grid-column: 7;
  grid-row: 1;
  justify-self: end;
  align-self: stretch;
  min-height: 42px;
  padding-left: 16px;
}

/* Linhas de tabela contínuas: o contêiner delimita a lista e cada download só
   acrescenta seu divisor horizontal, sem criar uma segunda caixa. */
.download-card {
  border: 0;
  border-radius: 0;
  background: var(--bg-card);
}

.table-size-cell,
.table-speed-cell,
.table-eta-cell,
.table-date-cell {
  min-width: 0;
  padding: 0 8px;
  color: var(--text-secondary);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.table-size-cell {
  grid-column: 2;
  grid-row: 1;
  font-family: 'JetBrains Mono', 'Courier New', monospace;
}

/* Uma linha só: etiqueta de status, barra de progresso e o % lado a lado. O aviso do provedor
   (table-status-note) é raro e é o único que quebra para uma segunda linha. */
.table-status-cell {
  grid-column: 3;
  grid-row: 1;
  display: flex;
  flex-flow: row wrap;
  align-items: center;
  align-content: center;
  justify-content: flex-start;
  gap: 2px 8px;
  min-width: 0;
  padding: 0 8px;
}

.table-status-cell .status-badge {
  flex: 0 0 auto;
}

.table-status-cell .progress-track {
  flex: 1 1 60px;
  min-width: 60px;
  width: auto;
}

.table-percent {
  flex: 0 0 auto;
  min-width: 34px;
  text-align: right;
  color: var(--text-secondary);
  font-size: 11px;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}

.table-status-cell .table-status-note {
  flex: 1 0 100%;
}

/* O provedor já aparece no ícone da esquerda (e no tooltip dele): a linha "Download direto" sob o
   nome saiu para o nome ficar sozinho numa linha. */
@media (min-width: 1321px) {
  .item-subtitle-inline > .meta-host,
  .item-subtitle-inline > .meta-host + .meta-sep {
    display: none;
  }

  /* Sem mais nenhum metadado (canal, duração, rota Tor...), a linha some e o nome fica centralizado. */
  .item-subtitle-inline:not(:has(> :not(.meta-host):not(.meta-host + .meta-sep))) {
    display: none;
  }
}

.table-status-note {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  min-width: 0;
  color: #b7791f;
  font-size: 10px;
  line-height: 1.2;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.table-status-note .pi {
  flex: 0 0 auto;
  font-size: 10px;
}

.table-speed-cell {
  grid-column: 4;
  grid-row: 1;
  color: var(--accent-color);
  font-weight: 700;
}

.table-eta-cell {
  grid-column: 5;
  grid-row: 1;
}

.table-date-cell {
  grid-column: 6;
  grid-row: 1;
}

.table-size-cell,
.table-status-cell,
.table-speed-cell,
.table-eta-cell,
.table-date-cell {
  align-self: stretch;
  min-height: 42px;
  padding-left: 16px;
}

/* Tudo centralizado na altura da linha (antes texto no topo e barra no meio). */
.table-size-cell,
.table-speed-cell,
.table-eta-cell,
.table-date-cell {
  display: flex;
  align-items: center;
}

.item-title-wrap {
  align-self: stretch;
  justify-content: center;
}

.item-meta {
  display: none;
}

/* Os campos já viraram colunas; detalhes continuam no painel expansível/contexto. */
.item-meta > .meta-percent,
.item-meta > .meta-size,
.item-meta > .meta-speed,
.item-meta > .meta-eta,
.item-meta > .meta-time {
  display: none;
}

.tor-limit-chip,
.folder-children,
.download-detail-panel {
  grid-column: 1 / -1;
}

@media (max-width: 1320px) {
  .download-table-header {
    display: none;
  }

  .download-card {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 10px 12px;
  }

  .item-body {
    flex: 1 1 0;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 5px;
    overflow: hidden;
  }

  .item-header {
    display: flex;
    width: 100%;
    min-width: 0;
    align-items: flex-start;
  }

  /* No modo compacto o título deve começar logo após o ícone do host. As
     regras tabulares usam colunas de grid no desktop; sem estes resets elas
     podiam manter uma largura residual e deslocar o nome para o meio da linha. */
  .item-title-wrap {
    grid-column: auto;
    grid-row: auto;
    flex: 1 1 0;
    width: auto;
    min-width: 0;
    margin: 0;
    padding: 0;
    justify-content: flex-start;
  }

  .item-title,
  .item-subtitle-inline {
    max-width: 100%;
  }

  .item-actions {
    grid-column: auto;
    grid-row: auto;
    min-height: 0;
    padding-left: 0;
    border-left: 0;
  }

  .table-size-cell,
  .table-speed-cell,
  .table-eta-cell,
  .table-date-cell {
    display: none;
  }

  .table-status-cell {
    display: contents;
  }

  .table-status-cell .status-badge,
  .table-percent {
    display: none;
  }

  /* Modo compacto: a barra volta a ser uma faixa fina de largura total (a regra da tabela larga
     dava flex-grow a ela, e numa coluna virava um círculo enorme no meio da linha). */
  .table-status-cell .progress-track {
    flex: 0 0 auto;
    width: 100%;
    min-width: 0;
  }

  .item-meta {
    display: flex;
    padding: 0;
  }

  .item-meta > .meta-percent,
  .item-meta > .meta-size,
  .item-meta > .meta-speed,
  .item-meta > .meta-eta,
  .item-meta > .meta-time {
    display: inline-flex;
  }
}

.folder-children {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 4px;
  padding: 8px 10px;
  border: 1px solid color-mix(in srgb, var(--border-color) 70%, transparent);
  border-radius: 10px;
  background: color-mix(in srgb, var(--bg-card) 70%, transparent);
  overflow: hidden;
  transition: opacity 0.2s ease;
}

.detail-files-pane {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
}

.folder-tree-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-bottom: 8px;
  border-bottom: 1px solid color-mix(in srgb, var(--border-color) 82%, transparent);
  font-size: 11px;
  font-weight: 700;
  color: var(--text-secondary);
}

.child-row {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  font-size: 12px;
  color: var(--text-muted);
}

.download-child-virtual-list {
  width: 100%;
}

.download-child-virtual-list :deep(.virtual-row-shell) {
  padding-block: 3px;
}

.download-child-virtual-list :deep(.virtual-row-shell + .virtual-row-shell) {
  border-top: 1px solid color-mix(in srgb, var(--border-color) 72%, transparent);
}

.child-main {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.child-name {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.child-name-label {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}

.child-meta {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
  font-size: 10.5px;
  color: var(--text-muted);
}

.child-status {
  font-weight: 600;
  color: var(--text-primary);
}

.child-track {
  height: 4px;
  background: var(--surface-section);
  border-radius: 999px;
  overflow: hidden;
}

.child-fill {
  height: 100%;
  min-width: 2px;
  border-radius: 999px;
  background: linear-gradient(90deg, var(--accent-color), color-mix(in srgb, var(--accent-color) 60%, #ffffff));
}

.child-icon {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
  display: inline-block;
  background-size: contain;
  background-position: center;
  background-repeat: no-repeat;
}

.child-app-icon :deep(svg) {
  display: block;
  width: 100%;
  height: 100%;
}

.child-size {
  flex-shrink: 0;
  color: var(--text-muted);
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

.child-row.is-folder-row {
  background: color-mix(in srgb, var(--bg-card) 82%, rgba(255, 193, 7, 0.07));
  border-radius: 8px;
  padding: 4px 6px;
}

.download-detail-panel {
  display: flex;
  flex-direction: column;
  gap: 10px;
  margin-top: 6px;
  padding: 10px;
  border: 1px solid color-mix(in srgb, var(--accent-color) 22%, var(--border-color));
  border-radius: 10px;
  background: color-mix(in srgb, var(--bg-primary) 88%, var(--bg-card));
  animation: detailSlide 0.18s ease-out;
}

@keyframes detailSlide {
  from {
    opacity: 0;
    transform: translateY(-4px);
    max-height: 0;
  }
  to {
    opacity: 1;
    transform: translateY(0);
    max-height: 420px;
  }
}

.detail-tabs {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.detail-tab {
  height: 28px;
  padding: 0 10px;
  border: 1px solid var(--border-color);
  border-radius: 7px;
  background: var(--bg-card);
  color: var(--text-muted);
  font-size: 11px;
  font-weight: 700;
  cursor: pointer;
}

.detail-tab.active {
  border-color: var(--accent-color);
  color: var(--accent-color);
  background: color-mix(in srgb, var(--accent-color) 10%, transparent);
}

.detail-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
  gap: 8px;
}

.detail-grid div,
.detail-action-pane,
.detail-event {
  min-width: 0;
  padding: 8px;
  border-radius: 8px;
  background: var(--bg-card);
}

.detail-grid span,
.detail-action-pane span,
.detail-event span {
  display: block;
  margin-bottom: 4px;
  color: var(--text-muted);
  font-size: 10px;
  font-weight: 700;
  text-transform: uppercase;
}

.detail-grid strong {
  display: block;
  overflow-wrap: anywhere;
  color: var(--text-primary);
  font-size: 11px;
  font-weight: 600;
}

.detail-wide {
  grid-column: 1 / -1;
}

.archive-password-editor {
  display: grid;
  grid-template-columns: minmax(120px, 0.28fr) minmax(240px, 1fr);
  align-items: center;
  gap: 8px 12px;
}

.archive-password-editor > span {
  margin-bottom: 0;
}

.archive-password-editor > div {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  padding: 0;
  background: transparent;
}

.archive-password-editor input {
  min-width: 0;
  flex: 1;
  height: 32px;
  border: 1px solid var(--border-color);
  border-radius: 7px;
  padding: 0 10px;
  background: var(--bg-primary);
  color: var(--text-primary);
  font-size: 12px;
  outline: none;
}

.archive-password-editor input:focus {
  border-color: var(--accent-color);
  box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent-color) 18%, transparent);
}

.archive-password-editor em {
  grid-column: 2;
  color: var(--text-muted);
  font-size: 11px;
  font-style: normal;
}

.detail-log-list,
.detail-events,
.detail-peer-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: 240px;
  overflow: auto;
}

.detail-log-list p,
.detail-events p,
.detail-peer-list p {
  margin: 0;
  color: var(--text-muted);
  font-size: 12px;
}

.detail-peer-row {
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr) 80px 50px;
  gap: 8px;
  align-items: center;
  color: var(--text-secondary);
  font-size: 11px;
}

.detail-peer-address {
  color: var(--text-primary);
  font-family: monospace;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.detail-peer-client {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.mono-value {
  font-family: monospace;
  font-size: 11px;
}

/* ── Partes (mapa de peças estilo cliente BitTorrent) ─────────────────── */
.detail-parts-pane {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.parts-legend {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 14px;
  font-size: 11px;
  color: var(--text-muted);
}

.parts-legend span {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.parts-legend-count {
  margin-left: auto;
  color: var(--text-secondary);
  font-weight: 600;
}

.part-swatch {
  width: 10px;
  height: 10px;
  border-radius: 2px;
  display: inline-block;
}

.parts-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(16px, 1fr));
  gap: 3px;
  max-width: 100%;
}

.part-cell {
  position: relative;
  aspect-ratio: 1;
  border-radius: 2px;
  overflow: hidden;
  background: color-mix(in srgb, var(--text-muted) 16%, transparent);
}

.part-cell-fill {
  position: absolute;
  bottom: 0;
  left: 0;
  width: 100%;
  background: #3b82f6;
}

.part-cell-complete { background: #22c55e; }
.part-cell-downloading { background: color-mix(in srgb, var(--text-muted) 16%, transparent); }
.part-cell-pending { background: color-mix(in srgb, var(--text-muted) 10%, transparent); }

.parts-list {
  display: flex;
  flex-direction: column;
  gap: 4px;
  max-height: 200px;
  overflow-y: auto;
}

.parts-list-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 11px;
  color: var(--text-secondary);
}

.parts-list-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.parts-list-pct {
  color: var(--text-primary);
  font-weight: 600;
  width: 38px;
  text-align: right;
}

.detail-log-list code {
  display: block;
  padding: 7px 8px;
  border-radius: 7px;
  background: var(--bg-card);
  color: var(--text-secondary);
  font-size: 10.5px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.detail-action-pane {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.detail-event {
  display: grid;
  grid-template-columns: 120px 90px minmax(0, 1fr);
  gap: 8px;
  align-items: center;
  color: var(--text-secondary);
  font-size: 11px;
}

.detail-event span {
  margin: 0;
}

.detail-event strong {
  color: var(--accent-color);
  font-size: 11px;
}

.detail-event em {
  min-width: 0;
  overflow-wrap: anywhere;
  font-style: normal;
}

/* ── Modal de limite de velocidade ──────────────────────────── */
.speed-modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 45;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: rgba(15, 23, 42, 0.42);
  backdrop-filter: blur(6px);
}

.speed-modal {
  width: min(380px, 100%);
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 18px;
  border-radius: 14px;
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  box-shadow: 0 24px 60px rgba(15, 23, 42, 0.28);
}

.speed-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 600;
  color: var(--text-primary);
}

.speed-modal-header i {
  color: var(--accent-color);
  margin-right: 6px;
}

.speed-modal-file {
  margin: 0;
  font-size: 12px;
  color: var(--text-secondary);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.speed-presets {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 6px;
}

.speed-presets button {
  padding: 7px 4px;
  border-radius: 8px;
  border: 1px solid var(--border-color);
  background: var(--bg-primary);
  color: var(--text-secondary);
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
  transition: all 0.15s ease;
}

.speed-presets button:hover {
  border-color: var(--accent-color);
  color: var(--text-primary);
}

.speed-presets button.active {
  border-color: var(--accent-color);
  color: var(--accent-color);
  background: color-mix(in srgb, var(--accent-color) 12%, transparent);
}

.speed-custom {
  display: flex;
  gap: 8px;
  align-items: stretch;
}

.speed-input {
  flex: 1;
  min-width: 0;
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px solid var(--border-color);
  background: var(--bg-primary);
  color: var(--text-primary);
  font-size: 13px;
}

.speed-unit {
  padding: 8px 6px;
  border-radius: 8px;
  border: 1px solid var(--border-color);
  background: var(--bg-primary);
  color: var(--text-primary);
  font-size: 12px;
  cursor: pointer;
}

.speed-apply {
  padding: 8px 16px;
  border-radius: 8px;
  border: none;
  background: var(--accent-color);
  color: #fff;
  font-weight: 600;
  font-size: 12px;
  cursor: pointer;
}

.speed-apply:hover {
  filter: brightness(1.05);
}

.speed-hint {
  margin: 0;
  font-size: 11px;
  color: var(--text-secondary);
}

.speed-modal-divider {
  height: 1px;
  background: var(--border-color);
  margin: 4px 0;
}

.speed-modal-subtitle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
}

/* ── Captcha modal ──────────────────────────────────────────── */
.captcha-modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 40;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: rgba(15, 23, 42, 0.42);
  backdrop-filter: blur(6px);
}

.captcha-modal {
  width: min(560px, 100%);
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 18px;
  border-radius: 18px;
  border: 1px solid color-mix(in srgb, #8b5cf6 24%, var(--border-color));
  background: var(--bg-card);
  box-shadow: 0 22px 50px rgba(15, 23, 42, 0.24);
}

.captcha-modal-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.captcha-modal-header strong {
  display: block;
  margin-bottom: 4px;
  font-size: 14px;
  color: var(--text-primary);
}

.captcha-modal-header p {
  margin: 0;
  font-size: 12px;
  color: var(--text-muted);
}

.captcha-modal-file {
  padding: 10px 12px;
  border-radius: 12px;
  background: color-mix(in srgb, var(--bg-primary) 86%, var(--bg-secondary));
  color: var(--text-secondary);
  font-size: 12px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.captcha-modal-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 14px;
  border-radius: 14px;
  background: color-mix(in srgb, var(--bg-primary) 88%, var(--bg-card));
  border: 1px solid color-mix(in srgb, var(--accent-primary, #5b6cff) 20%, var(--border-color));
}

.captcha-modal-body p {
  margin: 0;
  font-size: 13px;
  line-height: 1.55;
  color: var(--text-secondary);
}

.captcha-modal-open-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 42px;
  padding: 0 14px;
  border: none;
  border-radius: 12px;
  background: linear-gradient(135deg, var(--accent-primary, #5b6cff), color-mix(in srgb, var(--accent-primary, #5b6cff) 72%, #ffffff));
  color: white;
  font-size: 13px;
  font-weight: 700;
  cursor: pointer;
}

.captcha-modal-open-btn:disabled {
  opacity: 0.7;
  cursor: wait;
}

.captcha-row {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px;
  border: 1px solid color-mix(in srgb, #8b5cf6 30%, var(--border-color));
  border-radius: 10px;
  background: color-mix(in srgb, #8b5cf6 5%, var(--bg-card));
}

.captcha-header {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 12px;
  font-weight: 600;
  color: #8b5cf6;
}

.captcha-frame {
  width: 100%;
  height: 82px;
  border: none;
  border-radius: 6px;
  background: transparent;
}

.package-picker {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.package-picker select {
  max-width: 150px;
  height: 24px;
  border: 1px solid var(--border-color);
  border-radius: 6px;
  background: var(--bg-card);
  color: var(--text-primary);
  font-size: 12px;
}

.package-dot {
  width: 8px;
  height: 8px;
  flex: 0 0 auto;
  border-radius: 999px;
}

/* ── Árvore de pacotes ─────────────────────────────────────── */
.package-unassign-zone {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  min-height: 30px;
  margin: 7px 10px 3px;
  border: 1px dashed color-mix(in srgb, var(--border-color) 88%, transparent);
  border-radius: 7px;
  color: var(--text-muted);
  font-size: 11px;
  transition: border-color .14s ease, background .14s ease, color .14s ease;
}

.package-unassign-zone.active {
  border-color: var(--accent-color);
  background: color-mix(in srgb, var(--accent-color) 8%, transparent);
  color: var(--accent-color);
}

.package-parent-row {
  display: grid;
  /* Mesma estrutura ANINHADA do .download-card (3 colunas fora: stem/ícone/
     resto), em vez de tentar replicar as 9 colunas num grid único — isso
     garante por construção que o conteúdo bate pixel a pixel com as linhas
     filhas, já que usam literalmente o mesmo grid interno (.package-parent-data
     abaixo espelha .item-body). Tentar igualar os dois grids "na mão" nunca
     alinhava de verdade (subpixel/gap acumulado entre níveis diferentes). */
  grid-template-columns: 8px 52px minmax(0, 1fr);
  align-items: center;
  column-gap: 8px;
  min-height: 50px;
  padding: 7px 12px;
  border-top: 1px solid color-mix(in srgb, var(--border-color) 78%, transparent);
  border-bottom: 1px solid color-mix(in srgb, var(--border-color) 66%, transparent);
  background: color-mix(in srgb, var(--surface-section, var(--bg-card)) 78%, var(--bg-card));
  cursor: pointer;
  transition: background .14s ease, box-shadow .14s ease;
}

.package-parent-data {
  grid-column: 3;
  display: grid;
  grid-template-columns: minmax(220px, 2.2fr) minmax(105px, 0.9fr) minmax(215px, 1.7fr) minmax(92px, 0.75fr) minmax(118px, 0.95fr) minmax(112px, 0.9fr) var(--download-table-actions-width);
  align-items: center;
  gap: 4px 8px;
  min-width: 0;
}

.package-parent-size,
.package-parent-speed,
.package-parent-eta,
.package-parent-date {
  min-width: 0;
  padding: 0 8px 0 16px;
  color: var(--text-secondary);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.package-parent-size {
  font-family: 'JetBrains Mono', 'Courier New', monospace;
}

.package-parent-speed {
  color: var(--accent-color);
  font-weight: 700;
}

.package-parent-status {
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 5px;
  width: 100%;
  min-width: 0;
  padding: 0 8px 0 16px;
}

.package-parent-status .status-badge {
  align-self: flex-start;
}

.package-parent-status .progress-track {
  width: 100%;
}

.status-badge.badge-mixed {
  background: color-mix(in srgb, #8b5cf6 18%, transparent);
  color: #a78bfa;
}

.badge-dot.dot-mixed {
  background: #8b5cf6;
}

@media (max-width: 1320px) {
  .package-parent-size,
  .package-parent-status,
  .package-parent-speed,
  .package-parent-eta,
  .package-parent-date {
    display: none;
  }
}

.package-parent-row:focus-visible {
  outline: 2px solid color-mix(in srgb, var(--accent-color) 70%, transparent);
  outline-offset: -2px;
}

.package-parent-row.package-drop-target {
  background: color-mix(in srgb, var(--accent-color) 10%, var(--bg-card));
  box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent-color) 55%, transparent);
}

.package-tree-stem {
  justify-self: center;
  color: var(--text-muted);
  font-size: 13px;
}

.package-parent-icon,
.package-parent-icon :deep(svg) {
  width: 34px;
  height: 34px;
  border-radius: 8px;
}

.package-parent-copy {
  display: flex;
  min-width: 0;
  flex-direction: column;
  justify-content: center;
  gap: 2px;
  padding: 0 8px;
}

.package-parent-copy strong {
  overflow: hidden;
  color: var(--text-primary);
  font-size: 12px;
  font-weight: 750;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.package-parent-copy span {
  color: var(--text-muted);
  font-size: 10.5px;
}

.package-parent-actions {
  display: flex;
  align-items: center;
  gap: 5px;
}

.package-collapse-indicator {
  width: 22px;
  color: var(--text-muted);
  font-size: 12px;
  text-align: center;
}

.package-child-row {
  margin-left: 28px;
  width: calc(100% - 28px) !important;
}

.package-child-row::after {
  position: absolute;
  top: -1px;
  bottom: -1px;
  left: -16px;
  width: 14px;
  border-left: 1px solid color-mix(in srgb, var(--border-color) 75%, transparent);
  border-bottom: 1px solid color-mix(in srgb, var(--border-color) 75%, transparent);
  content: '';
  pointer-events: none;
}

.package-child-file-icon,
.package-child-file-icon :deep(svg) {
  width: 34px;
  height: 34px;
  border-radius: 7px;
}

.package-child-app-icon,
.package-child-app-icon :deep(svg),
.package-child-fallback-icon {
  display: grid;
  width: 100%;
  height: 100%;
  place-items: center;
}

.package-child-app-icon :deep(svg) {
  width: 100%;
  height: 100%;
}

.package-child-fallback-icon {
  font-size: 27px;
}

@media (max-width: 1320px) {
  .item-subtitle-inline > :not(.meta-host),
  .item-subtitle-inline > .meta-sep {
    display: none;
  }

  /* No layout reduzido ficam somente os quatro dados operacionais. Tags,
     caminho, pacote e datas continuam disponíveis no painel de detalhes. */
  .item-meta > :not(.meta-percent, .meta-size, .meta-speed, .meta-eta) {
    display: none !important;
  }

  .package-parent-row {
    grid-template-columns: 7px 44px minmax(0, 1fr);
    padding: 6px 10px;
  }

  .package-child-row {
    margin-left: 20px;
    width: calc(100% - 20px) !important;
  }
}

@media (max-width: 720px) {
  .item-meta > .meta-size,
  .item-meta > .meta-eta {
    display: none !important;
  }

  .package-unassign-zone {
    justify-content: flex-start;
    padding-inline: 10px;
  }
}

@keyframes pulse-glow {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.5; }
}

/* ── Skeleton cards ─────────────────────────────────────────── */
@keyframes shimmer-skeleton {
  0%   { background-position: -200% 0; }
  100% { background-position:  200% 0; }
}

.skeleton-card {
  pointer-events: none;
  display: flex;
  align-items: flex-start;
  gap: 12px;
  padding: 14px;
  min-height: var(--row-height);
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 12px;
  box-sizing: border-box;
  width: 100%;
}

.skeleton-icon {
  width: 36px;
  height: 36px;
  border-radius: 8px;
  flex-shrink: 0;
  background: linear-gradient(
    90deg,
    color-mix(in srgb, var(--text-muted) 12%, transparent) 25%,
    color-mix(in srgb, var(--text-muted) 28%, transparent) 50%,
    color-mix(in srgb, var(--text-muted) 12%, transparent) 75%
  );
  background-size: 200% 100%;
  animation: shimmer-skeleton 1.4s infinite;
}

.skeleton-body {
  flex: 1;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 9px;
  padding-top: 2px;
}

.skeleton-line {
  border-radius: 6px;
  background: linear-gradient(
    90deg,
    color-mix(in srgb, var(--text-muted) 12%, transparent) 25%,
    color-mix(in srgb, var(--text-muted) 28%, transparent) 50%,
    color-mix(in srgb, var(--text-muted) 12%, transparent) 75%
  );
  background-size: 200% 100%;
  animation: shimmer-skeleton 1.4s infinite;
}

.skeleton-title    { height: 13px; width: 60%; }
.skeleton-progress { height: 6px;  width: 100%; }
.skeleton-meta     { height: 10px; width: 35%; }

/* ── Status flash animation ─────────────────────────────────── */
@keyframes statusFlash {
  0% { background-color: color-mix(in srgb, var(--accent-color) 15%, transparent); }
  100% { background-color: transparent; }
}

.status-flash {
  animation: statusFlash 400ms ease-out;
}

/* ── Pin button ─────────────────────────────────────────────── */
.pin-btn {
  color: var(--text-muted);
}

.pin-btn-active {
  color: #fbbf24 !important;
  border-color: rgba(251, 191, 36, 0.4) !important;
  background: rgba(251, 191, 36, 0.1) !important;
}

.pin-btn:hover {
  color: #fbbf24 !important;
  border-color: rgba(251, 191, 36, 0.4) !important;
  background: rgba(251, 191, 36, 0.1) !important;
}

/* ── Pinned card indicator ──────────────────────────────────── */
.card-pinned {
  border-color: color-mix(in srgb, #fbbf24 30%, var(--border-color)) !important;
}

.card-pinned::after {
  content: '';
  position: absolute;
  top: 6px;
  right: 6px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #fbbf24;
  opacity: 0.7;
}

/* ── disk_full card indicator ──────────────────────────────── */
.download-card.status-bg-disk_full::before {
  background: #ef4444;
}

.badge-disk_full {
  background: rgba(239, 68, 68, 0.15);
  color: #ef4444;
}

.dot-disk_full {
  background: #ef4444;
}

/* ── Confirm dialog ─────────────────────────────────────────── */
.confirm-modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 1200;
  display: flex;
  align-items: center;
  justify-content: center;
  background: rgba(2, 6, 23, 0.55);
  backdrop-filter: blur(2px);
}

.confirm-modal {
  width: min(420px, calc(100vw - 32px));
  /* --surface não existe nos temas: o fundo caía sempre no azul-escuro de reserva, e no tema claro o
     título (cor escura do tema) ficava invisível sobre ele. Usa as variáveis do tema. */
  background: var(--bg-card);
  border: 1px solid var(--border-color);
  border-radius: 12px;
  box-shadow: 0 18px 50px rgba(0, 0, 0, 0.45);
  padding: 16px;
  color: var(--text-primary);
}

.confirm-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}

.confirm-modal-header strong {
  font-size: 15px;
}

.confirm-modal-body {
  margin: 0 0 16px;
  color: var(--text-secondary);
  font-size: 13px;
  line-height: 1.45;
  word-break: break-word;
}

.confirm-modal-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.confirm-modal-actions .confirm-danger {
  background: rgba(239, 68, 68, 0.14);
  /* vermelho que se mistura com a cor do texto do tema: escuro no tema claro, claro nos temas escuros */
  color: color-mix(in srgb, #ef4444 72%, var(--text-primary));
  border-color: rgba(239, 68, 68, 0.4);
}

.api-indicator {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  margin-left: 6px;
  padding: 1px 7px;
  border-radius: 999px;
  font-size: 11px;
  font-weight: 700;
  color: #d97757;
  background: rgba(217, 119, 87, 0.15);
  border: 1px solid rgba(217, 119, 87, 0.45);
}
</style>
