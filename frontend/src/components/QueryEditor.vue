<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import type { editor, IDisposable } from 'monaco-editor'
import { format as formatSql } from 'sql-formatter'
import { sqlStatement } from './sqlStatement'

const props = defineProps<{
  modelValue: string
  tabId: string
  databases: string[]
  tables: string[]
  columns: () => string[]
  activeDatabase: string
}>()
const emit = defineEmits<{
  'update:modelValue': [text: string]
  run: []
}>()

const host = ref<HTMLDivElement>()
const fallback = ref<HTMLTextAreaElement>()
const ready = ref(false)
const warning = ref('')
let disposed = false
let engine: typeof import('./monacoSql') | undefined
let pane: editor.IStandaloneCodeEditor | undefined
let currentId: string | undefined
let completions: IDisposable | undefined

// 标签页共用编辑器视图，各自持有文本模型、撤销历史、选区和滚动位置。
const tabs = new Map<
  string,
  {
    model: editor.ITextModel
    view?: editor.ICodeEditorViewState | null
  }
>()

function syncTab() {
  if (!pane || !engine) return
  const id = props.tabId
  if (currentId !== id) {
    const previous = currentId && tabs.get(currentId)
    if (previous) previous.view = pane.saveViewState()
    let next = tabs.get(id)
    if (!next) {
      next = { model: engine.createModel(props.modelValue) }
      tabs.set(id, next)
    }
    currentId = id
    pane.setModel(next.model)
    if (next.view) pane.restoreViewState(next.view)
  }
  if (pane.getValue() !== props.modelValue) pane.setValue(props.modelValue)
}

watch([() => props.tabId, () => props.modelValue], syncTab)

function disposeTab(id: string) {
  if (id === currentId) {
    pane?.setModel(null)
    currentId = undefined
  }
  tabs.get(id)?.model.dispose()
  tabs.delete(id)
}

function focus() {
  if (pane) pane.focus()
  else fallback.value?.focus()
}

function statement(): string {
  const model = pane?.getModel()
  const range = pane?.getSelection()
  if (model && range) {
    return sqlStatement(
      model.getValue(),
      model.getOffsetAt(range.getPosition()),
      model.getValueInRange(range),
    )
  }
  const area = fallback.value
  if (!area) return sqlStatement(props.modelValue, 0)
  return sqlStatement(
    area.value,
    area.selectionEnd,
    area.value.slice(area.selectionStart, area.selectionEnd),
  )
}

function replace(text: string, wholeDocument = false) {
  const model = pane?.getModel()
  const range = wholeDocument ? model?.getFullModelRange() : pane?.getSelection()
  if (pane && range) {
    pane.pushUndoStop()
    pane.executeEdits('archery', [{ range, text, forceMoveMarkers: true }])
    pane.pushUndoStop()
    const position = pane.getPosition()
    if (position) pane.revealPositionInCenterIfOutsideViewport(position)
  } else if (fallback.value) {
    const area = fallback.value
    if (wholeDocument) area.select()
    area.setRangeText(text, area.selectionStart, area.selectionEnd, 'end')
    emit('update:modelValue', area.value)
  }
  focus()
}

function insert(text: string) {
  replace(text)
}

function format() {
  const range = pane?.getSelection()
  const area = fallback.value
  const selected = range
    ? pane?.getModel()?.getValueInRange(range)
    : area?.value.slice(area.selectionStart, area.selectionEnd)
  const text = selected || pane?.getValue() || props.modelValue
  if (!text.trim()) return
  let formatted: string
  try {
    formatted = formatSql(text, { language: 'mysql', keywordCase: 'upper', tabWidth: 2 })
  } catch {
    throw new Error('无法格式化，请检查所选 SQL 的语法是否完整')
  }
  replace(formatted, !selected)
}

function formatShortcut() {
  try {
    format()
  } catch (error) {
    warning.value = (error as Error).message
  }
}

onMounted(async () => {
  // 编辑器异步载入期间仍允许输入。全程从应用内加载资源，不访问 CDN。
  try {
    engine = await import('./monacoSql')
    if (disposed || !host.value) return
    const area = fallback.value
    const hadFocus = area && document.activeElement === area
    pane = engine.createEditor(host.value, () => emit('run'), formatShortcut)
    syncTab()
    completions = engine.complete(pane, props)
    pane.onDidChangeModelContent(() => {
      if (pane && currentId === props.tabId) {
        const value = pane.getValue()
        if (value !== props.modelValue) emit('update:modelValue', value)
      }
    })
    if (area && hadFocus) {
      const model = pane.getModel()!
      const start = model.getPositionAt(area.selectionStart)
      const end = model.getPositionAt(area.selectionEnd)
      pane.setSelection({
        startLineNumber: start.lineNumber,
        startColumn: start.column,
        endLineNumber: end.lineNumber,
        endColumn: end.column,
      })
      pane.focus()
    }
    ready.value = true
  } catch {
    disposeEditor()
    warning.value = '代码编辑器加载失败，已切换为纯文本编辑'
  }
})

function disposeEditor() {
  completions?.dispose()
  completions = undefined
  currentId = undefined
  pane?.dispose()
  pane = undefined
  for (const { model } of tabs.values()) model.dispose()
  tabs.clear()
}

onBeforeUnmount(() => {
  disposed = true
  disposeEditor()
})

defineExpose({ statement, insert, focus, format, disposeTab })
</script>

<template>
  <div class="query-editor">
    <div ref="host" class="editor-host"></div>
    <textarea
      v-if="!ready"
      :key="tabId"
      ref="fallback"
      :value="modelValue"
      spellcheck="false"
      aria-label="SQL 查询编辑器"
      placeholder="输入 SQL，或从左侧选择数据表"
      @input="emit('update:modelValue', ($event.target as HTMLTextAreaElement).value)"
      @keydown.ctrl.enter.prevent="emit('run')"
      @keydown.meta.enter.prevent="emit('run')"
      @keydown.alt.shift.f.prevent="formatShortcut"
    />
    <button v-if="warning" type="button" class="editor-hint" @click="warning = ''">
      {{ warning }}　×
    </button>
  </div>
</template>

<style scoped>
.query-editor {
  position: relative;
  width: 100%;
  height: 100%;
  min-width: 0;
  min-height: 0;
  background: white;
}
.editor-host,
textarea {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
}
textarea {
  box-sizing: border-box;
  padding: 12px 16px;
  resize: none;
  color: #24334e;
  font:
    14px/23px Consolas,
    Menlo,
    monospace;
  background: white;
  border: none;
  outline: none;
}
.editor-hint {
  position: absolute;
  bottom: 12px;
  right: 12px;
  padding: 5px 10px;
  border-radius: 5px;
  border: 1px solid #efdaa8;
  background: #fff8e7;
  color: #785414;
  font-size: 12px;
  cursor: pointer;
}
</style>
