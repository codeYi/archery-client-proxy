import { ref } from 'vue'
import { it, afterEach, expect, vi } from 'vitest'
import { useTabs } from './tabs'
import { closeIds, useTabClosing } from './tabClosing'
import type { Favorite } from '../bridge'

function setup() {
  const Release = vi.fn().mockResolvedValue(undefined)
  vi.stubGlobal('window', { go: { desktop: { App: { Release } } } })
  const s = useTabs(vi.fn())
  const a = s.tab.value
  a.instance = 'east'
  a.database = 'db'
  const b = s.add('east', 'db')!
  const c = s.add('east', 'db')!
  const d = s.add('east', 'db')!
  const favorites = ref<Favorite[]>([])
  const dispose = vi.fn()
  const q = useTabClosing(s, favorites, dispose)
  return { s, q, a, b, c, d, favorites, Release, dispose }
}
afterEach(() => vi.unstubAllGlobals())

it('按右键命中的页签划定范围，不依赖活动页', () => {
  const { s, a, b, c, d } = setup()
  expect(closeIds(s.tabs, b.id, 'left')).toEqual([a.id])
  expect(closeIds(s.tabs, b.id, 'right')).toEqual([c.id, d.id])
  expect(closeIds(s.tabs, b.id, 'others')).toEqual([a.id, c.id, d.id])
  expect(closeIds(s.tabs, b.id, 'current')).toEqual([b.id])
  expect(closeIds(s.tabs, b.id, 'all')).toEqual([a.id, b.id, c.id, d.id])
  expect(closeIds(s.tabs, '不存在', 'all')).toEqual([])
})

it('零标签时不自动创建查询，真正新建时保留序号连续和空白编辑器', () => {
  const { s, q, d, Release, dispose } = setup()
  q.begin(d.id, 'all')
  expect(s.tabs).toHaveLength(0)
  expect(s.selected.value).toBe('')
  expect(s.tab.value).toMatchObject({ instance: 'east', database: 'db', id: '', sql: '' })
  expect(q.current.value).toBeUndefined()
  expect(dispose).toHaveBeenCalledTimes(4)
  expect(Release).toHaveBeenCalledTimes(4)
  q.confirm(d.id)
  expect(Release).toHaveBeenCalledTimes(4)
  const next = s.add('east', 'db')!
  expect(next.id).toBe(String(Number(d.id) + 1))
  expect(s.tab.value).toBe(next)
  s.close(next)
  expect(s.tabs).toHaveLength(0)
})

it('按顺序停在有输入和运行中的标签，取消留下本页及后续页，旧事件无效', () => {
  const { s, q, a, b, c, d, Release } = setup()
  b.sql = 'select 1'
  c.busy = true
  q.begin(c.id, 'all')
  expect(Release.mock.calls).toEqual([[a.id]])
  expect(s.tab.value).toBe(b)
  expect(q.current.value).toBe(b)
  expect(q.remaining.value).toBe(2)
  q.begin(d.id, 'left')
  q.confirm(b.id)
  expect(s.tab.value).toBe(c)
  q.confirm(b.id)
  expect(q.current.value).toBe(c)
  q.cancel()
  q.confirm(c.id)
  expect(q.current.value).toBeUndefined()
  expect(s.tabs.map((t) => t.id)).toEqual([c.id, d.id])
  expect(Release.mock.calls).toEqual([[a.id], [b.id]])
})

it('已收藏内容和编辑后清空的收藏均需确认，关闭标签不移除收藏', () => {
  const { s, q, a, b, c, d, favorites } = setup()
  favorites.value = [{ instance: 'east', database: 'db', sql: 'select 1', alias: '检查' }]
  a.sql = 'select 1'
  c.favorite = favorites.value[0]
  q.begin(b.id, 'others')
  expect(q.current.value).toBe(a)
  expect(q.favorite.value?.alias).toBe('检查')
  q.confirm(a.id)
  expect(q.current.value).toBe(c)
  expect(q.favorite.value?.alias).toBe('检查')
  const created = s.add('east', 'db')!
  q.confirm(c.id)
  expect(s.tab.value).toBe(b)
  expect(s.tabs.map((t) => t.id)).toEqual([b.id, created.id])
  expect(s.tabs).not.toContain(d)
  expect(favorites.value[0].sql).toBe('select 1')
})

it('保留选定的基准标签，单独关闭非活动页时恢复原活动页', () => {
  const { s, q, a, b, c, d } = setup()
  b.sql = 'select 2'
  q.begin(b.id, 'current')
  expect(s.tab.value).toBe(b)
  q.confirm(b.id)
  expect(s.tab.value).toBe(d)
  q.begin(c.id, 'right')
  expect(s.tabs.map((t) => t.id)).toEqual([a.id, c.id])
  expect(s.tab.value).toBe(c)
  q.begin(c.id, 'left')
  expect(s.tabs.map((t) => t.id)).toEqual([c.id])
})
