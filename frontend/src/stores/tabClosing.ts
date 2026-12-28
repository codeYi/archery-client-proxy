import { computed, ref, type Ref } from 'vue'
import type { Tab, useTabs } from './tabs'
import type { Favorite } from '../bridge'

export type CloseAction = 'current' | 'others' | 'left' | 'right' | 'all'

// 固定点击时的顺序和范围。后续删除、选中、异步加载都不能扩大这次操作。
export function closeIds(tabs: Tab[], id: string, action: CloseAction) {
  const i = tabs.findIndex((t) => t.id === id)
  if (i < 0) return []
  const ids = tabs.map((t) => t.id)
  switch (action) {
    case 'current':
      return [id]
    case 'others':
      return ids.filter((item) => item !== id)
    case 'left':
      return ids.slice(0, i)
    case 'right':
      return ids.slice(i + 1)
    case 'all':
      return ids
  }
}

export function useTabClosing(
  { tabs, selected, close }: ReturnType<typeof useTabs>,
  favorites: Ref<Favorite[]>,
  dispose: (id: string) => void,
) {
  const pending = ref<string[]>([])
  const current = computed(() => tabs.find((t) => t.id === pending.value[0]))
  const remaining = computed(() => Math.max(0, pending.value.length - 1))
  const favorite = computed(() => {
    const t = current.value
    if (!t) return
    if (t.favorite && favorites.value.includes(t.favorite)) return t.favorite
    return favorites.value.find(
      (f) => f.instance === t.instance && f.database === t.database && f.sql === t.sql,
    )
  })
  let restore = ''

  function cancel() {
    pending.value = []
    restore = ''
  }

  function remove(t: Tab) {
    dispose(t.id)
    close(t)
  }

  function advance() {
    while (pending.value.length) {
      const t = current.value
      if (t && (t.busy || t.sql.trim() || favorite.value)) {
        selected.value = t.id
        return
      }
      pending.value.shift()
      if (t) remove(t)
    }
    if (restore && tabs.some((t) => t.id === restore)) selected.value = restore
    cancel()
  }

  function begin(id: string, action: CloseAction) {
    if (pending.value.length) return
    const ids = closeIds(tabs, id, action)
    if (!ids.length) return
    restore = action === 'current' ? selected.value : id
    pending.value = ids
    advance()
  }

  function confirm(id: string) {
    // 旧对话框的迟到事件不能确认下一页。
    const t = current.value
    if (!t || t.id !== id) return
    pending.value.shift()
    remove(t)
    advance()
  }

  return { begin, current, remaining, favorite, confirm, cancel }
}
