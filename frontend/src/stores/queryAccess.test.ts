import { afterEach, expect, it, vi } from 'vitest'
import { effectScope } from 'vue'
import { useCatalog } from './catalog'
import { useQueryAccess } from './queryAccess'
import { useTabs } from './tabs'

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('手动同步失败或缺少角色明细时保留查询证据，晚到的授权不覆盖更新的拒绝', async () => {
  const { QueryAccess } = setup()
  const s = useQueryAccess()
  const db = () => s.accessFor('east', 'commerce')
  s.recordAccess('east', 'commerce', 'refunds', true)
  QueryAccess.mockRejectedValueOnce(new Error('同步失败')).mockResolvedValueOnce(snapshot)
  await s.readAccess()
  expect(db().table('refunds').kind).toBe('verified')
  const pending = s.readAccess()
  s.recordAccess('east', 'commerce', 'orders', false)
  await pending
  expect(db().table('refunds').kind).toBe('verified')
  expect(db().table('orders').kind).toBe('denied')
})

function setup() {
  const QueryAccess = vi.fn()
  const Query = vi.fn()
  const Resources = vi.fn(async (_inst: string, db: string) =>
    db ? ['orders', 'refunds', 'Orders'] : ['commerce', 'reports'],
  )
  const App = {
    QueryAccess,
    Query,
    Resources,
    Instances: async () => ['east', 'west'],
    DatabasePreferences: async () => null,
  }
  vi.stubGlobal('window', { go: { desktop: { App } }, setTimeout, clearTimeout })
  return App
}

const grant = {
  instance: 'east',
  database: 'commerce',
  table: 'orders',
  expires: '2099-03-10',
  limit: 500,
}
const snapshot = { grants: [grant], complete: true }

it('待核实排除已同步的整库和未列出库，切换全部恢复原目录和折叠状态', async () => {
  const { QueryAccess, Resources, Query } = setup()
  QueryAccess.mockResolvedValue({ complete: true, grants: [{ ...grant, table: '' }] })
  const c = useCatalog(vi.fn())
  await c.reload()
  await c.expand('commerce')
  await c.expand('commerce')
  await c.readAccess()
  const names = () => c.tree.value.map((db) => db.name)
  c.accessFilter.value = 'unknown'
  expect(names()).toEqual([])
  c.accessFilter.value = 'missing'
  expect(names()).toEqual(['reports'])
  c.accessFilter.value = 'granted'
  expect(names()).toEqual(['commerce'])
  expect(c.tree.value[0].tables).toHaveLength(3)
  c.filter.value = 'reports'
  expect(names()).toEqual([])
  c.filter.value = ''
  c.accessFilter.value = 'all'
  expect(names()).toEqual(['commerce', 'reports'])
  expect(c.open('commerce')).toBe(false)
  expect(c.list()).toEqual(['commerce', 'reports'])
  expect(Resources).toHaveBeenCalledTimes(2)
  expect(QueryAccess).toHaveBeenCalledOnce()
  expect(Query).not.toHaveBeenCalled()
})

it('表目录未加载时按已有的整库、按表、实际拒绝和不完整授权筛选', async () => {
  const { QueryAccess, Resources } = setup()
  QueryAccess.mockResolvedValue({ complete: false, grants: [grant] })
  const c = useCatalog(vi.fn())
  await c.reload()
  await c.readAccess()
  const names = () => c.tree.value.map((db) => db.name)
  c.accessFilter.value = 'granted'
  expect(names()).toEqual(['commerce'])
  c.accessFilter.value = 'unknown'
  expect(names()).toEqual(['reports'])
  c.accessFilter.value = 'denied'
  expect(names()).toEqual([])
  c.recordAccess('east', 'reports', 'orders', false)
  expect(names()).toEqual(['reports'])
  await c.expand('reports')
  expect(c.tree.value[0].tables.map((t) => t.name)).toEqual(['orders'])
  expect(Resources).toHaveBeenCalledTimes(2)
})

it('按实例、库、表及大小写隔离，筛选保留匹配表的父库与原始统计', async () => {
  const { QueryAccess, Query, Resources } = setup()
  QueryAccess.mockResolvedValue(snapshot)
  const c = useCatalog(vi.fn())
  await c.reload()
  await c.expand('commerce')
  expect(QueryAccess).not.toHaveBeenCalled()
  await c.readAccess()
  const db = () => c.tree.value[0]
  expect(db().access.kind).toBe('partial')
  expect(db().tables.map((t) => t.access.kind)).toEqual(['granted', 'missing', 'missing'])
  expect(db().tables[0].access.title).toContain('500 行')
  expect(db().tables[0].access.title).toContain('2099-03-10')
  c.accessFilter.value = 'granted'
  expect(db().tables.map((t) => t.name)).toEqual(['orders'])
  expect(db().listed).toBe(3)
  expect(c.tree.value.map((db) => db.name)).toEqual(['commerce'])
  c.accessFilter.value = 'missing'
  c.filter.value = 'refund'
  expect(c.tree.value.map((db) => db.name)).toEqual(['commerce'])
  expect(db().tables.map((t) => t.name)).toEqual(['refunds'])
  c.filter.value = ''
  c.instance.value = 'west'
  await c.fetch()
  await c.expand('commerce')
  expect(db().access.kind).toBe('missing')
  expect(db().tables).toHaveLength(3)
  expect(Resources).toHaveBeenCalledTimes(4)
  expect(QueryAccess).toHaveBeenCalledOnce()
  expect(Query).not.toHaveBeenCalled()
})

