<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Download, X, FileSpreadsheet, FileText, Search, AlertCircle } from '@lucide/vue'
import { api, message, type Reply, type ExportRequest } from '../bridge'
import { defaultScope, filename, checkPlan } from '../stores/exports'
import type { ExportView } from '../stores/selection'

const props = defineProps<{
  watermark?: boolean
  view: ExportView
  tabId: string
  reply: Reply
  base: string
}>()
const emit = defineEmits<{ close: []; queued: [] }>()
const { view, reply } = props
const scope = ref(defaultScope(view))
const choices = [
  { key: 'selected', label: '已勾选', count: view.selected },
  { key: 'filtered', label: '当前筛选', count: view.hasFilter ? view.filtered : 0 },
  { key: 'all', label: '本次全部', count: view.total },
] as const
const count = computed(() => (scope.value === 'all' ? view.total : view[scope.value]))
const cols = reply.data.columns.map((label, id) => ({ id, label }))
const chosen = ref(new Set(cols.map((c) => c.id)))
const search = ref('')
const matching = computed(() =>
  cols.filter((c) => c.label.toLowerCase().includes(search.value.trim().toLowerCase())),
)
function changeColumns(action: 'select' | 'invert' | 'clear') {
  const next = new Set(chosen.value)
  for (const c of matching.value) {
    if (action === 'clear' || (action === 'invert' && next.has(c.id))) next.delete(c.id)
    else next.add(c.id)
  }
  chosen.value = next
}
const format = ref<ExportRequest['format']>('csv')
const header = ref(true),
  sorted = ref(view.hasSort),
  split = ref(count.value > 100000)
const name = ref(filename(props.base)),
  size = ref(100000)
const partSize = computed(() => (split.value ? size.value : 0))
const parts = computed(() => (partSize.value > 0 ? Math.ceil(count.value / partSize.value) : 1))
const saving = ref(false),
  error = ref('')
