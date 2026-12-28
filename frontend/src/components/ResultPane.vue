<script setup lang="ts">
import { computed, ref, toRaw } from 'vue'
import { Table2, Clock3, Timer, Search, X, Download, LoaderCircle, AlertCircle } from '@lucide/vue'
import type { Tab } from '../stores/tabs'
import { exportView, searchKey, type ExportView } from '../stores/selection'
import QueryGrid from './QueryGrid.vue'

const props = defineProps<{ tab: Tab; shortcut: string }>()
const emit = defineEmits<{
  export: [view: ExportView]
  apply: []
  info: [table: string, database: string, instance: string]
}>()
const current = computed(() => props.tab.response?.data)
const grid = ref<InstanceType<typeof QueryGrid>>()
const selection = computed(() => props.tab.selection)
const hidden = computed(() => selection.value.selected - selection.value.visibleSelected)
const pending = computed(
  () => !selection.value.ready || selection.value.appliedSearch !== searchKey(props.tab.search),
)
const timing = computed(() => {
  const data = current.value
  if (!data) return ''
  return (
    '耗时 ' + (data.duration || '—') + ' s' + (data.delay !== '' ? '，从库延迟 ' + data.delay + ' s' : '')
  )
})
const reason = computed(() => {
  if (!current.value) return '请先运行查询'
  if (!current.value.rows.length) return '查询结果为空'
  const block = props.tab.response?.exportReason ?? '未获取到导出检查结果，请重新查询'
  if (block) return block
  if (!pending.value && !selection.value.selected && !props.tab.filtered)
    return '没有匹配的记录，请调整搜索条件'
  return ''
})
function requestExport() {
  if (current.value && !pending.value && !reason.value)
    emit('export', exportView(selection.value, toRaw(current.value.rows)))
}
</script>
<template>
  <section class="results">
    <div class="resultbar">
      <b :title="timing"><Table2 />查询结果</b>
      <template v-if="current">
        <span class="count" :title="timing"
          >{{ selection.appliedSearch ? tab.filtered + ' / ' : '' }}{{ current.rows.length }} 行</span
        >
        <span class="performance"><Clock3 />{{ current.duration || '—' }} s</span>
        <span class="performance delay" v-if="current.delay !== ''"
          ><Timer />从库延迟 {{ current.delay }} s</span
        >
        <span v-if="current.masked || current.ruleHit" class="badge">{{
          current.masked ? '已脱敏' : '命中脱敏规则'
        }}</span>
      </template>
      <div class="grow"></div>
      <div class="selection" v-if="current?.rows.length">
        <span :class="{ chosen: selection.selected }" aria-live="polite"
          >已选 {{ selection.selected }}<template v-if="hidden">（隐藏 {{ hidden }}）</template></span
        >
        <button
          class="textbtn"
          :disabled="pending || !tab.filtered"
          @click="grid?.invert()"
          title="反选当前可见结果"
        >
          反选
        </button>
        <button
          class="textbtn"
          :disabled="!selection.selected"
          @click="grid?.clear()"
          title="清空所有勾选，包含已隐藏的行"
        >
          清空
        </button>
      </div>
      <div class="control-search resultsearch">
        <Search /><input placeholder="搜索结果" v-model="tab.search" :disabled="!current" /><button
          class="icon"
          v-if="tab.search"
          @click="tab.search = ''"
          title="清空搜索"
        >
          <X />
        </button>
      </div>
      <button
        class="ghost"
        :disabled="pending || !!reason"
        :title="reason || (pending ? '正在更新结果' : '选择导出范围和格式')"
        @click="requestExport"
      >
        <Download />导出
      </button>
    </div>
    <div v-if="current && reason" class="blocked" role="status" :title="reason">
      <AlertCircle /><span>无法导出 · {{ reason }}</span>
    </div>
    <div class="resultgrid">
      <QueryGrid
        v-if="current"
        :key="tab.response!.id"
        ref="grid"
        :columns="current.columns"
        :rows="current.rows"
        :search="tab.search"
        :selection="selection"
        @filtered="tab.filtered = $event"
      />
      <div v-else class="waiting" role="status">
        <template v-if="tab.busy"><LoaderCircle class="spin" /><b>正在等待查询结果…</b></template>
        <template v-else-if="tab.error">
          <AlertCircle class="warning" /><b>{{ tab.error }}</b>
          <div class="row actions" v-if="tab.target">
            <button
              class="textbtn"
              v-if="tab.target.table && tab.target.database && tab.target.instance"
              @click="emit('info', tab.target.table, tab.target.database, tab.target.instance)"
            >
              查看表结构
            </button>
            <button class="textbtn" @click="emit('apply')">申请查询权限</button>
          </div>
        </template>
        <template v-else
          ><Table2 /><b>等待查询</b><span>点击左侧表名生成 SQL，按 {{ shortcut }} 运行</span></template
        >
      </div>
    </div>
  </section>
</template>
<style scoped>
.results {
  container-type: inline-size;
}
.actions {
  gap: 20px;
}
.waiting {
  container-type: size;
}
@container (max-height:105px) {
  .waiting .warning {
    display: none;
  }
}
.resultbar {
  flex-shrink: 0;
}
.selection,
.blocked {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 12px;
  color: var(--muted);
}
.selection .textbtn {
  font-size: 12px;
}
.selection .chosen {
  color: var(--blue);
  font-weight: 500;
}
.blocked {
  padding: 4px 15px;
  border-bottom: 1px solid #f2e6c6;
  background: #fffaee;
  color: #86591a;
  gap: 6px;
}
.blocked span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.blocked svg {
  width: 14px;
  height: 14px;
}
@container (max-width:1010px) {
  .delay {
    display: none;
  }
  .resultbar {
    gap: 9px;
    padding: 0 12px;
  }
  .resultsearch {
    width: 145px;
  }
}
@container (max-width:870px) {
  .performance {
    display: none;
  }
  .resultsearch {
    width: 122px;
  }
  .selection {
    gap: 8px;
  }
}
@container (max-width:730px) {
  .resultbar b {
    display: none;
  }
  .resultbar {
    gap: 7px;
    padding: 0 8px;
  }
}
</style>
