<template>
  <div
    ref="viewportRef"
    class="virtual-rows"
    :style="{ maxHeight }"
    :data-virtual-count="items.length"
    :data-virtual-end="endIndex"
    @scroll="onScroll"
  >
    <div :style="{ height: `${topSpacer}px` }"></div>
    <div
      v-for="(item, index) in visibleItems"
      :key="getKey(item, startIndex + index)"
      class="virtual-row-shell"
    >
      <slot :item="item" :index="startIndex + index"></slot>
    </div>
    <div :style="{ height: `${bottomSpacer}px` }"></div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { virtualRange } from '../utils/virtual-window'

const props = withDefaults(defineProps<{
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  items: any[]
  itemHeight?: number
  overscan?: number
  maxHeight?: string
  keyField?: string
}>(), {
  itemHeight: 34,
  overscan: 8,
  maxHeight: '420px',
  keyField: 'key',
})

const viewportRef = ref<HTMLElement | null>(null)
const scrollTop = ref(0)
// 0 até o layout existir. Antes o computed lia clientHeight uma vez (às vezes 0)
// e nunca mais: a janela ficava nos primeiros itens e o resto não aparecia,
// porque o scroll do pai não passava por este onScroll.
const viewportHeight = ref(0)
let resizeObserver: ResizeObserver | null = null

onMounted(() => {
  const element = viewportRef.value
  if (!element) return
  const measure = (): void => {
    viewportHeight.value = element.clientHeight
  }
  measure()
  if (typeof ResizeObserver !== 'undefined') {
    resizeObserver = new ResizeObserver(measure)
    resizeObserver.observe(element)
  }
})

onUnmounted(() => {
  resizeObserver?.disconnect()
  resizeObserver = null
})

const slice = computed(() => virtualRange(
  scrollTop.value,
  // Enquanto a altura real não chegou, usa um viewport folgado em vez de 0.
  // Altura 0 montava só o overscan e o restante sumia atrás do overflow hidden.
  viewportHeight.value || 800,
  props.itemHeight,
  props.items.length,
  props.overscan,
))
const startIndex = computed(() => slice.value.start)
const endIndex = computed(() => slice.value.end)
const visibleItems = computed(() => props.items.slice(startIndex.value, endIndex.value))
const topSpacer = computed(() => slice.value.top)
const bottomSpacer = computed(() => slice.value.bottom)

function onScroll(): void {
  scrollTop.value = viewportRef.value?.scrollTop ?? 0
}

// eslint-disable-next-line @typescript-eslint/no-explicit-any
function getKey(item: any, fallbackIndex: number): string | number {
  if (item && typeof item === 'object' && props.keyField in item) {
    return String(item[props.keyField] ?? fallbackIndex)
  }
  return fallbackIndex
}
</script>

<style scoped>
.virtual-rows {
  overflow-y: auto;
  min-height: 0;
}
</style>
