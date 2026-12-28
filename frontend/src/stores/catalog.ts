import { computed, reactive, ref, shallowReactive, watch } from 'vue'
import { api, message, type TableCounts } from '../bridge'
import { useQueryAccess } from './queryAccess'

export const quote = (name: string) => '`' + name.replaceAll('`', '``') + '`'
const key = (...parts: string[]) => JSON.stringify(parts)
type Preferences = string[] | null
type CountCheck = { busy: boolean; error?: string; value?: TableCounts; checkedAt?: number }

// 只缓存当前连接的元数据。并发展开同一节点共用一次请求，刷新后忽略旧响应。
export function useCatalog(onError: (s: string) => void) {
  const {
    accessFilter,
    readAccess,
    resetAccess,
    accessLoading,
    accessStatus,
    recordAccess,
    accessFor,
    matchesAccess,
  } = useQueryAccess()
  const instances = ref<string[]>([]),
    instance = ref('')
  const pending = reactive(new Set<string>()),
    expanded = reactive(new Set<string>())
  const cache = shallowReactive(new Map<string, string[]>())
  // 目录和手动核对的统计分开存放。字段列表、搜索条件都不会影响库的总数。
  const checks = reactive(new Map<string, CountCheck>())
  const requests = new Map<string, Promise<string[]>>()
  const settings = reactive(new Map<string, Preferences>())
  const failures = reactive(new Map<string, string>())
  const refreshing = ref(false)
  const savingPreferences = ref(false)
  let version = 0

  // 未读到偏好时不推断默认值。null 是自动显示全部，[] 是用户明确隐藏全部。
  const preferences = computed(() => settings.get(instance.value))
  const preferencesReady = computed(() => preferences.value !== undefined && !refreshing.value)
  const loadError = computed(() => failures.get(instance.value) ?? '')
  const allDatabases = computed(() => cache.get(key(instance.value, '', '')) ?? [])
  const visible = computed(() => {
    const names = preferences.value
    if (names === undefined) return []
    if (names === null) return allDatabases.value
    const selected = new Set(names)
    return allDatabases.value.filter((db) => selected.has(db))
  })
  const list = (database = '', table = '') =>
    database || table ? (cache.get(key(instance.value, database, table)) ?? []) : visible.value
  const busy = (db = '', table = '') => pending.has(key(instance.value, db, table))
  function fetch(db = '', table = '') {
    const inst = instance.value,
      at = version
    const k = key(inst, db, table)
    if (!inst) return Promise.resolve([])
    if (cache.has(k)) return Promise.resolve(list(db, table))
    if (requests.has(k)) return requests.get(k)!
    const root = !db && !table
    pending.add(k)
    if (root) failures.delete(inst)
    // 库名与偏好一并发布，避免并发加载时短暂展示被隐藏的库。
    const promise = Promise.all([
      api().Resources(inst, db, table),
      root ? api().DatabasePreferences(inst) : null,
    ])
      .then(([items, names]) => {
        if (version !== at) return []
        if (!Array.isArray(items) || items.some((s) => typeof s !== 'string' || !s.trim()))
          throw new Error('数据库对象列表无效，请重试')
        if (root) {
          if (names !== null && (!Array.isArray(names) || names.some((s) => typeof s !== 'string')))
            throw new Error('数据库显示偏好无效，请重试')
          settings.set(inst, names)
        }
        // 同名表只渲染和统计一次，保留原始顺序和大小写。
        cache.set(k, table ? items : [...new Set(items)])
        return inst === instance.value ? list(db, table) : []
      })
      .catch((e) => {
        if (at === version) {
          if (root) failures.set(inst, message(e))
          if (inst === instance.value) onError(message(e))
        }
        return []
      })
      .finally(() => {
        if (version === at) {
          requests.delete(k)
          pending.delete(k)
        }
      })
    requests.set(k, promise)
    return promise
  }

  async function savePreferences(inst: string, names: Preferences) {
    if (!inst || inst !== instance.value || !preferencesReady.value)
      throw new Error('请重新加载当前实例的数据库显示偏好')
    if (savingPreferences.value) throw new Error('正在保存数据库显示偏好')
    const value = names === null ? null : [...new Set(names)]
    savingPreferences.value = true
    try {
      await api().SaveDatabasePreferences(inst, value)
      settings.set(inst, value)
    } finally {
      savingPreferences.value = false
    }
  }

  const open = (db: string, table = '') => expanded.has(key(instance.value, db, table))
  async function expand(db: string, table = '', force = false) {
    const k = key(instance.value, db, table)
    if (open(db, table) && !force) {
      expanded.delete(k)
      return
    }
    expanded.add(k)
    return fetch(db, table)
  }

  function invalidate() {
    version++
    resetAccess()
    accessFilter.value = 'all'
    cache.clear()
    checks.clear()
    settings.clear()
    failures.clear()
    expanded.clear()
    pending.clear()
    requests.clear()
  }

  // 工作台清理仅保留正在使用的库列表和可见性偏好，不因清理立即重新联网。
  function clearCache() {
    if (refreshing.value || savingPreferences.value || busy()) return false
    const inst = instance.value
    const root = key(inst, '', '')
    const databases = cache.get(root)
    const names = settings.get(inst)
    const failure = failures.get(inst)
    invalidate()
    filter.value = ''
    if (databases && names !== undefined) {
      cache.set(root, databases)
      settings.set(inst, names)
    }
    if (failure) failures.set(inst, failure)
    return true
  }

  async function reload() {
    if (refreshing.value || savingPreferences.value) return
    refreshing.value = true
    invalidate()
    try {
      instances.value = (await api().Instances()) ?? []
      if (!instances.value.includes(instance.value)) instance.value = instances.value[0] ?? ''
      await fetch()
    } catch (e) {
      onError(message(e))
    } finally {
      refreshing.value = false
    }
  }
  function summary(db: string) {
    const inst = instance.value
    const entries = cache.get(key(inst, db, ''))
    return { listed: entries?.length, check: checks.get(key(inst, db)) }
  }

  // 仅由用户在统计窗口主动触发。失败时仍显示目录口径，绝不把未知数量填成 0。
  async function verifyTables(db: string) {
    const inst = instance.value,
      at = version,
      k = key(inst, db)
    if (!inst || !list().includes(db) || summary(db).listed === undefined || checks.get(k)?.busy) return
    checks.set(k, { busy: true })
    try {
      const value = await api().TableCounts(inst, db)
      if (at !== version) return
      if (!value || ![value.tables, value.views].every((n) => Number.isSafeInteger(n) && n >= 0))
        throw new Error('返回的表统计无效，请稍后重试')
      checks.set(k, { busy: false, value, checkedAt: Date.now() })
    } catch (e) {
      if (at === version) checks.set(k, { busy: false, error: message(e) })
    }
  }
  const filter = ref('')
  const tablesOnly = ref(false)
  const keyword = computed(() => filter.value.trim().toLowerCase())
  const matches = (s: string) => s.toLowerCase().includes(keyword.value)
  const tree = computed(() =>
    list()
      .map((db) => {
        const access = accessFor(instance.value, db)
        const nameOnly = tablesOnly.value && !!keyword.value
        const dbNameMatches = !nameOnly && matches(db)
        const skip = !keyword.value && accessFilter.value === 'all' && !open(db)
        const tables = (skip ? [] : list(db))
          .filter((t) => !nameOnly || matches(t))
          .map((t) => {
            const matched = dbNameMatches || nameOnly || matches(t)
            // 只有字段搜索需要遍历列。正常展开某张表时直接读取该行的缓存。
            const filtered = matched ? undefined : list(db, t).filter(matches)
            return {
              name: t,
              get columns() {
                return filtered ?? list(db, t)
              },
              matched,
              access: access.table(t),
            }
          })
          .filter((t) => (t.matched || t.columns.length) && matchesAccess(t.access))
        // 库名命中不能绕过权限筛选，匹配表的父库则始终保留。
        const full = dbNameMatches && access.matchesDatabase
        return { name: db, tables, full, access: access.database, ...summary(db) }
      })
      .filter((d) => d.full || d.tables.length),
  )
  return {
    accessFilter,
    readAccess,
    accessLoading,
    accessStatus,
    clearCache,
    recordAccess,
    tablesOnly,
    instances,
    instance,
    list,
    fetch,
    expand,
    open,
    busy,
    filter,
    tree,
    summary,
    verifyTables,
    refreshing,
    reload,
    allDatabases,
    preferences,
    preferencesReady,
    loadError,
    savingPreferences,
    savePreferences,
  }
}

