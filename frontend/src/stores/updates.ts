import { computed, reactive } from 'vue'
import { api, message, type UpdateProgress, type UpdateResult, type UpdateSettings } from '../bridge'

const storageKey = 'archery-desktop.update-repository'
const hour = 60 * 60 * 1000

export function createUpdates() {
  const state = reactive({
    visible: false,
    build: undefined as UpdateSettings | undefined,
    repository: '',
    result: undefined as UpdateResult | undefined,
    checking: false,
    downloading: false,
    progress: undefined as UpdateProgress | undefined,
    canceling: false,
    saved: '',
    error: '',
  })
  const percent = computed(() => {
    const total = state.result?.size
    return total && state.progress ? Math.floor((state.progress.downloaded / total) * 100) : 0
  })
  let timer: number | undefined
  let running = false

  function schedule(delay: number) {
    window.clearTimeout(timer)
    if (running && state.repository) {
      timer = window.setTimeout(() => {
        if (state.visible || state.downloading) schedule(10 * 60 * 1000)
        else void check(state.repository)
      }, delay)
    }
  }

  async function start() {
    running = true
    try {
      state.build = await api().UpdateSettings()
      state.repository = state.build.repository || localStorage.getItem(storageKey) || ''
      if (state.repository) await check(state.repository)
    } catch (err) {
      state.error = message(err)
    }
  }

  function stop() {
    running = false
    window.clearTimeout(timer)
  }

  async function check(repository: string) {
    if (!state.build || state.checking || state.downloading) return
    const repo = repository.trim()
    state.checking = true
    state.error = ''
    state.result = undefined
    state.saved = ''
    try {
      state.result = await api().CheckUpdate(repo)
      state.repository = repo
      if (!state.build.repository) localStorage.setItem(storageKey, repo)
    } catch (err) {
      state.error = message(err)
    } finally {
      state.checking = false
      const waiting = state.result?.tag && !state.result.ready
      schedule(waiting ? 10 * 60 * 1000 : 6 * hour)
    }
  }

  function clearRepository() {
    if (state.build?.repository || state.checking || state.downloading) return
    localStorage.removeItem(storageKey)
    state.repository = ''
    state.result = undefined
    state.error = ''
    state.saved = ''
    window.clearTimeout(timer)
  }

  async function download() {
    if (!state.result?.ready || state.downloading || state.checking) return
    state.downloading = true
    state.error = ''
    let unsubscribe: (() => void) | undefined
    try {
      unsubscribe = window.runtime?.EventsOn?.('update:progress', (progress) => {
        state.progress = progress
      })
      state.saved = await api().DownloadUpdate(state.result.tag)
    } catch (err) {
      if (!state.canceling) state.error = message(err)
    } finally {
      unsubscribe?.()
      state.progress = undefined
      state.downloading = false
      state.canceling = false
    }
  }

  async function cancel() {
    if (!state.downloading || state.canceling) return
    state.canceling = true
    try {
      await api().CancelUpdate()
    } catch (err) {
      state.canceling = false
      state.error = message(err)
    }
  }

  async function showFolder() {
    try {
      await api().OpenUpdateFolder()
    } catch (err) {
      state.error = message(err)
    }
  }

  return { state, percent, start, stop, check, clearRepository, download, cancel, showFolder }
}

export const updates = createUpdates()
