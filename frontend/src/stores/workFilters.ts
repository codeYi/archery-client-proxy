import { computed, ref } from 'vue'
import {
  api,
  message,
  type WorkFilterPreset,
  type WorkKind,
  type WorkTabFilters,
  type WorkUserCount,
} from '../bridge'

export function emptyTabFilters(): Record<WorkKind, WorkTabFilters> {
  const pending: WorkTabFilters = { activeId: '', presets: [] }
  return { sql: pending, access: pending, changes: { activeId: '', presets: [] } }
}

export function dedupeUsers(users: string[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of users) {
    const trimmed = raw.trim()
    if (!trimmed) continue
    const key = trimmed.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push(trimmed)
  }
  return out
}

export function parseManualUsers(input: string): string[] {
  if (!input.trim()) return []
  return dedupeUsers(input.split(/[,，、;；\r\n\t]+/))
}

export function mergeCandidateUsers(
  scanned: WorkUserCount[],
  rowOwners: string[],
  extraUsers: string[],
): WorkUserCount[] {
  const map = new Map<string, WorkUserCount>()
  for (const entry of scanned) {
    const name = entry.user.trim()
    if (!name) continue
    const key = name.toLowerCase()
    const prev = map.get(key)
    map.set(key, { user: prev?.user ?? name, count: Math.max(prev?.count ?? 0, entry.count) })
  }
  if (!scanned.length) {
    for (const owner of rowOwners) {
      const name = owner.trim()
      if (!name) continue
      const key = name.toLowerCase()
      const prev = map.get(key)
      map.set(key, { user: prev?.user ?? name, count: (prev?.count ?? 0) + 1 })
    }
  } else {
    for (const owner of rowOwners) {
      const name = owner.trim()
      if (!name) continue
      const key = name.toLowerCase()
      if (!map.has(key)) map.set(key, { user: name, count: 1 })
    }
  }
  for (const raw of extraUsers) {
    const name = raw.trim()
    if (!name) continue
    const key = name.toLowerCase()
    if (!map.has(key)) map.set(key, { user: name, count: 0 })
  }
  return [...map.values()].sort((a, b) => {
    if (a.count > 0 !== b.count > 0) return a.count > 0 ? -1 : 1
    if (b.count !== a.count) return b.count - a.count
    return a.user.localeCompare(b.user, 'zh-CN')
  })
}

function makePresetId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return 'wf-' + Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 8)
}

function normalizeLoadedTab(raw?: Partial<WorkTabFilters> | null): WorkTabFilters {
  const presets: WorkFilterPreset[] = Array.isArray(raw?.presets)
    ? raw!.presets
        .map((p) => ({
          id: String(p?.id ?? '').trim(),
          name: String(p?.name ?? '').trim(),
          users: dedupeUsers(Array.isArray(p?.users) ? p.users : []),
        }))
        .filter((p) => p.id && p.name && p.users.length > 0)
    : []
  const activeId = String(raw?.activeId ?? '').trim()
  return {
    activeId: presets.some((p) => p.id === activeId) ? activeId : '',
    presets,
  }
}

