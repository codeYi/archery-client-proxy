<script setup lang="ts">
import { computed, watch } from 'vue'
import { Database, LoaderCircle, X, Table2, PanelsTopLeft, CheckCircle2 } from '@lucide/vue'
import type { useCatalog } from '../stores/catalog'
const props = defineProps<{ catalog: ReturnType<typeof useCatalog>; database: string; demo: boolean }>()
const emit = defineEmits<{ close: [] }>()
const { instance, summary, verifyTables, filter, tablesOnly, tree } = props.catalog
const info = computed(() => summary(props.database))
const check = computed(() => info.value.check)
const counts = computed(() => check.value?.value)
const matched = computed(() => tree.value.find((db) => db.name === props.database)?.tables.length ?? 0)
watch(instance, () => emit('close'))
</script>

<template>
  <div class="overlay">
    <section
      class="modal counts-dialog"
      role="dialog"
      aria-modal="true"
      aria-labelledby="table-count-title"
    >
      <header>
        <span class="row" id="table-count-title"><Table2 />表数统计</span>
        <button class="icon" title="关闭" @click="emit('close')"><X /></button>
      </header>
      <div class="body">
        <div class="row location">
          <Database /><strong class="truncate" :title="instance">{{ instance }}</strong>
          <span class="muted">/</span><strong class="truncate" :title="database">{{ database }}</strong>
        </div>
        <div class="line">
          <span>目录中的表和视图</span><b>{{ info.listed ?? '—' }}</b>
        </div>
        <div v-if="filter.trim()" class="line matched">
          <span class="truncate" :title="filter.trim()"
            >{{ tablesOnly ? '名称匹配' : '搜索后显示' }}「{{ filter.trim() }}」</span
          ><b>{{ matched }}</b>
        </div>
        <p class="muted">
          目录按 Archery 返回的名称去重，不计字段。{{ filter.trim() ? '搜索只影响显示范围。' : '' }}
        </p>
        <div v-if="counts" class="breakdown">
          <div>
            <span class="row"><Table2 />实际表数</span><b>{{ counts.tables }}</b>
          </div>
          <div>
            <span class="row"><PanelsTopLeft />视图数</span><b>{{ counts.views }}</b>
          </div>
        </div>
        <div v-if="counts && check?.checkedAt" class="muted row confirmed">
          <CheckCircle2 />{{
            new Date(check.checkedAt).toLocaleTimeString('zh-CN', { hour12: false })
          }}
          已核对全库，左侧未搜索时显示实际表数。
        </div>
        <div class="difference" v-if="counts && counts.tables + counts.views !== info.listed">
          核对结果与目录总数有差异。请检查当前实例、账号可见范围和目录缓存。
        </div>
        <div v-if="check?.error" class="error" role="alert">{{ check.error }}。已保留目录数量。</div>
        <p class="muted note" v-if="demo">离线演示只统计本机样本，不会连接数据库。</p>
        <p class="muted note" v-else>
          点击核对后，将通过 Archery
          对所选库执行一次只读统计，分别计算当前账号可见的表和视图。需要查询系统目录的权限，操作会留下查询记录。
        </p>
      </div>
      <footer>
        <button class="ghost" @click="emit('close')">关闭</button>
        <button
          class="primary"
          :disabled="check?.busy || info.listed === undefined"
          @click="verifyTables(database)"
        >
          <LoaderCircle v-if="check?.busy" class="spin" />{{
            check?.busy ? '正在核对…' : counts ? '重新核对' : '核对表数'
          }}
        </button>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.counts-dialog {
  width: min(480px, 92vw);
}
.location {
  margin-bottom: 17px;
}
.location svg,
header svg {
  color: var(--blue);
}
.line {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  min-height: 34px;
}
.line b,
.breakdown b {
  font-size: 18px;
  font-variant-numeric: tabular-nums;
}
.matched {
  color: var(--blue);
}
.breakdown {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 10px;
  margin: 12px 0;
}
.breakdown > div {
  background: #f1f6ff;
  border: 1px solid #e0e9fa;
  border-radius: 8px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 12px 14px;
  color: #265fbc;
}
.breakdown > div + div {
  color: #546582;
  background: var(--light);
  border-color: var(--line);
}
.breakdown b {
  font-size: 22px;
}
.confirmed {
  color: #187667;
}
.note,
.difference {
  line-height: 1.75;
}
.difference {
  color: #94561d;
  font-size: 12px;
  margin: 8px 0;
}
.counts-dialog .note {
  margin: 14px 0 0;
  border-top: 1px solid var(--line);
  padding-top: 12px;
}
</style>