const reason = computed(() => {
  if (split.value && size.value < 1) return '请输入每个文件的数据行数'
  return (
    reply.exportReason ||
    checkPlan(name.value, count.value, chosen.value.size, partSize.value, format.value, header.value)
  )
})
function escape(e: KeyboardEvent) {
  if (e.key === 'Escape' && !saving.value) emit('close')
}
onMounted(() => window.addEventListener('keydown', escape))
onBeforeUnmount(() => window.removeEventListener('keydown', escape))
async function submit() {
  if (reason.value || saving.value) return
  saving.value = true
  error.value = ''
  try {
    const rowIds = view.indices(scope.value, sorted.value)
    if ((rowIds?.length ?? view.total) !== count.value || (scope.value !== 'all' && rowIds === null))
      throw new Error('结果范围发生变化，请重新选择')
    const id = await api().StartExport(props.tabId, reply.id, {
      name: name.value.trim(),
      format: format.value,
      scope: scope.value,
      rowIds,
      columnIds: cols.filter((c) => chosen.value.has(c.id)).map((c) => c.id),
      noHeader: !header.value,
      partSize: partSize.value,
    })
    if (id) emit('queued')
  } catch (e) {
    error.value = message(e)
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <div class="overlay">
    <section class="modal export-dialog" role="dialog" aria-label="导出查询结果" aria-modal="true">
      <header>
        <span class="row"><Download />导出查询结果</span
        ><button class="icon" title="关闭" @click="emit('close')" :disabled="saving"><X /></button>
      </header>
      <div class="body">
        <fieldset :disabled="saving">
          <div class="group">
            <b>导出范围</b>
            <div class="opts">
              <label
                v-for="opt of choices"
                :key="opt.key"
                :class="{ on: scope === opt.key, off: !opt.count }"
              >
                <input type="radio" v-model="scope" :value="opt.key" :disabled="!opt.count" />
                {{ opt.label
                }}<strong>{{
                  opt.key === 'filtered' && !view.hasFilter ? '—' : opt.count.toLocaleString()
                }}</strong>
              </label>
            </div>
            <div class="attention row" v-if="scope === 'selected' && view.hidden">
              <AlertCircle />勾选范围含 {{ view.hidden }} 行被当前搜索隐藏的记录
            </div>
            <div class="muted">
              只保存本次已返回的结果。如需分批查询更多行，请用编辑器的“后台导出 CSV”。{{
                reply.data.masked ? '保留服务端脱敏。' : ''
              }}
            </div>
          </div>
          <div class="group">
            <div class="row">
              <b>导出字段</b><span class="muted">{{ chosen.size }} / {{ cols.length }}</span>
              <div class="grow"></div>
              <div class="control-search field-search">
                <Search /><input v-model="search" placeholder="搜索字段" />
              </div>
              <button class="textbtn" :disabled="!matching.length" @click="changeColumns('select')">
                {{ search.trim() ? '全选匹配' : '全选' }}
              </button>
              <button class="textbtn" :disabled="!matching.length" @click="changeColumns('invert')">
                反选
              </button>
              <button class="textbtn" :disabled="!matching.length" @click="changeColumns('clear')">
                清空
              </button>
            </div>
            <div class="fields">
              <label
                class="row"
                v-for="col in matching"
                :key="col.id"
                :title="col.label + ' · 第 ' + (col.id + 1) + ' 列'"
              >
                <input type="checkbox" v-model="chosen" :value="col.id" /><span class="truncate">{{
                  col.label || '第 ' + (col.id + 1) + ' 列'
                }}</span>
              </label>
              <div v-if="!matching.length" class="muted">未找到字段</div>
            </div>
          </div>
          <div class="group">
            <b>文件格式</b>
            <div class="opts formats">
              <label :class="{ on: format === 'xlsx' }">
                <input type="radio" v-model="format" value="xlsx" /><FileSpreadsheet />Excel 工作簿
                <small>.xlsx</small>
              </label>
              <label :class="{ on: format === 'csv' }">
                <input type="radio" v-model="format" value="csv" /><FileText />CSV 文件 <small>.csv</small
                ><span class="muted">适合大结果</span>
              </label>
            </div>
            <div class="muted">
              {{
                format === 'xlsx'
                  ? '以文本保存长编号和前导零。'
                  : 'UTF-8 编码，疑似公式加安全前缀。Excel 可能自动转换长编号。'
              }}空值 NULL 写作 \N。
              <span v-if="watermark">{{
                format === 'xlsx'
                  ? '背景水印含姓名（如有）、账号和时间。'
                  : '隐形水印保留原有字段，另存可能丢失。'
              }}</span>
            </div>
          </div>
          <div class="row settings">
            <label class="row"><input type="checkbox" v-model="header" />包含表头</label>
            <label class="row" :class="{ off: !view.hasSort }"
              ><input type="checkbox" :disabled="!view.hasSort" v-model="sorted" />沿用网格排序</label
            >
            <label class="row"><input type="checkbox" v-model="split" />分文件</label>
            <label class="row" v-if="split"
              >每份<input
                class="field"
                aria-label="每个文件的行数"
                v-model.number="size"
                type="number"
                min="1"
                step="1"
              />行</label
            >
          </div>
          <div class="row file">
            <b>文件名</b
            ><input
              v-model="name"
              class="field grow"
              aria-label="文件名"
              maxlength="72"
              @keydown.enter.prevent="submit"
            /><span class="muted">.{{ format }}</span>
          </div>
          <div v-if="parts > 1" class="muted remark">
            在所选位置新建 {{ name.trim() }}_parts 文件夹，分文件编号从 001 开始。
          </div>
          <div class="attention row" v-if="reason || error" role="alert">
            <AlertCircle />{{ reason || error }}
          </div>
        </fieldset>
      </div>
      <footer>
        <div class="grow summary">
          <b>{{ count.toLocaleString() }}</b> 行 × <b>{{ chosen.size }}</b> 列　·　{{
            parts.toLocaleString()
          }}
          个文件
        </div>
        <button class="ghost" :disabled="saving" @click="emit('close')">取消</button>
        <button class="primary" :disabled="saving || !!reason" @click="submit">
          <Download />{{ saving ? '等待选择位置…' : parts > 1 ? '选择文件夹并导出' : '选择位置并导出' }}
        </button>
      </footer>
    </section>
  </div>
</template>
<style scoped>
.export-dialog {
  width: min(680px, 93vw);
  max-height: 94vh;
}
.export-dialog .body {
  padding: 16px 22px;
}
.group + .group,
.settings,
.file {
  margin-top: 14px;
}
.opts {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
  margin: 7px 0;
}
.opts label {
  display: flex;
  align-items: center;
  gap: 8px;
  border: 1px solid var(--line);
  border-radius: 7px;
  padding: 10px 12px;
}
label {
  cursor: pointer;
  min-width: 0;
}
.opts .on {
  color: var(--blue);
  background: #f2f7ff;
  border-color: #81a9f2;
}
.opts strong,
.opts .muted {
  margin-left: auto;
}
.opts small {
  font-size: 12px;
}
.off {
  opacity: 0.5;
  cursor: not-allowed;
}
input[type='checkbox'],
input[type='radio'] {
  accent-color: var(--blue);
  height: 15px;
  width: 15px;
  margin: 0;
  flex-shrink: 0;
}
.formats {
  grid-template-columns: 1fr 1fr;
}
.formats label:first-child svg {
  color: #168165;
}
.fields {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  max-height: 116px;
  overflow: auto;
  gap: 8px 12px;
  border: 1px solid var(--line);
  border-radius: 7px;
  padding: 12px;
  margin-top: 6px;
  background: #f9fbff;
}
.field-search {
  width: 152px;
  height: 29px;
}
.settings {
  gap: 20px;
  min-height: 32px;
}
.settings .field {
  width: 108px;
  min-height: 30px;
  padding: 4px 8px;
}
.remark,
.attention {
  margin-top: 7px;
  overflow-wrap: anywhere;
}
.attention {
  color: #9b530c;
  font-size: 12px;
}
.summary b {
  color: var(--blue);
  font-variant-numeric: tabular-nums;
}
.export-dialog footer {
  background: #fafbfe;
}
</style>
