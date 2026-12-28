import { h } from 'vue'
import { renderToString, type SSRContext } from 'vue/server-renderer'
import { afterEach, expect, it, vi } from 'vitest'
import TableInfo from './TableInfo.vue'
import { useDescriptions } from '../stores/descriptions'

const props = { instance: 'demo-east', database: 'commerce', table: 'orders' }
async function render(describe?: ReturnType<typeof useDescriptions>['describe']) {
  const ctx: SSRContext = {}
  await renderToString(h(TableInfo, { ...props, describe }), ctx)
  return ctx.teleports?.body
}

afterEach(() => vi.unstubAllGlobals())

it('指定表结构提供方时，按原对象读取并提示缓存时效和刷新操作', async () => {
  const describe = vi.fn().mockResolvedValue('示例')
  const html = await render(describe)
  expect(describe).toHaveBeenCalledWith('demo-east', 'commerce', 'orders', false)
  expect(html).toContain('表结构最多缓存 60 秒')
  expect(html).toContain('aria-label="刷新表结构"')
})

it('没有提供方时沿用原生接口并隐藏缓存提示', async () => {
  const Describe = vi.fn().mockResolvedValue('示例')
  vi.stubGlobal('window', { go: { desktop: { App: { Describe } } } })
  const html = await render()
  expect(Describe).toHaveBeenCalledWith('demo-east', 'commerce', 'orders')
  expect(html).not.toContain('缓存')
  expect(html).toContain('aria-label="刷新表结构"')
})
