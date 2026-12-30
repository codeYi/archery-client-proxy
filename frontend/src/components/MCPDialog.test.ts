import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { afterEach, expect, it, vi } from 'vitest'
import type { MCPState } from '../bridge'
import { mcpCatalog, mcpStatus } from '../stores/mcp'
import MCPDialog from './MCPDialog.vue'

afterEach(() => vi.unstubAllGlobals())

function snapshot(enabled = false): MCPState {
  return {
    enabled,
    settings: {
      scopes: [],
      pairMinutes: 2,
      idleMinutes: 60,
      maxClients: 8,
      maxRows: 100,
      allowDetails: false,
      rules: '',
    },
    clients: [],
    logs: [],
    config: '[mcp_servers.archery]',
  }
}

it('首次打开未授权任何库表，不允许开启，列出五个管理入口', async () => {
  const service = mcpStatus()
  await service.update(async () => snapshot())
  const html = await renderToString(h(MCPDialog, { service, demo: true, instance: '', database: '' }))
  for (const tab of ['连接与配对', '访问范围', '查询策略', '智能体规范', '调用记录']) {
    expect(html).toContain(tab)
  }
  expect(html).toContain('[mcp_servers.archery]')
  expect(html).toMatch(/<button class="primary" disabled[^>]*>/)
  expect(html).toContain('前往选择库表')
})

it('配对码仅供当前请求核对，不能信任缺少指纹的连接', async () => {
  const state = snapshot(true)
  state.clients.push(
    { id: 'pending', code: '123456', fingerprint: '', expires: '12:00', paired: false },
    { id: 'paired', code: '654321', fingerprint: '', expires: '', paired: true },
  )
  const service = mcpStatus()
  await service.update(async () => state)
  expect(service.pending.value).toBe(1)
  const html = await renderToString(h(MCPDialog, { service, demo: true, instance: '', database: '' }))
  expect(html).toContain('123456')
  expect(html).not.toContain('654321')
  expect(html).toContain('允许本次')
  expect(html).not.toMatch(/信任至退出\s*<\/button>/)
  expect(html).toContain('断开连接')
  expect(html).toMatch(/<fieldset disabled/)
})

it('停用服务后，旧轮询不能恢复运行状态', async () => {
  let resolve!: (value: MCPState) => void
  const request = new Promise<MCPState>((done) => (resolve = done))
  vi.stubGlobal('window', { go: { desktop: { App: { MCPStatus: () => request } } } })
  const service = mcpStatus()
  const poll = service.refresh()
  await service.update(async () => snapshot(false))
  resolve(snapshot(true))
  await poll
  expect(service.enabled.value).toBe(false)
})

it('即使数据库同名，迟到的响应也不能把另一个实例的表加到候选列表', async () => {
  let resolve!: (names: string[]) => void
  const delayed = new Promise<string[]>((done) => (resolve = done))
  const App = {
    Instances: async () => ['first', 'second'],
    Resources: async (instance: string, db: string) =>
      !db ? ['commerce'] : instance === 'first' ? delayed : ['order_items'],
  }
  vi.stubGlobal('window', { go: { desktop: { App } } })
  const catalog = mcpCatalog()
  await catalog.load('first')
  const slow = catalog.load('first', 'commerce')
  await catalog.load('second', 'commerce')
  resolve(['orders'])
  await slow
  expect(catalog.instance.value).toBe('second')
  expect(catalog.tables.value).toEqual(['order_items'])
})
