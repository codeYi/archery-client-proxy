import { h } from 'vue'
import { renderToString, type SSRContext } from 'vue/server-renderer'
import { expect, it } from 'vitest'
import TabContextMenu from './TabContextMenu.vue'

it.each([
  { index: 0, total: 1, counts: [1, 0, 0, 0, 1] },
  { index: 0, total: 5, counts: [1, 4, 0, 4, 5] },
  { index: 1, total: 5, counts: [1, 4, 1, 3, 5] },
  { index: 4, total: 5, counts: [1, 4, 4, 0, 5] },
])(
  '右键菜单按目标位置显示可关闭的标签数并禁用空范围（$index / $total）',
  async ({ index, total, counts }) => {
    const ctx: SSRContext = {}
    await renderToString(h(TabContextMenu, { x: 16, y: 42, index, total, name: '订单' }), ctx)
    const html = ctx.teleports?.body ?? ''
    expect(html).toContain('订单 的标签菜单')
    const buttons = html.match(/<button [^>]*>/g) ?? []
    expect(buttons).toHaveLength(5)
    const labels = ['关闭当前', '关闭其他', '关闭左侧', '关闭右侧', '全部关闭']
    for (const [i, button] of buttons.entries()) {
      expect(button).toContain('aria-label="' + labels[i] + '"')
      expect(button).toContain(counts[i] + ' 个标签')
      expect(button.includes('disabled')).toBe(counts[i] === 0)
    }
  },
)