// 对话框使用独立副本。搜索与批量调整只影响当前实例本次返回的库。
export function useDatabaseDraft(catalog: ReturnType<typeof useCatalog>) {
  const { instance, preferences, allDatabases } = catalog
  const search = ref('')
  const draft = ref<Set<string> | null>(null)
  watch(
    [instance, preferences],
    ([, names]) => {
      search.value = ''
      draft.value = names == null ? null : new Set(names)
    },
    { immediate: true },
  )
  const matches = computed(() => {
    const needle = search.value.trim().toLowerCase()
    return needle
      ? allDatabases.value.filter((db) => db.toLowerCase().includes(needle))
      : allDatabases.value
  })
  const available = computed(() => new Set(allDatabases.value))
  const missing = computed(() =>
    draft.value ? [...draft.value].filter((db) => !available.value.has(db)) : [],
  )
  const visibleCount = computed(() =>
    draft.value === null ? allDatabases.value.length : draft.value.size - missing.value.length,
  )
  function invert(names: string[]) {
    draft.value ??= new Set(allDatabases.value)
    const selected = draft.value
    for (const db of names) {
      if (selected.has(db)) selected.delete(db)
      else selected.add(db)
    }
  }
  function selectMatches() {
    draft.value = new Set([...missing.value, ...matches.value])
  }
  return { search, draft, matches, missing, visibleCount, invert, selectMatches }
}
