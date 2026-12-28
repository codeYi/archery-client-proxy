<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Check, Copy, KeyRound, RotateCw, Table2, X } from '@lucide/vue'
import { api } from '../bridge'
import { descriptionCacheSeconds, type useDescriptions } from '../stores/descriptions'
import { tableDefinition } from './tableDefinition'

import ScreenWatermark from './ScreenWatermark.vue'
const props = defineProps<{
  instance: string
  database: string
  table: string
  watermarkUser?: string
  describe?: ReturnType<typeof useDescriptions>['describe']
}>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement>()
const raw = ref<HTMLElement>()
const ddl = ref('')
const loading = ref(false)
const error = ref('')
const copied = ref('')
const tab = ref<'fields' | 'indexes' | 'ddl'>('fields')
const info = computed(() => tableDefinition(ddl.value))
let request = 0
let timer: ReturnType<typeof setTimeout> | undefined

async function load(force = false) {
  const id = ++request
  clearTimeout(timer)
  loading.value = true
  ddl.value = error.value = copied.value = ''
  try {
    const { instance, database, table } = props
    const text = props.describe
      ? await props.describe(instance, database, table, force)
      : await api().Describe(instance, database, table)
    if (id !== request) return
    if (!text?.trim()) throw new Error('未返回表结构')
    ddl.value = text
    if (!info.value) tab.value = 'ddl'
    else if (!force) tab.value = 'fields'
  } catch (err) {
    if (id === request) error.value = err instanceof Error ? err.message : String(err)
  } finally {
    if (id === request) loading.value = false
  }
}

async function copy() {
  const id = request
  try {
    await navigator.clipboard.writeText(ddl.value)
    if (id !== request) return
    copied.value = '已复制'
  } catch {
    if (id !== request) return
    tab.value = 'ddl'
    await nextTick()
    if (!raw.value) return
    const range = document.createRange()
    range.selectNodeContents(raw.value)
    const selection = window.getSelection()
    selection?.removeAllRanges()
    selection?.addRange(range)
    copied.value = '已选中，请手动复制'
  }
  clearTimeout(timer)
  timer = setTimeout(() => {
    copied.value = ''
  }, 2600)
}

watch(
  () => [props.instance, props.database, props.table, props.describe],
  () => load(),
  { immediate: true },
)
onMounted(() => {
  if (dialog.value?.showModal) dialog.value.showModal()
  else dialog.value?.setAttribute('open', '')
})
onBeforeUnmount(() => {
  request++
  clearTimeout(timer)
  dialog.value?.close?.()
})
</script>

<template>
  <Teleport to="body">
    <dialog
      ref="dialog"
      class="table-info"
      aria-label="表结构"
      @cancel.prevent="emit('close')"
      @click.self="emit('close')"
      @keydown.stop
      @keydown.esc.prevent="emit('close')"
    >
      <ScreenWatermark v-if="watermarkUser" :user="watermarkUser" />
      <div class="info-panel">
        <div class="info-heading">
          <div class="info-symbol"><Table2 :size="20" /></div>
          <div class="info-heading-text">
            <h2 :title="table">{{ table }}</h2>
            <p>{{ instance }} / {{ database }}</p>
          </div>
          <div class="refresh-info">
            <span v-if="describe">表结构最多缓存 {{ descriptionCacheSeconds }} 秒</span>
            <button
              type="button"
              aria-label="刷新表结构"
              title="从服务端重新读取表结构"
              :disabled="loading"
              @click="load(true)"
            >
              <RotateCw :size="14" />刷新
            </button>
          </div>
          <button class="close-info" type="button" aria-label="关闭表结构" @click="emit('close')">
            <X :size="18" />
          </button>
        </div>
        <div v-if="loading" class="info-notice" role="status">正在读取表结构…</div>
        <div v-else-if="error" class="info-notice" role="alert">
          {{ error }}
          <button type="button" class="copy-ddl" @click="load(true)"><RotateCw :size="14" />重试</button>
        </div>
        <template v-else>
          <div class="info-tabs">
            <template v-if="info">
              <button type="button" :aria-pressed="tab === 'fields'" @click="tab = 'fields'">
                字段 <span>{{ info.fields.length }}</span>
              </button>
              <button type="button" :aria-pressed="tab === 'indexes'" @click="tab = 'indexes'">
                索引 <span>{{ info.indexes.length }}</span>
              </button>
            </template>
            <button type="button" :aria-pressed="tab === 'ddl'" @click="tab = 'ddl'">原始 DDL</button>
            <button type="button" class="copy-ddl" @click="copy">
              <Check v-if="copied === '已复制'" :size="14" /><Copy v-else :size="14" />
              {{ copied || '复制 DDL' }}
            </button>
          </div>
          <div :key="tab" class="info-body">
            <table v-if="info && tab === 'fields'">
              <thead>
                <tr>
                  <th>字段名</th>
                  <th>类型</th>
                  <th>允许空值</th>
                  <th>默认值</th>
                  <th>注释</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="field in info.fields" :key="field.name">
                  <td>
                    <code>{{ field.name }}</code>
                    <span v-if="field.primary" title="主键" aria-label="主键" class="field-key"
                      ><KeyRound :size="13"
                    /></span>
                    <span v-if="field.auto" class="info-tag">自增</span>
                  </td>
                  <td>
                    <code>{{ field.type }}</code>
                  </td>
                  <td>{{ field.nullable ? '是' : '否' }}</td>
                  <td>
                    <code>{{ field.defaultValue ?? '—' }}</code>
                  </td>
                  <td>{{ field.comment || '—' }}</td>
                </tr>
              </tbody>
            </table>
            <template v-else-if="info && tab === 'indexes'">
              <table v-if="info.indexes.length">
                <thead>
                  <tr>
                    <th>索引名</th>
                    <th>类型</th>
                    <th>字段或表达式</th>
                    <th>索引方法</th>
                    <th>注释</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="index in info.indexes" :key="index.name">
                    <td>
                      <code>{{ index.name }}</code>
                    </td>
                    <td>{{ index.kind }}</td>
                    <td>
                      <code>{{ index.columns }}</code>
                    </td>
                    <td>{{ index.method ?? '—' }}</td>
                    <td>{{ index.comment || '—' }}</td>
                  </tr>
                </tbody>
              </table>
              <div v-else class="info-notice">未在定义中找到索引</div>
            </template>
            <template v-else>
              <p v-if="!info" class="info-fallback">无法提取字段和索引，已显示服务端返回的原始定义。</p>
              <pre ref="raw">{{ ddl }}</pre>
            </template>
          </div>
        </template>
      </div>
    </dialog>
  </Teleport>
