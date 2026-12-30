<script setup lang="ts">
import { shallowRef, ref, computed, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import {
  Terminal,
  Plug,
  Bell,
  FilePenLine,
  ClipboardList,
  History,
  ShieldCheck,
  LogOut,
  Eraser,
  Database,
  ChevronDown,
  FileCode2,
  FileDown,
  Plus,
  X,
  Play,
  Square,
  LoaderCircle,
  Star,
  AlignLeft,
  TableProperties,
  PanelLeft,
  CheckCircle2,
  ListChecks,
  Rows3,
  GripHorizontal,
  Shield,
  HardDrive,
} from '@lucide/vue'
import {
  api,
  message,
  type Connection,
  type Favorite,
  type Query,
  type WorkKind,
  type SQLCheck,
} from '../bridge'
import { useDescriptions } from '../stores/descriptions'
import { useCatalog, quote } from '../stores/catalog'
import { applicationSource, useTabs, type Tab, type ApplicationSource } from '../stores/tabs'
import ChangeDialog from './ChangeDialog.vue'
import WorkPanel from './WorkPanel.vue'
import { useApprovals } from '../stores/approvals'
import { useMCP } from '../stores/mcp'
import MCPDialog from './MCPDialog.vue'
import QueryEditor from './QueryEditor.vue'
import DeveloperMode from './DeveloperMode.vue'
import UpdateButton from './UpdateButton.vue'
import { version } from '../../package.json'
import TabContextMenu from './TabContextMenu.vue'
import CloseTabDialog from './CloseTabDialog.vue'
import { useTabClosing, type CloseAction } from '../stores/tabClosing'
import ObjectTree from './ObjectTree.vue'
import ResultPane from './ResultPane.vue'
import TableInfo from './TableInfo.vue'
import LibraryPanel from './LibraryPanel.vue'
import AccessPanel from './AccessPanel.vue'
import ExportDialog from './ExportDialog.vue'
import CSVExportDialog from './CSVExportDialog.vue'
import ExportTasks from './ExportTasks.vue'
import DatabasePreferences from './DatabasePreferences.vue'
import TableCountsDialog from './TableCountsDialog.vue'
import type { ExportView } from '../stores/selection'
import { useExports } from '../stores/exports'
import './workspace.css'

const props = defineProps<{ connection: Connection }>()
const emit = defineEmits<{ leave: [reason?: string] }>()
const editor = ref<InstanceType<typeof QueryEditor>>(),
  stack = ref<HTMLElement>(),
  tabBar = ref<HTMLElement>()
const notification = ref('')
let clearNotice: number
function notify(s: string) {
  notification.value = s
  window.clearTimeout(clearNotice)
  clearNotice = window.setTimeout(() => (notification.value = ''), 4600)
}
const catalog = useCatalog(notify)
const descriptions = useDescriptions()
const canClear = computed(
  () => !catalog.refreshing.value && !catalog.savingPreferences.value && !catalog.busy(),
)
function clearCache() {
  if (!catalog.clearCache()) return
  descriptions.clear()
  notify('已清空表、字段、表结构、统计和权限标记缓存。查询和导出任务已保留。')
}
const { instance, instances, list, expand, refreshing, filter } = catalog
const queries = useTabs(notify, catalog.recordAccess)
const { tab, tabs, selected, history, add, run } = queries
const developerOpen = ref(false)
const watermark = ref(props.connection.watermark ?? true)
const watermarkUser = computed(() => props.connection.watermarkUser || props.connection.user)
const watermarkBusy = ref(false)
const watermarkError = ref(props.connection.watermarkError ?? '')
const dialogOpen = computed(() => Boolean(panel.value || toSave.value || closeTarget.value))
const blocked = computed(() => dialogOpen.value || developerOpen.value)
async function changeWatermark(enabled: boolean) {
  if (!developerOpen.value || watermarkBusy.value) return
  watermarkBusy.value = true
  watermarkError.value = ''
  try {
    await api().SetWatermark(enabled)
    watermark.value = enabled
  } catch (e) {
    watermarkError.value = '水印设置未更改。' + message(e)
  } finally {
    watermarkBusy.value = false
  }
}
const hiddenDatabase = computed(() => tab.value.database && !list().includes(tab.value.database))
const { tasks, active, poll, cancelTask, openFolder } = useExports(notify)
const panel = ref<
  | ''
  | 'work'
  | 'history'
  | 'access'
  | 'change'
  | 'structure'
  | 'preferences'
  | 'tableCounts'
  | 'export'
  | 'csv'
  | 'tasks'
  | 'mcp'
  | 'logout'
  | 'clear'
  | 'remove'
>('')
const { counts, total: pendingCount, error: approvalError, refresh: refreshApprovals } = useApprovals()
const mcp = useMCP(() => panel.value === 'mcp')
const { pending: mcpPending, enabled: mcpEnabled } = mcp
const workStart = ref<WorkKind>('sql')
const submitted = ref('')
const changeSource = shallowRef<Pick<Query, 'instance' | 'database' | 'sql'>>()
const checked = ref<SQLCheck>()
const checking = ref(false)
const currentEditorContext = computed(() => ({
  instance: tab.value.instance || instance.value,
  database: tab.value.database,
  sql: tab.value.sql,
}))
function openDeploy(sqlText?: string) {
  // 从侧栏或工单列表返回时继续编辑草稿，只有运行新的变更语句才重新带入 SQL。
  if (!changeSource.value || sqlText) {
    changeSource.value = {
      ...currentEditorContext.value,
      sql: sqlText ?? (checked.value?.change ? tab.value.sql.trim() : ''),
    }
  }
  panel.value = 'change'
}
function closeDeploy() {
  panel.value = ''
  changeSource.value = undefined
}
function onDeploySubmitted(id: string) {
  closeDeploy()
  openWork('changes', id)
}
const approvalTitle = computed(() =>
  approvalError.value
    ? '审批提醒刷新失败，点击重试 · ' + approvalError.value
    : '待我审批 ' + pendingCount.value + ' 条 · 查看审批与变更',
)
let counted = false
watch(counts, (next, previous) => {
  if (counted && (next.sql > previous.sql || next.access > previous.access) && !blocked.value)
    notify('有新的审批待办，可点击右上角铃铛查看')
  counted = true
})
function openWork(kind?: WorkKind, id = '') {
  workStart.value = kind ?? (!counts.value.sql && counts.value.access ? 'access' : 'sql')
  submitted.value = id
  panel.value = 'work'
  void refreshApprovals(true)
}
function newChange() {
  openDeploy('')
}
const countsDB = ref('')
function showCounts(database: string) {
  countsDB.value = database
  panel.value = 'tableCounts'
}
const structure = ref('')
const leaving = ref(false)
const collapsed = ref(false),
  split = ref(39)
const favorites = ref<Favorite[]>([]),
  toSave = ref<Favorite>(),
  editIndex = ref(-1),
  alias = ref(''),
  saving = ref(false),
  storeReady = ref(false)
const menu = ref<{ id: string; x: number; y: number }>()
const menuIndex = computed(() => tabs.findIndex((t) => t.id === menu.value?.id))
const closing = useTabClosing(queries, favorites, (id) => editor.value?.disposeTab(id))
const { current: closeTarget, remaining, favorite: closeFavorite } = closing
let savingTab = ''
function openMenu(t: Tab, event: MouseEvent | KeyboardEvent) {
  if (blocked.value) return
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
  const pointer = event instanceof MouseEvent && (event.clientX || event.clientY)
  menu.value = {
    id: t.id,
    x: pointer ? event.clientX : rect.left,
    y: pointer ? event.clientY : rect.bottom,
  }
}
function closeAction(action: CloseAction) {
  const id = menu.value?.id
  menu.value = undefined
  if (id && !blocked.value) closing.begin(id, action)
}
function saveAndKeep() {
  if (!closeTarget.value || !storeReady.value) return
  closing.cancel()
  edit()
}
const view = shallowRef<ExportView>()
const csvQuery = shallowRef<Query>()
const demoSQL =
  'SELECT order_id, customer, city, status, amount, created_at\nFROM orders\nWHERE amount >= 100\nORDER BY created_at DESC\nLIMIT 100;'
const loadedFields = computed(() =>
  Array.from(new Set(list(tab.value.database).flatMap((t) => list(tab.value.database, t)))),
)
// Monaco 请求补全时再汇总字段，避免每次展开表都扫描整个库。
const completionFields = () => loadedFields.value
function loadColumns(table: string) {
  if (
    !tab.value.database ||
    tab.value.instance !== instance.value ||
    !list(tab.value.database).includes(table)
  )
    return Promise.resolve([])
  return catalog.fetch(tab.value.database, table)
}
const populated = computed(() =>
  Boolean(tab.value.sql.trim() || tab.value.busy || tab.value.response || tab.value.favorite),
)
const shortcut = /Mac/.test(navigator.platform) ? '⌘ Enter' : 'Ctrl Enter'
const scope = computed(() => tab.value.instance + ' / ' + tab.value.database)
const application = shallowRef<{ source: ApplicationSource; denied: boolean; startOnForm: boolean }>()
function access(entry: 'records' | 'manual' | 'denied') {
  const denied = entry === 'denied'
  if (denied && !tab.value.target) return
  application.value = {
    source: applicationSource(tab.value, denied, () => editor.value?.statement()),
    denied,
    startOnForm: entry !== 'records',
  }
  panel.value = 'access'
}
function closeAccess() {
  panel.value = ''
  application.value = undefined
}
const structureDB = ref('')
const structureInstance = ref('')
function showInfo(t: string, db = tab.value.database, source = instance.value) {
  structureInstance.value = source
  structureDB.value = db
  structure.value = t
  panel.value = 'structure'
}
async function loadAccount() {
  try {
    favorites.value = (await api().Favorites()) ?? []
    storeReady.value = true
  } catch (e) {
    notify(message(e))
  }
}
async function loadTree(refreshSession = true) {
  if (refreshSession && !props.connection.demo) {
    try {
      await api().Refresh()
    } catch (e) {
      notify(message(e))
      return
    }
  }
  const original = tab.value
  descriptions.clear()
  await catalog.reload()
  if (!tabs.length) {
    const empty = tab.value
    if (empty.instance !== instance.value || !list().includes(empty.database)) {
      empty.instance = instance.value
      empty.database = list()[0] ?? ''
    }
    return
  }
  if (original !== tab.value) return
  if (!original.instance) original.instance = instance.value
  if (original.instance !== instance.value && original.instance) {
    notify('当前实例已不可用，请重新选择')
    if (instance.value) add(instance.value, list()[0] ?? '')
    return
  }
  if (!original.database) original.database = list()[0] ?? ''
  if (original.database && list().includes(original.database)) {
    await expand(original.database, '', true)
    if (
      original === tab.value &&
      original.instance === instance.value &&
      original.table &&
      catalog.open(original.database)
    )
      await expand(original.database, original.table, true)
  }
}
async function selectInstance(s: string) {
  if (s === instance.value && s === tab.value.instance) return
  const t = populated.value ? add(s, '') : tab.value
  if (!t) return
  instance.value = s
  t.instance = s
  t.database = ''
  t.table = ''
  filter.value = ''
  const dbs = await catalog.fetch()
  if (tab.value === t && instance.value === s && dbs.length && !t.database) chooseDatabase(dbs[0])
}
function chooseDatabase(db: string) {
  if (tab.value.database !== db || tab.value.instance !== instance.value) {
    const t = populated.value ? add(instance.value, db) : tab.value
    if (!t) return
    t.database = db
    t.table = ''
    t.instance = instance.value
  }
  expand(db, '', true)
}
function insertColumn(text: string) {
  if (!tabs.length) newTab(text)
  else editor.value?.insert(text)
}
function newTab(text = '') {
  const db = hiddenDatabase.value || !tab.value.database ? (list()[0] ?? '') : tab.value.database
  const t = add(instance.value, db, '', text)
  if (t) nextTick(() => editor.value?.focus())
}
async function preview(db: string, t: string) {
  const old = tab.value,
    which = instance.value
  const existing = tabs.find(
    (item) => item.instance === which && item.database === db && item.table === t,
  )
  if (existing) {
    selected.value = existing.id
    return
  }
  const generate = (fields: string[]) =>
    'SELECT ' +
    (fields.length ? fields.map(quote).join(', ') : '*') +
    '\nFROM ' +
    quote(t) +
    '\nLIMIT 100;'
  const cached = list(db, t)
  const sql = generate(cached)
  // 先打开目标页。字段在后台按需加载，绝不执行查询或等待权限明细。
  const target =
    !old.id || populated.value
      ? add(which, db, t, sql)
      : Object.assign(old, { instance: which, database: db, table: t, name: t, sql })
  if (!target) return
  void expand(db, '', true)
  const fields = await expand(db, t, true)
  // 请求返回时只补全原始模板，不改用户输入、收藏、运行过的 SQL，也不切回旧标签。
  if (
    !cached.length &&
    fields?.length &&
    tabs.includes(target) &&
    target.instance === which &&
    target.database === db &&
    target.table === t &&
    target.sql === sql &&
    !target.busy &&
    !target.ranSQL &&
    !target.favorite &&
    !blocked.value
  )
    target.sql = generate(fields)
}
watch(selected, async () => {
  const t = tab.value
  if (!t.id) {
    instance.value = t.instance
    return
  }
  if (instance.value !== t.instance) {
    instance.value = t.instance
    filter.value = ''
  }
  await nextTick()
  tabBar.value?.querySelector('.active')?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  await catalog.fetch()
  if (tab.value === t && t.database && list().includes(t.database)) await expand(t.database, '', true)
})
async function execute(action: 'run' | 'csv') {
  if (blocked.value || !tab.value.id || tab.value.busy || checking.value) return
  const original = tab.value
  const { instance, database, sql: text } = original
  checking.value = true
  try {
    if (action === 'run') {
      const batch = editor.value?.changeScript()
      if (batch) {
        const batchCheck = await api().CheckSQL(batch)
        if (
          blocked.value ||
          tab.value !== original ||
          original.sql !== text ||
          original.instance !== instance ||
          original.database !== database
        )
          return
        if (!batchCheck.message && batchCheck.change) {
          openDeploy(batch)
          return
        }
      }
    }
    const sql = editor.value?.statement()
    if (!sql) return notify('请输入一条完整 SQL')
    const check = await api().CheckSQL(sql)
    if (
      blocked.value ||
      tab.value !== original ||
      original.sql !== text ||
      original.instance !== instance ||
      original.database !== database
    )
      return
    if (check.message)
      return notify('当前语句第 ' + check.line + ' 行，第 ' + check.column + ' 列 · ' + check.message)
    if (check.change) {
      if (action === 'csv') return notify('变更语句不能导出，请运行只读查询')
      return openDeploy(sql)
    }
    if (action === 'run') return run(sql)
    if (!instance || !database) return notify('请先选择实例和数据库')
    // 固定当前语句及查询目标，不传递网格选择和工作台的预览行数。
    csvQuery.value = { instance, database, sql, limit: 0 }
    panel.value = 'csv'
  } catch (e) {
    notify(message(e))
  } finally {
    checking.value = false
  }
}
function format() {
  try {
    editor.value?.format()
  } catch (e) {
    notify(message(e))
  }
}
function openSaved(f: Favorite) {
  if (!instances.value.includes(f.instance)) {
    notify('该记录的实例已不可用')
    return
  }
  const opened = add(f.instance, f.database, '', f.sql)
  if (opened) {
    if (favorites.value.includes(f)) {
      opened.favorite = f
      opened.name = f.alias
    }
    panel.value = ''
  }
}
function edit(f?: Favorite, i = -1) {
  if (!storeReady.value) {
    notify('本地收藏暂不可用，请检查钥匙串后重新登录')
    return
  }
  const t = tab.value
  savingTab = f ? '' : t.id
  toSave.value = f ?? { sql: t.sql, alias: t.name, instance: t.instance, database: t.database }
  editIndex.value = i
  alias.value = f && i === -1 ? '' : toSave.value.alias
}
async function save(remove = false) {
  if (saving.value) return
  const items = [...favorites.value]
  if (remove) items.splice(editIndex.value, 1)
  else if (toSave.value && alias.value.trim()) {
    const item = { ...toSave.value, alias: alias.value.trim() }
    if (editIndex.value >= 0) items[editIndex.value] = item
    else items.unshift(item)
  } else return
  saving.value = true
  try {
    await api().SaveFavorites(items)
    const old = favorites.value[editIndex.value]
    favorites.value = items
    if (editIndex.value >= 0 && old) {
      for (const t of tabs) {
        if (t.favorite === old) t.favorite = remove ? undefined : favorites.value[editIndex.value]
      }
    } else if (!remove && savingTab) {
      const t = tabs.find((item) => item.id === savingTab)
      if (t) t.favorite = favorites.value[0]
    }
    savingTab = ''
    toSave.value = undefined
    if (remove) panel.value = 'history'
    notify(remove ? '已移除收藏' : '已保存收藏')
  } catch (e) {
    notify(message(e))
  } finally {
    saving.value = false
  }
}
function openExport(snapshot: ExportView) {
  view.value = snapshot
  panel.value = 'export'
}
function closeExport() {
  view.value = undefined
  csvQuery.value = undefined
  panel.value = ''
}
function queued() {
  closeExport()
  notify('已加入导出任务，可继续查询')
  poll()
}
function savedPreferences() {
  panel.value = ''
  filter.value = ''
  const t = tab.value
  if (!populated.value && !t.table && !list().includes(t.database)) {
    t.database = list()[0] ?? ''
    if (t.database) expand(t.database, '', true)
  }
  notify('已更新当前实例的数据库显示偏好')
}
async function logout() {
  if (leaving.value) return
  leaving.value = true
  try {
    await api().Logout()
    emit('leave')
  } catch {
    emit('leave', '已清除本地会话，服务端退出状态未确认。')
  }
}
function drag(e: PointerEvent) {
  const rect = stack.value!.getBoundingClientRect()
  const handle = e.currentTarget as HTMLElement
  handle.setPointerCapture(e.pointerId)
  handle.onpointermove = (event) =>
    (split.value = Math.max(22, Math.min(74, ((event.clientY - rect.top) * 100) / rect.height)))
  handle.onlostpointercapture = () => {
    handle.onpointermove = null
  }
}
function confirmAction() {
  if (panel.value === 'logout') return logout()
  if (panel.value === 'remove') return save(true)
  if (panel.value === 'clear') {
    history.value = []
    panel.value = 'history'
  }
}
function key(e: KeyboardEvent) {
  if (developerOpen.value) return
  if (e.key === 'Escape' && !saving.value && !leaving.value) {
    if (closeTarget.value) closing.cancel()
    else if (toSave.value) toSave.value = undefined
    else if (!['access', 'change', 'export', 'csv', 'preferences', 'work', 'mcp'].includes(panel.value))
      panel.value = ''
    else return
  }
}
onMounted(async () => {
  if (props.connection.loginWarning) notify(props.connection.loginWarning)
  window.addEventListener('keydown', key)
  loadAccount()
  const first = tab.value
  await loadTree(false)
  if (props.connection.demo && first === tab.value && !populated.value && first.database === 'commerce') {
    first.name = 'orders'
    first.table = 'orders'
    first.sql = demoSQL
    await expand('commerce', 'orders', true)
    if (first === tab.value) await run(demoSQL)
  }
})
onBeforeUnmount(() => {
  clearTimeout(clearNotice)
  window.removeEventListener('keydown', key)
})
</script>
<template>
  <div class="workspace">
    <header class="top" :inert="blocked">
      <div class="brand"><img src="/mark.svg" alt="" />Archery <span>Desktop</span></div>
      <nav>
        <button class="current" @click="editor?.focus()"><Terminal />SQL 工作台</button>
        <button @click="panel = 'history'"><History />历史与收藏</button>
        <button @click="access('records')"><ShieldCheck />查询权限</button>
        <button @click="panel = 'tasks'">
          <ListChecks />导出任务<span v-if="active" class="badge">{{ active }}</span>
        </button>
        <button
          :title="mcpPending ? mcpPending + ' 个连接待配对' : mcpEnabled ? '服务运行中' : '管理本机 MCP 服务'"
          @click="panel = 'mcp'"
        >
          <Plug :class="{ online: mcpEnabled }" />MCP 服务
          <span v-if="mcpPending" class="badge" aria-live="polite">{{ mcpPending }}</span>
        </button>
      </nav>
      <div class="grow"></div>
      <span class="badge offline" v-if="connection.demo">离线演示</span>
      <span class="server-name truncate" :title="connection.server" v-else>{{ connection.server }}</span>
      <button
        class="icon cache-clear"
        aria-label="清空缓存"
        title="清空表、字段、表结构、统计和权限标记缓存，保留 SQL、结果和导出任务"
        :disabled="!canClear"
        @click="clearCache"
      >
        <Eraser /><span>清空缓存</span>
      </button>
      <button
        class="icon approvals"
        :title="approvalTitle"
        :aria-label="approvalTitle"
        @click="openWork()"
      >
        <Bell />
        <sup v-if="approvalError || pendingCount" :class="{ stale: approvalError }" aria-live="polite">{{
          approvalError ? '!' : pendingCount > 99 ? '99+' : pendingCount
        }}</sup>
      </button>
      <div class="avatar">
        {{ (connection.displayName || connection.user).slice(0, 1).toUpperCase() }}
      </div>
      <span class="truncate username" :title="watermarkUser">{{ watermarkUser }}</span>
      <button class="icon" title="退出登录" @click="panel = 'logout'"><LogOut /></button>
    </header>
    <div class="workbody" :inert="blocked">
      <ObjectTree
        v-if="!collapsed"
        :catalog="catalog"
        :tab="tab"
        @reload="loadTree"
        @preferences="panel = 'preferences'"
        @count="showCounts"
        @instance="selectInstance"
        @choose="chooseDatabase"
        @preview="preview"
        @info="showInfo"
        @insert="insertColumn"
        @apply="access('manual')"
        @deploy="openDeploy()"
      />
      <main class="pane grow">
        <div class="tabline">
          <button class="icon" title="切换对象栏" @click="collapsed = !collapsed"><PanelLeft /></button>
          <div class="tabs" ref="tabBar">
            <div
              v-for="t in tabs"
              :key="t.id"
              class="tab"
              :class="{ active: selected === t.id, targeted: menu?.id === t.id }"
              @contextmenu.prevent.stop="openMenu(t, $event)"
              @keydown.shift.f10.prevent.stop="openMenu(t, $event)"
              @keydown.context-menu.prevent.stop="openMenu(t, $event)"
            >
              <button class="row grow" :title="t.instance + ' / ' + t.database" @click="selected = t.id">
                <LoaderCircle v-if="t.busy" class="spin" /><FileCode2 v-else /><span class="truncate">{{
                  t.name
                }}</span>
              </button>
              <button class="icon" title="关闭标签" @click="closing.begin(t.id, 'current')"><X /></button>
            </div>
          </div>
          <button class="icon" :disabled="refreshing && !instance" title="新建查询" @click="newTab()">
            <Plus />
          </button>
        </div>
        <div v-if="!tabs.length" class="no-queries">
          <Terminal />
          <b>没有打开的查询</b>
          <span>从左侧选择表，或从历史与收藏中打开 SQL</span>
          <button class="primary" :disabled="refreshing && !instance" @click="newTab()">
            <Plus />新建查询
          </button>
        </div>
        <template v-else>
          <div class="tools">
            <button v-if="tab.busy" class="ghost" @click="api().Release(tab.id)">
              <Square />停止等待
            </button>
            <button
              v-else
              class="primary run"
              :disabled="checking"
              :title="'运行当前或选中语句，写入将打开发起变更表单 · ' + shortcut"
              @click="execute('run')"
            >
              <FilePenLine v-if="checked?.change" /><Play v-else fill="currentColor" />{{
                checked?.change ? '发起变更' : '运行'
              }}<small>{{ shortcut }}</small>
            </button>
            <button class="ghost" title="查看变更记录或新建 SQL 变更" @click="openWork('changes')">
              <ClipboardList />变更工单
            </button>
            <button
              class="ghost csv-export"
              aria-label="后台导出 CSV"
              :disabled="!tab.sql.trim() || !tab.instance || !tab.database"
              title="按选中或当前语句分批查询，直接写入 CSV"
              @click="execute('csv')"
            >
              <FileDown /><span>后台导出 CSV</span>
            </button>
            <div class="select-box db-choice" :class="{ retained: hiddenDatabase }">
              <Database /><select
                :value="tab.database"
                @change="chooseDatabase(($event.target as HTMLSelectElement).value)"
                aria-label="数据库"
                :title="hiddenDatabase ? tab.database + '（已隐藏，当前标签仍使用此库）' : tab.database"
              >
                <option v-if="!tab.database" value="" disabled>选择数据库</option>
                <option v-if="hiddenDatabase" disabled :value="tab.database">
                  {{ tab.database }}（已隐藏）
                </option>
                <option v-for="d in list()" :key="d">{{ d }}</option></select
              ><ChevronDown />
            </div>
            <div class="select-box row-choice">
              <Rows3 /><select v-model.number="tab.limit" aria-label="查询行数" :disabled="tab.busy">
                <option :value="0">服务端上限</option>
                <option v-for="n in [100, 500, 1000, 5000, 10000]" :value="n" :key="n">
                  {{ n }} 行
                </option></select
              ><ChevronDown />
            </div>
            <i></i>
            <button class="flat" @click="format" title="格式化 · Shift Alt F" aria-label="格式化">
              <AlignLeft /><span>格式化</span>
            </button>
            <button
              class="flat"
              @click="edit()"
              :disabled="!tab.sql.trim()"
              title="收藏"
              aria-label="收藏"
            >
              <Star /><span>收藏</span>
            </button>
            <div class="grow"></div>
            <button
              class="flat"
              :disabled="!tab.table"
              @click="showInfo(tab.table)"
              title="表结构"
              aria-label="表结构"
            >
              <TableProperties /><span>表结构</span>
            </button>
          </div>
          <div
            class="stack"
            ref="stack"
            :style="{ gridTemplateRows: 'minmax(105px, ' + split + '%) 6px minmax(0,1fr)' }"
          >
            <QueryEditor
              ref="editor"
              :tabId="tab.id"
              v-model="tab.sql"
              :databases="list()"
              :tables="list(tab.database)"
              :columns="completionFields"
              :load-columns="loadColumns"
              @checked="checked = $event"
              :activeDatabase="tab.database"
              @run="execute('run')"
            />
            <div
              class="split"
              title="拖动调整编辑区高度"
              @pointerdown.prevent="drag"
              @dblclick="split = 39"
            >
              <GripHorizontal />
            </div>
            <ResultPane
              :tab="tab"
              :shortcut="shortcut"
              :describe="descriptions.describe"
              @notify="notify"
              @export="openExport"
              @apply="access('denied')"
              @info="showInfo"
            />
          </div>
        </template>
      </main>
    </div>
    <footer class="status">
      <span><CheckCircle2 />{{ connection.demo ? '演示数据' : '已登录' }}</span>
      <span class="truncate"><HardDrive />{{ scope }}</span>
      <div class="grow"></div>
      <span
        v-if="tab.response && tab.ranSQL.trim().replace(/;$/, '') !== tab.sql.trim().replace(/;$/, '')"
        >显示上次执行结果</span
      >
      <span v-if="tab.id && checked && !checked.message"
        ><Shield />{{ checked.change ? '写入走变更工单' : '语法检查通过' }}</span
      ><span>MySQL</span><span>UTF-8</span>
      <UpdateButton :disabled="blocked" />
      <DeveloperMode
        :enabled="watermark"
        :version="version"
        :user="watermarkUser"
        :blocked="dialogOpen"
        :demo="connection.demo"
        :busy="watermarkBusy"
        :error="watermarkError"
        @open="developerOpen = true"
        @dismiss="developerOpen = false"
        @change="changeWatermark"
      />
    </footer>
    <TabContextMenu
      v-if="menu && menuIndex >= 0"
      :key="menu.id"
      :x="menu.x"
      :y="menu.y"
      :index="menuIndex"
      :total="tabs.length"
      :name="tabs[menuIndex].name"
      @dismiss="menu = undefined"
      @select="closeAction"
    />
    <CloseTabDialog
      v-if="closeTarget"
      :key="closeTarget.id"
      :tab="closeTarget"
      :favorite="closeFavorite"
      :remaining="remaining"
      :can-save="storeReady"
      @cancel="closing.cancel"
      @save="saveAndKeep"
      @close="closing.confirm"
    />
    <ChangeDialog
      v-if="changeSource"
      :visible="panel === 'change'"
      :demo="connection.demo"
      :source="changeSource"
      :editor-context="currentEditorContext"
      @submitted="onDeploySubmitted"
      @records="openWork('changes')"
      @pause="panel = ''"
      @close="closeDeploy"
    />
    <WorkPanel
      v-if="panel === 'work'"
      :demo="connection.demo"
      :start="workStart"
      :counts="counts"
      :submitted="submitted"
      @close="panel = ''"
      @refresh="refreshApprovals(true)"
      @new-change="newChange"
    />
    <AccessPanel
      @submitted="refreshApprovals(true)"
      v-if="panel === 'access' && application"
      :demo="connection.demo"
      v-bind="application"
      @close="closeAccess"
    />
    <TableInfo
      v-if="panel === 'structure'"
      :describe="descriptions.describe"
      :watermark-user="watermark ? watermarkUser : ''"
      :instance="structureInstance"
      :database="structureDB"
      :table="structure"
      @close="panel = ''"
    />
    <LibraryPanel
      v-if="panel === 'history' && !toSave"
      :items="favorites"
      :history="history"
      :demo="connection.demo"
      :loading="saving"
      @close="panel = ''"
      @use="openSaved"
      @clear="panel = 'clear'"
      @change="edit"
      @remove="
        (i) => {
          editIndex = i
          panel = 'remove'
        }
      "
    />
    <div v-if="toSave" class="overlay">
      <form class="modal compact" @submit.prevent="save()">
        <header>收藏 SQL</header>
        <div class="body">
          <label
            >收藏别名<input
              class="field"
              v-model="alias"
              autofocus
              maxlength="80"
              required
              placeholder="输入别名"
          /></label>
        </div>
        <footer>
          <button type="button" class="ghost" @click="toSave = undefined" :disabled="saving">取消</button
          ><button class="primary" :disabled="saving || !alias.trim()">保存</button>
        </footer>
      </form>
    </div>
    <TableCountsDialog
      v-if="panel === 'tableCounts'"
      :catalog="catalog"
      :database="countsDB"
      :demo="connection.demo"
      @close="panel = ''"
    />
    <DatabasePreferences
      v-if="panel === 'preferences'"
      :watermark-user="watermark ? watermarkUser : ''"
      :catalog="catalog"
      :demo="connection.demo"
      @close="panel = ''"
      @saved="savedPreferences"
    />
    <ExportDialog
      v-if="panel === 'export' && view && tab.response"
      :watermark="watermark"
      :view="view"
      :tab-id="tab.id"
      :reply="tab.response"
      :base="tab.table || tab.database"
      @close="closeExport"
      @queued="queued"
    />
    <CSVExportDialog
      v-if="panel === 'csv' && csvQuery"
      :watermark="watermark"
      :query="csvQuery"
      :base="tab.table || csvQuery.database"
      @close="closeExport"
      @queued="queued"
    />
    <MCPDialog
      v-if="panel === 'mcp'"
      :service="mcp"
      :demo="connection.demo"
      :instance="instance"
      :database="tab.instance === instance ? tab.database : ''"
      :watermark-user="watermark ? watermarkUser : ''"
      @close="panel = ''"
    />
    <ExportTasks
      v-if="panel === 'tasks'"
      :tasks="tasks"
      @cancel="cancelTask"
      @open="openFolder"
      @close="panel = ''"
    />
    <div v-if="['logout', 'clear', 'remove'].includes(panel)" class="overlay">
      <section class="modal compact">
        <header>
          {{ panel === 'logout' ? '退出登录' : panel === 'clear' ? '清空查询历史' : '移除收藏' }}
        </header>
        <div class="body">
          {{
            panel === 'logout'
              ? '退出后将取消未完成的导出任务，并清除当前结果、未收藏的 SQL 和本次查询历史。'
              : panel === 'clear'
                ? '清空本次会话的历史记录，保留已有收藏。'
                : '确定移除这条收藏？'
          }}
        </div>
        <footer>
          <button
            class="ghost"
            :disabled="saving || leaving"
            @click="panel = panel === 'clear' || panel === 'remove' ? 'history' : ''"
          >
            取消
          </button>
          <button class="primary" :disabled="saving || leaving" @click="confirmAction">确定</button>
        </footer>
      </section>
    </div>
    <div role="status" v-if="notification" @click="notification = ''" class="toast">
      {{ notification }}
    </div>
  </div>
</template>
