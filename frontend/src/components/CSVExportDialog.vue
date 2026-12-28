<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { AlertCircle, Database, FileDown, X } from '@lucide/vue'
import { api, message, type Query } from '../bridge'
import { checkCSVPlan, filename } from '../stores/exports'

const props = defineProps<{ query: Query; base: string; watermark?: boolean }>()
const emit = defineEmits<{ close: []; queued: [] }>()
const name = ref(filename(props.base))
const batchSize = ref(1000)
const maxRows = ref(100000)
const saving = ref(false)
const error = ref('')
const reason = computed(() => checkCSVPlan(name.value, batchSize.value, maxRows.value))

function escape(e: KeyboardEvent) {
  if (e.key === 'Escape' && !saving.value) emit('close')
}
onMounted(() => window.addEventListener('keydown', escape))
onBeforeUnmount(() => window.removeEventListener('keydown', escape))

async function submit() {
  if (saving.value || reason.value) return
  saving.value = true
  error.value = ''
  try {
    const id = await api().StartCSVExport(props.query, name.value.trim(), batchSize.value, maxRows.value)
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
    <form
      class="modal csv-dialog"
      role="dialog"
      aria-label="后台导出 CSV"
      aria-modal="true"
      @submit.prevent="submit"
    >
      <header>
        <span class="row"><FileDown />后台导出 CSV</span>
        <button type="button" class="icon" title="关闭" :disabled="saving" @click="emit('close')">
          <X />
        </button>
      </header>
      <div class="body">
        <div class="row source">
          <Database /><b>{{ query.instance }} / {{ query.database }}</b>
        </div>
        <pre tabindex="0" aria-label="待导出的 SQL">{{ query.sql }}</pre>
        <p>保留 SQL 的 LIMIT 和 OFFSET。预览行数、搜索和勾选不影响后台导出。</p>
        <div class="row warning">
          <AlertCircle />
          <span
            >外层必须有 WHERE 筛选和 ORDER BY
            排序。建议在查询字段和排序中都包含唯一键。导出期间数据变化可能导致漏行或重复。</span
          >
        </div>
        <fieldset :disabled="saving">
          <div class="limits">
            <label>
              <b>导出上限</b><span class="muted">1–10,000,000 行</span>
              <input
                class="field"
                v-model.number="maxRows"
                type="number"
                aria-label="导出上限"
                min="1"
                max="10000000"
                step="1"
                required
              />
            </label>
            <label>
              <b>每批行数</b><span class="muted">1–5,000 行</span>
              <input
                class="field"
                v-model.number="batchSize"
                type="number"
                aria-label="每批行数"
                min="1"
                max="5000"
                step="1"
                required
              />
            </label>
          </div>
          <div class="muted">
            为判断是否还有数据，最多额外读取一行，仍遵守 SQL 的 LIMIT。超出上限的行不会写入文件。
          </div>
          <label class="row filename">
            <b>文件名</b>
            <input class="field grow" v-model="name" aria-label="文件名" maxlength="72" required />
            <span class="muted">.csv</span>
          </label>
        </fieldset>
        <div v-if="reason || error" class="error" role="alert">{{ reason || error }}</div>
      </div>
      <footer>
        <span class="muted grow">UTF-8 · 首行使用字段名或别名{{ watermark ? ' · 隐形水印' : '' }}</span>
        <button type="button" class="ghost" :disabled="saving" @click="emit('close')">取消</button>
        <button class="primary" :disabled="saving || !!reason">
          <FileDown />{{ saving ? '等待选择位置…' : '选择位置并导出' }}
        </button>
      </footer>
    </form>
  </div>
</template>

<style scoped>
.csv-dialog {
  max-height: 94vh;
}
.source {
  color: #37557d;
  overflow-wrap: anywhere;
}
pre {
  margin: 8px 0 10px;
  padding: 10px 12px;
  max-height: 112px;
  overflow: auto;
  font:
    13px/1.5 Consolas,
    Menlo,
    monospace;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  user-select: text;
  background: var(--light);
  border: 1px solid var(--line);
  border-radius: 6px;
}
.warning {
  padding: 9px 12px;
  border-radius: 6px;
  color: #84571c;
  background: #fffaee;
}
.limits {
  margin: 16px 0 6px;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}
.limits .muted {
  margin-left: 9px;
}
.limits input {
  margin-top: 6px;
}
.filename,
.error {
  margin-top: 14px;
}
.error {
  user-select: text;
}
footer {
  background: #fafbfe;
}
</style>