</template>

<style scoped>
.table-info {
  position: fixed;
  inset: 0;
  width: min(820px, 94vw);
  max-height: 80vh;
  padding: 0;
  margin: auto;
  color: #253750;
  background: #fff;
  border: none;
  border-radius: 12px;
  box-shadow: 0 20px 80px #0f203a40;
  font:
    13px/1.5 'Segoe UI',
    'PingFang SC',
    'Microsoft YaHei',
    sans-serif;
}
.table-info::backdrop {
  background: rgb(17 31 52 / 34%);
}
.info-panel {
  display: flex;
  flex-direction: column;
  max-height: 80vh;
}
.info-heading,
.info-tabs,
.refresh-info,
button,
.info-notice,
.info-symbol {
  display: flex;
  align-items: center;
  gap: 8px;
}
.info-heading {
  padding: 19px 22px 10px;
  gap: 12px;
}
.info-symbol {
  flex: none;
  width: 38px;
  height: 38px;
  justify-content: center;
  border-radius: 9px;
  color: #235cce;
  background: #edf4ff;
}
.info-heading-text {
  min-width: 0;
}
h2,
p {
  margin: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
h2 {
  font-size: 16px;
  font-weight: 650;
}
p {
  font-size: 12px;
  color: #6a7b93;
}
button {
  color: #53657d;
  background: transparent;
  border: none;
  padding: 6px;
  border-radius: 6px;
  cursor: pointer;
  font: inherit;
}
button:enabled:hover {
  color: #235cce;
  background: #f2f6fd;
}
.refresh-info {
  flex: none;
  margin-left: auto;
  font-size: 12px;
  color: #6a7b93;
}
.refresh-info button:disabled {
  opacity: 0.55;
  cursor: wait;
}
.info-tabs {
  flex-wrap: wrap;
  padding: 0 22px;
  gap: 20px;
  border-bottom: 1px solid #e0e7f0;
}
.info-tabs button[aria-pressed] {
  height: 43px;
  border-bottom: 2px solid transparent;
  border-radius: 0;
  padding: 0 3px;
}
.info-tabs button[aria-pressed='true'] {
  color: #235cce;
  font-weight: 600;
  border-color: #235cce;
}
.info-tabs span,
.info-tag {
  background: #edf2fa;
  border-radius: 4px;
  font-size: 11px;
  padding: 0 5px;
}
.copy-ddl {
  margin-left: auto;
  padding: 5px 10px;
  border: 1px solid #dbe3ed;
  font-size: 12px;
}
.info-notice {
  flex-direction: column;
  justify-content: center;
  min-height: 165px;
  padding: 24px;
  color: #65758e;
  overflow-wrap: anywhere;
}
.info-notice button {
  margin: 5px 0 0;
}
.info-body {
  overflow: auto;
  min-height: 170px;
  user-select: text;
  -webkit-user-select: text;
}
table {
  width: 100%;
  text-align: left;
  border-spacing: 0;
  font-size: 13px;
}
th,
td {
  padding: 11px 14px;
  border-bottom: 1px solid #ebeff5;
}
th {
  position: sticky;
  top: 0;
  color: #52647d;
  background: #f6f8fc;
  white-space: nowrap;
  font-size: 12px;
  font-weight: 600;
}
td {
  max-width: 320px;
  overflow-wrap: anywhere;
}
tr:hover td {
  background: #f8faff;
}
tr:last-child td {
  border-bottom: none;
}
th:first-child,
td:first-child {
  padding-left: 22px;
}
.field-key,
.info-tag {
  margin-left: 6px;
  display: inline-flex;
  vertical-align: middle;
}
.field-key {
  color: #ac720c;
}
.field-key svg {
  width: 13px;
  height: 13px;
}
.info-tag {
  color: #416195;
}
code,
pre {
  font:
    13px/1.7 'Cascadia Mono',
    Consolas,
    Menlo,
    monospace;
}
pre {
  padding: 18px 22px;
  margin: 0;
}
.info-fallback {
  padding: 10px 22px;
  background: #fff8e9;
  color: #785414;
  white-space: normal;
}
</style>
