import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { afterEach, expect, it, vi } from 'vitest'
import { useCatalog } from '../stores/catalog'
import { useTabs } from '../stores/tabs'
import ObjectTree from './ObjectTree.vue'
import DatabasePreferences from './DatabasePreferences.vue'

afterEach(() => vi.unstubAllGlobals())

it('隐藏全部后对象树保留恢复入口，面板仍列出全部库并提示未返回的库', async () => {
  const App = {
    Instances: async () => ['mysql-read'],
    Resources: async () => ['first_db', 'second_db'],
    DatabasePreferences: async () => ['offline_db'],
  }
  vi.stubGlobal('window', { go: { desktop: { App } } })
  const catalog = useCatalog(vi.fn())
  await catalog.reload()
  const { tab } = useTabs(vi.fn())
  const tree = await renderToString(h(ObjectTree, { catalog, tab: tab.value }))
  expect(tree).toContain('调整显示偏好')
  expect(tree).toContain('0/2')
  expect(tree).not.toContain('first_db')
  const form = await renderToString(h(DatabasePreferences, { catalog, demo: true }))
  expect(form).toContain('mysql-read')
  expect(form).toContain('仅本次演示有效')
  expect(form).toContain('first_db')
  expect(form).toContain('second_db')
  expect(form).toContain('另保留 1 个')
  expect(form).toContain('恢复全部')
})

it('无法读取显示偏好时可重试，保存和清空操作不可用', async () => {
  const App = {
    Resources: async () => ['first_db'],
    DatabasePreferences: vi.fn().mockRejectedValue(new Error('读取失败')),
  }
  vi.stubGlobal('window', { go: { desktop: { App } } })
  const catalog = useCatalog(vi.fn())
  catalog.instance.value = 'mysql-read'
  await catalog.fetch()
  const form = await renderToString(h(DatabasePreferences, { catalog, demo: false }))
  expect(form).toContain('读取失败')
  expect(form).toContain('重试')
  expect(form).not.toContain('first_db')
  expect(form).not.toContain('清空')
  expect(form).toMatch(/<button class="primary" disabled[^>]*>/)
})
