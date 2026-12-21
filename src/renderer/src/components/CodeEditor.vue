<template>
  <div class="code-editor" :style="{ '--editor-rows': rows }">
    <div class="code-editor-gutter" aria-hidden="true">
      <div ref="gutterRef" class="code-editor-gutter-inner">
        <span v-for="n in lineCount" :key="n">{{ n }}</span>
      </div>
    </div>
    <div ref="scrollRef" class="code-editor-scroll" @scroll="syncGutter">
      <div class="code-editor-stack">
        <pre class="code-editor-highlight" aria-hidden="true" v-html="highlighted"></pre>
        <textarea
          class="code-editor-input"
          :value="modelValue"
          spellcheck="false"
          autocapitalize="off"
          autocomplete="off"
          wrap="off"
          :aria-label="ariaLabel"
          @input="onInput"
          @keydown="onKeydown"
        ></textarea>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
// Editor de código leve (estilo VS Code, tema escuro): números de linha, colorização de JavaScript,
// Tab insere 2 espaços e Enter mantém a indentação. É um <textarea> transparente por cima de um
// <pre> colorido; os dois usam exatamente a mesma fonte e o mesmo espaçamento.
import { computed, ref } from 'vue'
import { highlightJs } from '../utils/highlight-js'

const props = withDefaults(defineProps<{ modelValue: string; rows?: number; ariaLabel?: string }>(), {
  rows: 18,
  ariaLabel: 'Editor de código',
})
const emit = defineEmits<{ (e: 'update:modelValue', value: string): void }>()

const scrollRef = ref<HTMLElement | null>(null)
const gutterRef = ref<HTMLElement | null>(null)

// O \n no fim evita que a última linha vazia "desapareça" do <pre> e desalinhe a caixa.
const highlighted = computed(() => `${highlightJs(props.modelValue)}\n`)
const lineCount = computed(() => props.modelValue.split('\n').length)

function syncGutter(): void {
  if (gutterRef.value && scrollRef.value) {
    gutterRef.value.style.transform = `translateY(${-scrollRef.value.scrollTop}px)`
  }
}

function onInput(event: Event): void {
  emit('update:modelValue', (event.target as HTMLTextAreaElement).value)
}

function replaceSelection(textarea: HTMLTextAreaElement, text: string, caretOffset = text.length): void {
  const { selectionStart, selectionEnd, value } = textarea
  const next = value.slice(0, selectionStart) + text + value.slice(selectionEnd)
  emit('update:modelValue', next)
  const caret = selectionStart + caretOffset
  // espera o Vue aplicar o novo valor antes de posicionar o cursor
  requestAnimationFrame(() => textarea.setSelectionRange(caret, caret))
}

function onKeydown(event: KeyboardEvent): void {
  const textarea = event.target as HTMLTextAreaElement
  if (event.key === 'Tab' && !event.shiftKey) {
    event.preventDefault()
    replaceSelection(textarea, '  ')
    return
  }
  if (event.key === 'Enter') {
    event.preventDefault()
    const before = textarea.value.slice(0, textarea.selectionStart)
    const line = before.slice(before.lastIndexOf('\n') + 1)
    const indent = line.match(/^\s*/)?.[0] ?? ''
    // depois de "{" abre um nível a mais
    const extra = /[{([]\s*$/.test(line) ? '  ' : ''
    replaceSelection(textarea, `\n${indent}${extra}`)
  }
}
</script>

<style scoped>
.code-editor {
  --editor-bg: #1e1e1e;
  --editor-fg: #d4d4d4;
  --editor-line: 20px;
  display: flex;
  height: calc(var(--editor-rows) * var(--editor-line) + 16px);
  min-height: 160px;
  border: 1px solid #333;
  border-radius: 8px;
  overflow: hidden;
  background: var(--editor-bg);
  color: var(--editor-fg);
  font-family: 'JetBrains Mono', 'SF Mono', Menlo, Consolas, monospace;
  font-size: 12.5px;
  line-height: var(--editor-line);
  resize: vertical;
}

.code-editor-gutter {
  flex: 0 0 auto;
  min-width: 44px;
  overflow: hidden;
  padding: 8px 8px 0;
  background: #1a1a1a;
  color: #6e7681;
  text-align: right;
  user-select: none;
  border-right: 1px solid #2a2a2a;
}

.code-editor-gutter-inner span {
  display: block;
  height: var(--editor-line);
}

.code-editor-scroll {
  position: relative;
  flex: 1 1 auto;
  overflow: auto;
}

.code-editor-stack {
  position: relative;
  min-width: 100%;
  width: max-content;
  min-height: 100%;
}

.code-editor-highlight,
.code-editor-input {
  margin: 0;
  padding: 8px 12px;
  border: 0;
  font: inherit;
  line-height: var(--editor-line);
  letter-spacing: 0;
  white-space: pre;
  tab-size: 2;
}

.code-editor-highlight {
  pointer-events: none;
  min-height: 100%;
  color: var(--editor-fg);
}

.code-editor-input {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  resize: none;
  overflow: hidden;
  outline: none;
  background: transparent;
  color: transparent;
  caret-color: #fff;
}

.code-editor-input::selection {
  background: rgba(38, 79, 120, 0.7);
  color: transparent;
}

.code-editor-highlight :deep(.tok-comment) { color: #6a9955; font-style: italic; }
.code-editor-highlight :deep(.tok-string) { color: #ce9178; }
.code-editor-highlight :deep(.tok-regex) { color: #d16969; }
.code-editor-highlight :deep(.tok-number) { color: #b5cea8; }
.code-editor-highlight :deep(.tok-keyword) { color: #c586c0; }
.code-editor-highlight :deep(.tok-literal) { color: #569cd6; }
.code-editor-highlight :deep(.tok-function) { color: #dcdcaa; }
.code-editor-highlight :deep(.tok-builtin) { color: #4fc1ff; }
</style>