export function useWorkFilters() {
  // 条件和选中项只有一份。申请人计数与工单数据仍取自各自的列表。
  const initial = emptyTabFilters()
  const pending = ref(initial.sql)
  const changes = ref(initial.changes)
  const tabs = computed(() => ({ sql: pending.value, access: pending.value, changes: changes.value }))

  function setTab(kind: WorkKind, tab: WorkTabFilters) {
    if (kind === 'changes') changes.value = tab
    else pending.value = tab
  }

  const scannedUsers = ref<Record<WorkKind, WorkUserCount[]>>({
    sql: [],
    access: [],
    changes: [],
  })
  const ready = ref(false)
  const saving = ref(false)
  const loadingUsers = ref(false)
  const filterError = ref('')
  let userLoadSeq = 0

  async function init() {
    if (ready.value) return
    try {
      const client = api()
      if (typeof client.WorkFilters === 'function') {
        const loaded = await client.WorkFilters()
        pending.value = normalizeLoadedTab(loaded?.sql?.presets?.length ? loaded.sql : loaded?.access)
        changes.value = normalizeLoadedTab(loaded?.changes)
      }
      filterError.value = ''
    } catch (e) {
      filterError.value = message(e)
    } finally {
      ready.value = true
    }
  }

  function activePreset(kind: WorkKind): WorkFilterPreset | undefined {
    const tab = tabs.value[kind]
    if (!tab.activeId) return undefined
    return tab.presets.find((p) => p.id === tab.activeId)
  }

  function recordScannedUsers(kind: WorkKind, users?: WorkUserCount[] | null) {
    if (!Array.isArray(users) || !users.length) return
    scannedUsers.value = { ...scannedUsers.value, [kind]: users }
  }

  async function refreshCandidates(kind: WorkKind) {
    const client = api()
    if (typeof client.WorkUsers !== 'function') return
    const seq = ++userLoadSeq
    loadingUsers.value = true
    try {
      const users = await client.WorkUsers(kind)
      if (seq === userLoadSeq && Array.isArray(users)) {
        scannedUsers.value = { ...scannedUsers.value, [kind]: users }
      }
    } catch {
      // 保留当前已知候选人，不打断编辑流程
    } finally {
      if (seq === userLoadSeq) loadingUsers.value = false
    }
  }

  async function persistTab(kind: WorkKind, nextTab: WorkTabFilters): Promise<boolean> {
    saving.value = true
    filterError.value = ''
    try {
      const client = api()
      if (typeof client.SaveWorkFilters === 'function') {
        await client.SaveWorkFilters(kind, nextTab)
      }
      setTab(kind, nextTab)
      return true
    } catch (e) {
      filterError.value = message(e)
      return false
    } finally {
      saving.value = false
    }
  }

  async function selectPreset(kind: WorkKind, presetId: string): Promise<boolean> {
    const current = tabs.value[kind]
    const nextId = presetId && current.presets.some((p) => p.id === presetId) ? presetId : ''
    if (current.activeId === nextId) return true
    const prev = current
    const nextTab: WorkTabFilters = { ...current, activeId: nextId }
    // 先立即切换本地选中态以保证快捷查询响应无延迟，同时持久化记住选择
    setTab(kind, nextTab)
    const ok = await persistTab(kind, nextTab)
    if (!ok) {
      setTab(kind, prev)
    }
    return ok
  }

  async function savePreset(
    kind: WorkKind,
    draft: { id?: string; name: string; users: string[] },
    activate = true,
  ): Promise<{ ok: boolean; error?: string; preset?: WorkFilterPreset }> {
    const name = draft.name.trim()
    if (!name || [...name].length > 40) {
      return { ok: false, error: '请填写 1 至 40 字的条件名称' }
    }
    const users = dedupeUsers(draft.users)
    if (!users.length) {
      return { ok: false, error: '请至少选择或添加 1 位申请人' }
    }
    if (users.length > 200) {
      return { ok: false, error: '单个筛选条件最多包含 200 位申请人' }
    }
    const current = tabs.value[kind]
    const duplicate = current.presets.find(
      (p) => p.id !== draft.id && p.name.toLowerCase() === name.toLowerCase(),
    )
    if (duplicate) {
      return { ok: false, error: '已存在同名条件「' + duplicate.name + '」' }
    }

    const id = draft.id?.trim() || makePresetId()
    const preset: WorkFilterPreset = { id, name, users }
    const exists = current.presets.some((p) => p.id === id)
    const presets = exists
      ? current.presets.map((p) => (p.id === id ? preset : p))
      : [...current.presets, preset]
    const nextTab: WorkTabFilters = {
      activeId: activate ? id : current.activeId,
      presets,
    }
    const ok = await persistTab(kind, nextTab)
    if (!ok) return { ok: false, error: filterError.value || '保存筛选条件失败' }
    return { ok: true, preset }
  }

  async function deletePreset(kind: WorkKind, id: string): Promise<{ ok: boolean; wasActive: boolean }> {
    const current = tabs.value[kind]
    const wasActive = current.activeId === id
    const presets = current.presets.filter((p) => p.id !== id)
    const nextTab: WorkTabFilters = {
      activeId: wasActive ? '' : current.activeId,
      presets,
    }
    const ok = await persistTab(kind, nextTab)
    return { ok, wasActive }
  }

  return {
    tabs,
    scannedUsers,
    ready,
    saving,
    loadingUsers,
    filterError,
    init,
    activePreset,
    recordScannedUsers,
    refreshCandidates,
    selectPreset,
    savePreset,
    deletePreset,
  }
}