it('目录加载、展开、搜索及刷新不主动获取权限，清空后忽略迟到的手动同步', async () => {
  const { QueryAccess, Query } = setup()
  const c = useCatalog(vi.fn())
  await c.reload()
  await c.expand('commerce')
  await c.expand('commerce', 'orders')
  c.filter.value = 'order'
  expect(c.tree.value[0].tables[0].access.label).toBe('')
  c.recordAccess('east', 'commerce', 'orders', true)
  expect(c.tree.value[0].tables[0].access.kind).toBe('verified')
  await c.reload()
  await c.expand('commerce')
  expect(QueryAccess).not.toHaveBeenCalled()
  expect(Query).not.toHaveBeenCalled()
  let done!: (data: typeof snapshot) => void
  QueryAccess.mockReturnValueOnce(
    new Promise((resolve) => {
      done = resolve
    }),
  )
  const pending = c.readAccess()
  expect(c.accessLoading.value).toBe(true)
  c.clearCache()
  done(snapshot)
  await pending
  expect(c.accessLoading.value).toBe(false)
  expect(c.accessStatus.value).toBe('')
  expect(c.tree.value[0].access.label).toBe('')
  expect(QueryAccess).toHaveBeenCalledTimes(1)
})

it('整库和全实例授权可继承，重复授权不相互遮盖，单表实际拒绝优先', async () => {
  const { QueryAccess } = setup()
  QueryAccess.mockResolvedValue({
    complete: true,
    grants: [
      { ...grant, table: '', limit: 800 },
      grant,
      { ...grant, instance: 'west', database: '*', table: '' },
    ],
  })
  const s = useQueryAccess()
  await s.readAccess()
  const east = () => s.accessFor('east', 'commerce')
  expect(east().database.kind).toBe('full')
  expect(east().table('orders').title).toMatch(/800 行.*500 行/)
  expect(east().table('refunds').kind).toBe('granted')
  expect(s.accessFor('east', 'reports').database.kind).toBe('missing')
  expect(s.accessFor('west', 'reports').table('orders').kind).toBe('granted')
  s.recordAccess('east', 'commerce', 'orders', false)
  expect(east().database.kind).toBe('unknown')
  expect(east().table('orders').kind).toBe('denied')
  expect(east().table('refunds').kind).toBe('granted')
  await s.readAccess()
  expect(east().table('orders').kind).toBe('granted')
})

it('明细不全、失败和刷新后迟到的旧请求都不会误报未授权', async () => {
  const { QueryAccess } = setup()
  let resolve!: (data: typeof snapshot) => void
  QueryAccess.mockReturnValueOnce(
    new Promise((r) => {
      resolve = r
    }),
  )
    .mockResolvedValueOnce({ ...snapshot, complete: false })
    .mockRejectedValueOnce(new Error('无此菜单'))
  const s = useQueryAccess()
  const db = () => s.accessFor('east', 'commerce')
  const pending = s.readAccess()
  expect(db().database.kind).toBe('loading')
  await s.readAccess()
  resolve(snapshot)
  await pending
  expect(db().table('orders').kind).toBe('granted')
  expect(db().table('refunds').kind).toBe('unknown')
  await s.readAccess()
  expect(db().table('orders').kind).toBe('unknown')
})

it('只根据实际数据查询结果更新对应单表，DDL、普通错误、多表拒绝不做推断', async () => {
  const { Query } = setup()
  const s = useQueryAccess()
  const tabs = useTabs(vi.fn(), s.recordAccess)
  tabs.add('east', 'commerce')
  const access = () => s.accessFor('east', 'reports').table('orders')
  const target = { database: 'reports', table: 'orders' }
  const ok = { id: 'result', data: { columns: [], rows: [] } }
  Query.mockResolvedValueOnce(ok)
    .mockRejectedValueOnce(new Error('权限不足'))
    .mockResolvedValueOnce({ denied: { database: 'reports', table: '' } })
    .mockResolvedValueOnce({ ...ok, queried: target })
    .mockResolvedValueOnce({ denied: target })
  await tabs.run('show create table reports.orders')
  await tabs.run('explain select * from reports.orders')
  await tabs.run('select * from reports.orders join reports.items using(id)')
  expect(access().kind).toBe('unknown')
  await tabs.run('select * from reports.orders')
  expect(access().kind).toBe('verified')
  s.accessFilter.value = 'granted'
  expect(s.matchesAccess(access())).toBe(true)
  await tabs.run('select * from reports.orders')
  expect(access().kind).toBe('denied')
  expect(s.matchesAccess(access())).toBe(false)
  expect(s.accessFor('east', 'commerce').table('orders').kind).toBe('unknown')
})

it('跨天清空旧授权，组件销毁后不保留定时器', async () => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date(2026, 5, 1, 23, 59, 50))
  const { QueryAccess } = setup()
  QueryAccess.mockResolvedValue(snapshot)
  const scope = effectScope()
  const s = scope.run(() => useQueryAccess())!
  await s.readAccess()
  expect(s.accessFor('east', 'commerce').table('orders').kind).toBe('granted')
  vi.advanceTimersByTime(11000)
  expect(s.accessFor('east', 'commerce').table('orders').kind).toBe('unknown')
  scope.stop()
  expect(vi.getTimerCount()).toBe(0)
})
