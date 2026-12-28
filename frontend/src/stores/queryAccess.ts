import { ref, computed, shallowRef, reactive, getCurrentScope, onScopeDispose } from 'vue'
import { api, type AccessGrant, type AccessSnapshot } from '../bridge'

export type AccessFilter = 'all' | 'granted' | 'denied' | 'missing' | 'unknown'
export type AccessBadge = {
  kind: Exclude<AccessFilter, 'all'> | 'full' | 'partial' | 'verified' | 'loading'
  label: string
  title: string
}
type Grants = { database: AccessGrant[]; tables: Map<string, AccessGrant[]> }
const key = (inst: string, db: string) => JSON.stringify([inst, db])

// 一次按实例、库和表建索引。对象树搜索和展开不再请求权限列表。
function indexGrants(rows: AccessGrant[]) {
  const byDatabase = new Map<string, Grants>()
  for (const grant of rows) {
    const id = key(grant.instance, grant.database)
    let db = byDatabase.get(id)
    if (!db) {
      db = { database: [], tables: new Map() }
      byDatabase.set(id, db)
    }
    if (!grant.table) db.database.push(grant)
    else {
      const entries = db.tables.get(grant.table) ?? []
      entries.push(grant)
      db.tables.set(grant.table, entries)
    }
  }
  return byDatabase
}

function details(level: string, rows?: AccessGrant[]) {
  if (!rows?.length) return ''
  const text = rows
    .slice(0, 3)
    .map((r) => r.limit + ' 行，有效至 ' + r.expires)
    .join('、')
  return level + '授权 ' + text + (rows.length > 3 ? ' 等 ' + rows.length + ' 条' : '')
}

export function useQueryAccess() {
  const accessFilter = ref<AccessFilter>('all')
  const snapshot = shallowRef<AccessSnapshot>()
  const loading = ref(false)
  const accessStatus = ref('')
  const grants = computed(() => indexGrants(snapshot.value?.grants ?? []))
  // 本次实际的单表查询可以补充角色权限，也可覆盖已撤销但尚未刷新的记录。
  type Observation = { allowed: boolean; generation: number }
  const observed = reactive(new Map<string, Map<string, Observation>>())
  let generation = 0
  function reset() {
    generation++
    accessStatus.value = ''
    snapshot.value = undefined
    observed.clear()
    loading.value = false
  }
  // 授权有效期按日计算，跨天废弃旧快照，避免展示昨天的授权。
  if (getCurrentScope()) {
    let timer: number
    function schedule() {
      const next = new Date()
      next.setHours(24, 0, 0, 0)
      timer = window.setTimeout(
        () => {
          reset()
          schedule()
        },
        Math.max(1000, next.getTime() - Date.now()),
      )
    }
    schedule()
    onScopeDispose(() => {
      window.clearTimeout(timer)
      reset()
    })
  }

  async function readAccess() {
    const at = ++generation
    accessStatus.value = ''
    snapshot.value = undefined
    loading.value = true
    try {
      const data = await api().QueryAccess()
      if (at !== generation) return
      if (!Array.isArray(data?.grants)) throw new Error()
      snapshot.value = data
      // 仅用明确的新授权更新较早的拒绝。列表可能不含角色权限，保留其余查询结果。
      for (const [id, results] of observed) {
        const [inst] = JSON.parse(id) as [string, string]
        const own = grants.value.get(id)
        const full = own?.database.length || grants.value.get(key(inst, '*'))?.database.length
        for (const [table, result] of results)
          if (!result.allowed && result.generation < at && (full || own?.tables.has(table)))
            results.delete(table)
        if (!results.size) observed.delete(id)
      }
      accessStatus.value = data.complete ? '授权已同步' : '仅显示已核实的授权'
    } catch {
      if (at === generation) accessStatus.value = '同步失败，仍可正常使用目录'
    } finally {
      if (at === generation) loading.value = false
    }
  }

  function recordAccess(instance: string, db: string, table: string, allowed: boolean) {
    if (!instance || !db || !table) return
    const id = key(instance, db)
    if (!observed.has(id)) observed.set(id, new Map())
    observed.get(id)!.set(table, { allowed, generation })
  }

  const fallback = computed<AccessBadge>(() => {
    if (!loading.value && !snapshot.value)
      return {
        kind: 'unknown',
        label: accessFilter.value === 'unknown' ? '待核实' : '',
        title: '尚未核实此对象的查询权限，可点击“同步”读取授权记录',
      }
    if (loading.value)
      return { kind: 'loading', label: '核对中', title: '正在读取当前账号的查询授权记录' }
    if (snapshot.value?.complete)
      return {
        kind: 'missing',
        label: '未列出',
        title: '当前账号没有对应的直接授权记录，角色权限仍可能允许查询。查看表结构不受此标记限制。',
      }
    return {
      kind: 'unknown',
      label: '待核实',
      title: '当前账号的有效查询授权未能完整核实，可手动同步授权后重试。',
    }
  })

  function accessFor(instance: string, db: string) {
    const id = key(instance, db)
    const own = grants.value.get(id)
    const all = grants.value.get(key(instance, '*'))
    const recent = observed.get(id)
    const included = new Set(own?.tables.keys())
    let hasDenied = false
    recent?.forEach(({ allowed }, table) => {
      if (allowed) included.add(table)
      else {
        included.delete(table)
        hasDenied = true
      }
    })
    const inherited = [details('实例', all?.database), details('库', own?.database)]
      .filter(Boolean)
      .join('。')
    let database = fallback.value
    if (inherited && !hasDenied) database = { kind: 'full', label: '整库', title: inherited }
    else if (inherited && hasDenied)
      database = {
        kind: 'unknown',
        label: '待核实',
        title: '整库有授权记录，但最近有表查询被拒绝，请刷新授权记录。',
      }
    else if (included.size)
      database = {
        kind: 'partial',
        label: '按表',
        title: '已知有 ' + included.size + ' 张表有授权记录或查询成功，未确认整库授权。',
      }

    function table(name: string): AccessBadge {
      const result = recent?.get(name)?.allowed
      if (result === false)
        return {
          kind: 'denied',
          label: '未授权',
          title: '最近一次单表数据查询被明确拒绝，仍可尝试查看表结构。',
        }
      const specific = details('表', own?.tables.get(name))
      if (specific || inherited)
        return {
          kind: 'granted',
          label: '已授权',
          title: [inherited, specific].filter(Boolean).join('。'),
        }
      if (result)
        return {
          kind: 'verified',
          label: '可查询',
          title: '本次会话中该表的单表数据查询已成功，可能来自角色权限。',
        }
      return fallback.value
    }
    // 直接输入 SQL 也能留下拒绝记录，此时表目录可能还没展开。
    const matchesDatabase = matchesAccess(database) || (accessFilter.value === 'denied' && hasDenied)
    return { database, table, matchesDatabase }
  }

  function matchesAccess(badge: AccessBadge) {
    if (accessFilter.value === 'all') return true
    if (badge.kind === 'verified' || badge.kind === 'full' || badge.kind === 'partial')
      return accessFilter.value === 'granted'
    return accessFilter.value === badge.kind
  }

  return {
    accessFilter,
    readAccess,
    resetAccess: reset,
    accessLoading: loading,
    accessStatus,
    recordAccess,
    accessFor,
    matchesAccess,
  }
}
