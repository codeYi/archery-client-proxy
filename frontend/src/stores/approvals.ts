import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { api, message } from '../bridge'

// 数字来自个人待办，不从组内可见变更或申请记录猜测。刷新失败时保留上次结果并提示。
export function approvalCounts() {
  const counts = ref({ sql: 0, access: 0 })
  const error = ref('')
  const total = computed(() => counts.value.sql + counts.value.access)
  let generation = 0
  let pending = false
  async function refresh(force = false) {
    if (pending && !force) return
    const version = ++generation
    pending = true
    try {
      const client = api()
      const [sql, access] = await Promise.all([
        client.WorkPage('sql', 0, true),
        client.WorkPage('access', 0, true),
      ])
      if (version !== generation) return
      counts.value = { sql: sql.total, access: access.total }
      error.value = ''
    } catch (e) {
      if (version === generation) error.value = message(e)
    } finally {
      if (version === generation) pending = false
    }
  }
  function stop() {
    generation++
    pending = false
  }
  return { counts, total, error, refresh, stop }
}

export function useApprovals() {
  const state = approvalCounts()
  let timer: number
  function poll() {
    if (!document.hidden) void state.refresh()
  }
  onMounted(() => {
    poll()
    timer = window.setInterval(poll, 60000)
    document.addEventListener('visibilitychange', poll)
  })
  onBeforeUnmount(() => {
    window.clearInterval(timer)
    document.removeEventListener('visibilitychange', poll)
    state.stop()
  })
  return state
}
