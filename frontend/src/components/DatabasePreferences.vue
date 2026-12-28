<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Database, LoaderCircle, RotateCw, Search, Server, SlidersHorizontal, X } from '@lucide/vue'
import { message } from '../bridge'
import { useDatabaseDraft, type useCatalog } from '../stores/catalog'

import ScreenWatermark from './ScreenWatermark.vue'
const props = defineProps<{
  catalog: ReturnType<typeof useCatalog>
  demo: boolean
  watermarkUser?: string
}>()
const emit = defineEmits<{ close: []; saved: [] }>()
const {
  instance,
  allDatabases,
  preferencesReady,
  loadError,
  savingPreferences,
  refreshing,
  busy,
  fetch,
} = props.catalog
const { search, matches, draft, missing, visibleCount, invert, selectMatches } = useDatabaseDraft(
  props.catalog,
)
const dialog = ref<HTMLDialogElement>()
const error = ref('')
const target = instance.value

onMounted(() => {
  if (dialog.value?.showModal) dialog.value.showModal()
  else dialog.value?.setAttribute('open', '')
  if (target && !preferencesReady.value && !refreshing.value && !loadError.value) void fetch()
})
onBeforeUnmount(() => dialog.value?.close?.())
// 对话框只属于打开时的实例，切换后丢弃草稿，避免跨实例保存。
watch(instance, () => emit('close'))
function close() {
  if (!savingPreferences.value) emit('close')
}
async function save() {
  if (!preferencesReady.value || savingPreferences.value || target !== instance.value) return
  error.value = ''
  try {
    await props.catalog.savePreferences(target, draft.value === null ? null : [...draft.value])
    if (target === instance.value) emit('saved')
  } catch (e) {
    error.value = message(e)
  }
}
</script>

<template>
  <dialog
    ref="dialog"
    class="modal db-preferences"
    aria-labelledby="db-preferences-title"
    @cancel.prevent="close"
    @keydown.esc.stop.prevent="close"
  >
    <ScreenWatermark v-if="watermarkUser" :user="watermarkUser" />
    <header>
      <div class="row" id="db-preferences-title"><SlidersHorizontal />数据库显示偏好</div>
      <button class="icon" title="关闭" :disabled="savingPreferences" @click="close"><X /></button>
    </header>

    <div class="scope row">
      <Server />
      <strong class="truncate" :title="target">{{ target }}</strong>
      <span class="grow"></span>
      <span class="muted">{{ demo ? '仅本次演示有效' : '按账号和实例保存在本机' }}</span>
    </div>
    <div v-if="busy() || refreshing" class="center"><LoaderCircle class="spin" />正在加载…</div>
    <div v-else-if="!preferencesReady" class="center empty">
      <span role="alert">{{ loadError || '无法读取数据库显示偏好' }}</span>
      <button v-if="target" class="ghost" @click="fetch()"><RotateCw />重试</button>
    </div>

    <fieldset v-else class="body" :disabled="savingPreferences">
      <div class="control-search">
        <Search />
        <input v-model="search" placeholder="搜索数据库名称" aria-label="搜索数据库名称" autofocus />
        <button v-if="search" class="icon" title="清空搜索" @click="search = ''"><X /></button>
      </div>
      <div class="row actions">
        <span class="muted grow">匹配 {{ matches.length }} 个库</span>
        <button class="textbtn" :disabled="!matches.length" @click="selectMatches">仅选匹配</button>
        <button class="textbtn" :disabled="!matches.length" @click="invert(matches)">反选匹配</button>
        <button class="textbtn" @click="draft = new Set()">清空</button>
        <button class="textbtn" @click="draft = null"><RotateCw />恢复全部</button>
      </div>
      <div class="databases">
        <label v-for="db in matches" :key="db" class="row">
          <input type="checkbox" :checked="draft === null || draft.has(db)" @change="invert([db])" />
          <Database /><span class="truncate" :title="db">{{ db }}</span>
        </label>
        <div v-if="!matches.length" class="center">
          {{ allDatabases.length ? '没有匹配的数据库' : '当前实例未返回数据库' }}
        </div>
      </div>
      <div class="muted hints">
        <span v-if="draft === null">显示全部数据库，自动包含今后新增的库。</span>
        <span v-else-if="!draft.size">保存后将隐藏全部数据库，可随时在这里恢复。</span>
        <span v-else>仅显示勾选的库，今后新增的库需手动勾选。</span>
        <div v-if="missing.length">另保留 {{ missing.length }} 个暂未返回的已选库。清空会一并移除。</div>
        <div>显示偏好只影响对象树、库选择和补全，不改变查询权限。</div>
      </div>
      <div role="alert" v-if="error" class="error">{{ error }}</div>
    </fieldset>

    <footer>
      <span class="grow" aria-live="polite">
        <template v-if="preferencesReady">
          可见 <b>{{ visibleCount }}</b> / {{ allDatabases.length }} 个库
        </template>
      </span>
      <button class="ghost" :disabled="savingPreferences" @click="close">取消</button>
      <button class="primary" :disabled="!preferencesReady || savingPreferences" @click="save">
        <LoaderCircle v-if="savingPreferences" class="spin" />保存偏好
      </button>
    </footer>
  </dialog>
</template>

<style scoped>
.db-preferences {
  position: fixed;
  inset: 0;
  z-index: 80;
  width: min(540px, 92vw);
  margin: auto;
  padding: 0;
  color: var(--ink);
}
.db-preferences:not([open]) {
  display: none;
}
.db-preferences::backdrop {
  background: #0d1f4055;
}
.scope {
  padding: 16px 22px 0;
}
.scope .muted {
  flex-shrink: 0;
}
.scope svg,
header .row svg,
footer b {
  color: var(--blue);
}
.empty {
  flex-direction: column;
  overflow-wrap: anywhere;
}
.modal .body {
  min-height: 0;
  padding-top: 12px;
  padding-bottom: 14px;
}
.actions {
  gap: 14px;
  margin: 5px 0;
}
.actions button {
  font-size: 12px;
  gap: 4px;
}
.actions svg {
  width: 13px;
}
.databases {
  border-radius: 7px;
  border: 1px solid var(--line);
  height: clamp(120px, 32vh, 290px);
  overflow: auto;
  padding: 4px;
}
.databases label {
  cursor: pointer;
  padding: 8px;
  border-radius: 4px;
}
.databases label:hover {
  background: var(--light);
}
.databases input {
  accent-color: var(--blue);
  margin: 0 3px 0 0;
  width: 15px;
  height: 15px;
  flex-shrink: 0;
}
.databases svg {
  color: #4675c6;
  width: 15px;
}
.hints {
  line-height: 1.75;
  margin-top: 10px;
}
.error {
  margin-top: 8px;
}
</style>
