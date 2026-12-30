import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { api, message, type MCPState } from '../bridge'

// 轮询只读取本机状态。开始保存或处理配对时，作废仍在途的旧状态。
export function mcpStatus() {
  const state = shallowRef<MCPState>()
  const pending = computed(() => state.value?.clients.filter((c) => !c.paired).length ?? 0)
  const enabled = computed(() => !!state.value?.enabled)
  const busy = ref(false)
  const error = ref('')
  const refreshError = ref('')
  let reading = false
  let generation = 0

  function accept(s: MCPState) {
    state.value = {
      ...s,
      settings: { ...s.settings, scopes: s.settings.scopes ?? [] },
      clients: s.clients ?? [],
      logs: s.logs ?? [],
    }
    refreshError.value = ''
  }
  async function refresh() {
    if (reading || busy.value) return
    const at = generation
    reading = true
    try {
      const s = await api().MCPStatus()
      if (at === generation) accept(s)
    } catch (e) {
      if (at === generation) refreshError.value = message(e)
    } finally {
      reading = false
    }
  }
  async function update(action: () => Promise<MCPState>) {
    if (busy.value) return false
    generation++
    busy.value = true
    error.value = ''
    try {
      accept(await action())
      return true
    } catch (e) {
      error.value = message(e)
      return false
    } finally {
      busy.value = false
    }
  }
  return { state, enabled, pending, busy, error, refreshError, refresh, update }
}

export function useMCP(open: () => boolean) {
  const service = mcpStatus()
  let timer: number
  watch([open, service.enabled], ([visible, enabled]) => {
    window.clearInterval(timer)
    if (!visible && !enabled) return
    if (visible) void service.refresh()
    if (enabled) timer = window.setInterval(service.refresh, visible ? 1500 : 4000)
  })
  onBeforeUnmount(() => window.clearInterval(timer))
  return service
}

// 实例和数据库切换都可在请求完成前发生，旧请求不能覆盖当前可勾选的表。
export function mcpCatalog() {
  const instance = ref('')
  const database = ref('')
  const instances = ref<string[]>([])
  const databases = ref<string[]>([])
  const tables = ref<string[]>([])
  const loading = ref(false)
  const error = ref('')
  let generation = 0
  async function load(target = '', db = '', refresh = false) {
    const at = ++generation
    const reloadDB = refresh || instance.value !== target
    instance.value = target
    database.value = db
    if (reloadDB) databases.value = []
    tables.value = []
    loading.value = true
    error.value = ''
    try {
      if (refresh || !instances.value.length) {
        const names = (await api().Instances()) ?? []
        if (at !== generation) return
        instances.value = names
      }
      if (!target) return
      if (!instances.value.includes(target)) throw new Error('当前账号未列出该实例')
      if (reloadDB || !databases.value.length) {
        const names = (await api().Resources(target, '', '')) ?? []
        if (at !== generation) return
        databases.value = names
      }
      if (!db) return
      if (!databases.value.includes(db)) throw new Error('当前实例未列出该库')
      const names = (await api().Resources(target, db, '')) ?? []
      if (at === generation) tables.value = names
    } catch (e) {
      if (at === generation) error.value = message(e)
    } finally {
      if (at === generation) loading.value = false
    }
  }
  return { instance, database, instances, databases, tables, loading, error, load }
}
