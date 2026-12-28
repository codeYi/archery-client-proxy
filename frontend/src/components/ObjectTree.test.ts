import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { afterEach, expect, it, vi } from 'vitest'
import { useCatalog } from '../stores/catalog'
import { useTabs } from '../stores/tabs'
import ObjectTree from './ObjectTree.vue'

afterEach(() => vi.unstubAllGlobals())

it('对象树并列展示表数、授权提示和结构入口，筛选不触发额外请求', async () => {
  const grant = { instance: 'read', limit: 500, expires: '2099-01-01' }
  const App = {
    Instances: async () => ['read'],
    DatabasePreferences: async () => null,
    Resources: vi.fn(async (_: string, db: string) =>
      db ? ['orders', 'invoices', 'items'] : ['finance_erp', 'westmoon_wms'],
    ),
    QueryAccess: vi.fn(async () => ({
      complete: true,
      grants: [
        { ...grant, database: 'finance_erp', table: 'orders' },
        { ...grant, database: 'westmoon_wms', table: '' },
      ],
    })),
  }
  vi.stubGlobal('window', { go: { desktop: { App } } })
  const catalog = useCatalog(vi.fn())
  await catalog.reload()
  await catalog.expand('finance_erp')
  const { tab } = useTabs(vi.fn())
  const render = () => renderToString(h(ObjectTree, { catalog, tab: tab.value }))
  const initial = await render()
  expect(initial).toContain('同步授权')
  expect(initial).not.toContain('class="tree-access"')
  catalog.accessFilter.value = 'unknown'
  const unsynced = await render()
  expect(unsynced).toContain('finance_erp.orders 查询权限，待核实')
  expect(unsynced).toContain('westmoon_wms 查询权限，待核实')
  catalog.accessFilter.value = 'all'
  expect(App.QueryAccess).not.toHaveBeenCalled()
  await catalog.readAccess()
  const html = await render()
  expect(html).toContain('表/视图 3')
  expect(html).toContain('finance_erp 查询权限，按表')
  expect(html).toContain('westmoon_wms 查询权限，整库')
  expect(html).toContain('finance_erp.orders 查询权限，已授权')
  expect(html).toContain('500 行，有效至 2099-01-01')
  expect(html).toContain('finance_erp.invoices 查询权限，未列出')
  expect(html).toContain('表结构 · invoices')
  expect(html).toContain('角色权限仍可能允许查询')
  catalog.accessFilter.value = 'granted'
  const granted = await render()
  expect(granted).toContain('westmoon_wms 查询权限，整库')
  expect(granted).toContain('finance_erp 查询权限，按表')
  expect(granted).toContain('匹配 1 / 3')
  expect(granted).not.toContain('表结构 · invoices')
  catalog.accessFilter.value = 'unknown'
  const unknown = await render()
  expect(unknown).not.toContain('展开或折叠')
  expect(unknown).toContain('没有符合查询权限的库或表')
  expect(unknown).toContain('清除权限筛选')
  catalog.accessFilter.value = 'denied'
  const empty = await render()
  expect(empty).not.toContain('匹配 0 / 3')
  expect(empty).toContain('没有符合查询权限的库或表')
  catalog.recordAccess('read', 'finance_erp', 'invoices', false)
  const denied = await render()
  expect(denied).not.toContain('westmoon_wms')
  expect(denied).toContain('匹配 1 / 3')
  expect(denied).toContain('finance_erp.invoices 查询权限，未授权')
  expect(denied).toContain('表结构 · invoices')
  expect(denied).not.toContain('表结构 · orders')
  const footer = denied.slice(denied.indexOf('class="side-footer"'))
  expect(footer).toContain('SQL 上线申请')
  expect(footer).toContain('申请查询权限')
  expect(footer.match(/lucide-chevron-right/g)).toHaveLength(2)
  expect(App.QueryAccess).toHaveBeenCalledTimes(1)
  expect(App.Resources).toHaveBeenCalledTimes(2)
})
