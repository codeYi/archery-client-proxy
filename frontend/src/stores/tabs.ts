import { createSelection, type SelectionState } from './selection'
import { computed, reactive, ref, markRaw } from 'vue'
import { api, message, type Favorite, type Reply, type Query } from '../bridge'
export type ApplicationSource = Omit<Query, 'limit'> & { table: string }
export type Tab = {
  id: string
  name: string
  database: string
  instance: string
  table: string
  sql: string
  search: string
  response?: Reply
  busy: boolean
  error: string
  limit: number
  selection: SelectionState
  filtered: number
  target?: Omit<ApplicationSource, 'sql'>
  favorite?: Favorite
  ranSQL: string
}
// 读取表单目标时固定本次来源。权限拒绝针对已运行语句，手动申请则针对当前选区或光标。
export function applicationSource(
  t: Tab,
  denied: boolean,
  statement: () => string | undefined,
): ApplicationSource {
  if (denied && t.target) return { ...t.target, sql: '' }
  const source = { instance: t.instance, database: t.database, table: '', sql: '' }
  if (!t.sql.trim()) return { ...source, table: t.table }
  try {
    source.sql = statement() ?? ''
  } catch {
    // 非空编辑器中的选区不完整或包含多条语句时，保留库并让用户手选表。
  }
  return source
}

let serial = 0
function create(instance = '', database = '', table = '', sql = '', n = ++serial): Tab {
  return {
    id: n ? String(n) : '',
    name: n ? table || '查询 ' + n : '',
    instance,
    database,
    table,
    sql,
    search: '',
    busy: false,
    error: '',
    limit: 0,
    selection: createSelection(),
    filtered: 0,
    ranSQL: '',
  }
}
export function useTabs(
  report: (m: string) => void,
  recordAccess?: (instance: string, database: string, table: string, allowed: boolean) => void,
) {
  const tabs = reactive<Tab[]>([create()]),
    selected = ref(tabs[0].id)
  // 零标签时仅保存目录上下文，既不分配新编号，也不创建编辑器或可关闭的空页。
  let empty = reactive(create('', '', '', '', 0))
  const tab = computed(() => tabs.find((t) => t.id === selected.value) ?? tabs[0] ?? empty)
  const history = ref<Favorite[]>([])
  function add(instance: string, database: string, table = '', sql = '') {
    if (tabs.length >= 20) {
      report('最多打开 20 个标签，请先关闭其他标签')
      return
    }
    const t = create(instance, database, table, sql)
    tabs.push(t)
    selected.value = t.id
    return tab.value
  }
  function close(t: Tab) {
    const i = tabs.indexOf(t)
    if (i < 0) return
    api()
      .Release(t.id)
      .catch(() => {})
    tabs.splice(i, 1)
    if (!tabs.length) {
      empty = reactive(create(t.instance, t.database, '', '', 0))
      selected.value = ''
    } else if (t.id === selected.value) selected.value = tabs[Math.min(i, tabs.length - 1)].id
  }
  async function run(sql: string) {
    const t = tab.value
    if (!t.id || t.busy) return
    if (!sql.trim()) {
      report('请先输入一条 SQL')
      return
    }
    if (!t.instance || !t.database) {
      report('请先选择实例和数据库')
      return
    }
    const { instance, database, limit } = t
    t.busy = true
    t.error = ''
    t.response = undefined
    t.selection = createSelection()
    t.target = undefined
    t.search = ''
    t.ranSQL = sql
    try {
      const r = await api().Query(t.id, { instance, database, sql, limit })
      if (!tabs.includes(t)) return
      if (r.denied) {
        // 只有明确的数据查询拒绝才保留申请目标，是否打开表单由用户在结果区决定。
        t.target = { instance, database: r.denied.database || database, table: r.denied.table }
        t.error = '缺少查询权限'
        if (t.target.table) recordAccess?.(instance, t.target.database, t.target.table, false)
        return
      }
      if (r.queried?.table)
        recordAccess?.(instance, r.queried.database || database, r.queried.table, true)
      r.data.rows ??= []
      r.data.columns ??= []
      t.response = markRaw(r)
      t.filtered = r.data.rows.length
      history.value.unshift({
        alias: new Date().toLocaleTimeString('zh-CN', { hour12: false }),
        instance,
        database,
        sql,
      })
      if (history.value.length > 100) history.value.length = 100
    } catch (e) {
      if (!tabs.includes(t)) return
      t.error = message(e)
    } finally {
      t.busy = false
    }
  }
  return { tabs, tab, selected, history, add, close, run }
}
