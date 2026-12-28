import { h } from 'vue'
import { version as release } from '../../package.json'
import { renderToString, type SSRContext } from 'vue/server-renderer'
import { afterEach, expect, it, vi } from 'vitest'
import DeveloperMode from './DeveloperMode.vue'
import ScreenWatermark from './ScreenWatermark.vue'

afterEach(() => vi.useRealTimers())

it.each([release, 'v' + release])('版本 %s 仅显示一个版本号，默认不打开设置窗口', async (version) => {
  const ctx: SSRContext = {}
  const html = await renderToString(
    h(DeveloperMode, {
      version,
      enabled: false,
      user: 'demo-user',
      busy: false,
      error: '',
      demo: true,
      blocked: false,
    }),
    ctx,
  )
  expect(html).toContain('>v' + release + '</button>')
  expect(html).not.toContain('开发者模式')
  expect(html).not.toContain('title=')
  expect(ctx.teleports?.body).not.toContain('demo-user')
  expect(ctx.teleports?.body).not.toContain('开发者模式')
})

it('其他面板打开时版本按钮禁用，水印继续覆盖工作台，设置入口仍隐藏', async () => {
  const ctx: SSRContext = {}
  const html = await renderToString(
    h(DeveloperMode, {
      version: release,
      enabled: true,
      user: 'demo-user',
      busy: false,
      error: '',
      demo: true,
      blocked: true,
    }),
    ctx,
  )
  expect(html).toMatch(/<button [^>]*disabled[^>]*>v[^<]+<\/button>/)
  expect(html).toContain('>v' + release + '</button>')
  expect(html).not.toContain('开发者模式')
  expect(ctx.teleports?.body).toContain('demo-user')
  expect(ctx.teleports?.body).not.toContain('role="dialog"')
})

it('水印显示转义后的姓名和账号、本地日期和补零时间，主窗口与对话框不共用图案编号', async () => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date(2027, 0, 2, 3, 4, 5))
  const user = '张<三>& 100001'
  const html = await renderToString(
    h('div', [h(ScreenWatermark, { user }), h(ScreenWatermark, { user })]),
  )
  expect(html).toContain('张&lt;三&gt;&amp; 100001 2027-01-02')
  expect(html).toContain('03:04:05')
  expect(html).toContain('aria-hidden="true"')
  const ids = Array.from(html.matchAll(/<pattern id="([^"]+)"/g), (m) => m[1])
  expect(new Set(ids).size).toBe(2)
  for (const id of ids) expect(html).toContain('url(#' + id + ')')
})
