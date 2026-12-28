import { afterEach, describe, expect, it, vi } from 'vitest'
import { quote, useCatalog, useDatabaseDraft } from './catalog'

function setup() {
  const Resources = vi.fn()
  const Instances = vi.fn().mockResolvedValue(['mysql-read'])
  const DatabasePreferences = vi.fn().mockResolvedValue(null)
  const SaveDatabasePreferences = vi.fn().mockResolvedValue(undefined)
  const TableCounts = vi.fn()
  const App = { TableCounts, Instances, Resources, DatabasePreferences, SaveDatabasePreferences }
  vi.stubGlobal('window', { go: { desktop: { App } } })
  const report = vi.fn()
  const store = useCatalog(report)
  store.instance.value = 'mysql-read'
  return { ...App, report, store }
}

afterEach(() => vi.unstubAllGlobals())

describe('数据库对象树', () => {
  it('同一节点合并并发请求，在当前连接缓存结果', async () => {
    const { Resources, store } = setup()
    Resources.mockResolvedValue(['order_id'])
    const task = store.fetch('commerce', 'orders')
    expect(store.busy('commerce', 'orders')).toBe(true)
    await Promise.all([task, store.fetch('commerce', 'orders')])
    await store.expand('commerce', 'orders')
    expect(Resources).toHaveBeenCalledTimes(1)
    expect(store.list('commerce', 'orders')).toEqual(['order_id'])
    expect(store.busy('commerce', 'orders')).toBe(false)
    store.instance.value = 'another'
    expect(store.list('commerce', 'orders')).toEqual([])
  })

  it('清空缓存不发请求，保留当前库及偏好，已展开项目折叠，旧字段不能回填', async () => {
    const { Resources, Instances, DatabasePreferences, TableCounts, store } = setup()
    DatabasePreferences.mockResolvedValue(['commerce'])
    let done!: (value: string[]) => void
    Resources.mockResolvedValueOnce(['commerce', 'hidden'])
      .mockResolvedValueOnce(['orders', 'users'])
      .mockResolvedValueOnce(['id'])
      .mockReturnValueOnce(
        new Promise((resolve) => {
          done = resolve
        }),
      )
      .mockResolvedValueOnce(['orders'])
    TableCounts.mockResolvedValue({ tables: 2, views: 0 })
    await store.reload()
    await store.expand('commerce')
    await store.expand('commerce', 'orders')
    await store.verifyTables('commerce')
    const pending = store.expand('commerce', 'users')
    store.filter.value = 'name'
    store.accessFilter.value = 'granted'
    expect(store.clearCache()).toBe(true)
    done(['name'])
    await pending
    expect(store.list()).toEqual(['commerce'])
    expect(store.allDatabases.value).toEqual(['commerce', 'hidden'])
    expect(store.filter.value).toBe('')
    expect(store.accessFilter.value).toBe('all')
    expect(store.open('commerce')).toBe(false)
    expect(store.busy('commerce', 'users')).toBe(false)
    expect(store.list('commerce', 'orders')).toEqual([])
    expect(store.list('commerce', 'users')).toEqual([])
    expect(store.summary('commerce').check).toBeUndefined()
    expect(store.summary('commerce').listed).toBeUndefined()
    expect(Resources).toHaveBeenCalledTimes(4)
    expect(DatabasePreferences).toHaveBeenCalledOnce()
    expect(Instances).toHaveBeenCalledOnce()
    await store.expand('commerce')
    expect(store.list('commerce')).toEqual(['orders'])
    expect(Resources).toHaveBeenCalledTimes(5)
  })

  it('刷新后旧请求迟到也不能覆盖新缓存', async () => {
    const { Resources, store } = setup()
    let finish!: (value: string[]) => void
    Resources.mockReturnValueOnce(
      new Promise<string[]>((resolve) => {
        finish = resolve
      }),
    ).mockResolvedValueOnce(['new_db'])
    const old = store.fetch()
    await store.reload()
    finish(['old_db'])
    expect(await old).toEqual([])
    expect(store.list()).toEqual(['new_db'])
    expect(store.busy()).toBe(false)
  })

  it('搜索只过滤已加载的库、表和字段，保留命中字段的父节点', async () => {
    const { Resources, store } = setup()
    Resources.mockResolvedValueOnce(['commerce', 'reports'])
      .mockResolvedValueOnce(['orders', 'products'])
      .mockResolvedValueOnce(['order_id', 'price'])
    await store.reload()
    await store.expand('commerce')
    await store.expand('commerce', 'orders')
    store.filter.value = ' PRICE '
    expect(store.tree.value).toMatchObject([
      { name: 'commerce', tables: [{ name: 'orders', columns: ['price'] }] },
    ])
    store.filter.value = 'orders'
    expect(store.tree.value[0].tables[0].columns).toEqual(['order_id', 'price'])
    store.filter.value = 'commerce'
    expect(store.tree.value[0].tables).toHaveLength(2)
    expect(Resources).toHaveBeenCalledTimes(3)
  })

  it('请求失败后能重试，标识符保留引号', async () => {
    const { Resources, report, store } = setup()
    Resources.mockRejectedValueOnce(new Error('服务暂不可用')).mockResolvedValueOnce(['commerce'])
    await store.fetch()
    expect(report).toHaveBeenCalledWith('服务暂不可用')
    expect(store.busy()).toBe(false)
    expect(await store.fetch()).toEqual(['commerce'])
    expect(quote('id`name')).toBe('`id``name`')
  })
})

describe('数据库显示偏好', () => {
  it('按实例过滤原始库列表，不影响表、列或另一实例', async () => {
    const { Resources, DatabasePreferences, store } = setup()
    Resources.mockResolvedValueOnce(['a', 'b', 'c'])
      .mockResolvedValueOnce(['table'])
      .mockResolvedValueOnce(['field'])
      .mockResolvedValueOnce(['a', 'b', 'c'])
    DatabasePreferences.mockResolvedValueOnce(['c', 'a']).mockResolvedValueOnce(['b'])
    const pending = [store.fetch(), store.fetch()]
    expect(store.preferencesReady.value).toBe(false)
    expect(await Promise.all(pending)).toEqual([
      ['a', 'c'],
      ['a', 'c'],
    ])
    expect(store.preferencesReady.value).toBe(true)
    expect(await store.fetch()).toEqual(['a', 'c'])
    expect(store.allDatabases.value).toEqual(['a', 'b', 'c'])
    expect(store.tree.value.map((db) => db.name)).toEqual(['a', 'c'])
    await store.expand('b')
    await store.expand('b', 'table')
    expect(store.list('b')).toEqual(['table'])
    expect(store.list('b', 'table')).toEqual(['field'])
    store.instance.value = 'replica'
    expect(store.preferencesReady.value).toBe(false)
    expect(store.list()).toEqual([])
    expect(await store.fetch()).toEqual(['b'])
    store.instance.value = 'mysql-read'
    expect(store.list()).toEqual(['a', 'c'])
    expect(DatabasePreferences.mock.calls).toEqual([['mysql-read'], ['replica']])
  })

  it('明确隐藏所有后可从空列表恢复，自动包含新增库', async () => {
    const { Resources, SaveDatabasePreferences, store } = setup()
    Resources.mockResolvedValueOnce(['a', 'b']).mockResolvedValueOnce(['a', 'b', 'c'])
    await store.reload()
    await store.savePreferences('mysql-read', [])
    expect(store.list()).toEqual([])
    expect(await store.fetch()).toEqual([])
    expect(store.allDatabases.value).toEqual(['a', 'b'])
    await store.savePreferences('mysql-read', null)
    expect(store.list()).toEqual(['a', 'b'])
    expect(SaveDatabasePreferences.mock.calls).toEqual([
      ['mysql-read', []],
      ['mysql-read', null],
    ])
    await store.reload()
    expect(store.list()).toEqual(['a', 'b', 'c'])
  })

  it('搜索和反选不直接改变列表，保留暂未返回的库直至显式清空或恢复', async () => {
    const { Resources, DatabasePreferences, SaveDatabasePreferences, store } = setup()
    Resources.mockResolvedValue(['Commerce', 'reports', 'archive', 'report_logs'])
    DatabasePreferences.mockResolvedValue(['Commerce', 'temporarily_offline'])
    await store.fetch()
    const { search, draft, matches, missing, visibleCount, selectMatches, invert } =
      useDatabaseDraft(store)
    expect(visibleCount.value).toBe(1)
    expect(missing.value).toEqual(['temporarily_offline'])
    search.value = ' REPort '
    expect(matches.value).toEqual(['reports', 'report_logs'])
    selectMatches()
    expect(visibleCount.value).toBe(2)
    expect(missing.value).toEqual(['temporarily_offline'])
    expect(store.list()).toEqual(['Commerce'])
    invert(matches.value)
    expect(visibleCount.value).toBe(0)
    invert(['archive'])
    await store.savePreferences(store.instance.value, [...draft.value!])
    expect(SaveDatabasePreferences).toHaveBeenCalledWith('mysql-read', ['temporarily_offline', 'archive'])
    expect(store.list()).toEqual(['archive'])
    draft.value = new Set()
    expect(missing.value).toEqual([])
    expect(visibleCount.value).toBe(0)
    draft.value = null
    expect(visibleCount.value).toBe(4)
    invert(['Commerce'])
    expect(visibleCount.value).toBe(3)
    expect(store.list()).toEqual(['archive'])
  })

  it('读取失败时不展示未过滤的库，也不能保存默认值覆盖已有设置', async () => {
    const { Resources, DatabasePreferences, SaveDatabasePreferences, report, store } = setup()
    Resources.mockResolvedValue(['secret', 'other'])
    DatabasePreferences.mockRejectedValueOnce(new Error('偏好读取失败'))
      .mockResolvedValueOnce(undefined)
      .mockResolvedValueOnce(['other'])
    expect(await store.fetch()).toEqual([])
    expect(report).toHaveBeenCalledWith('偏好读取失败')
    expect(store.loadError.value).toBe('偏好读取失败')
    expect(store.preferencesReady.value).toBe(false)
    expect(store.allDatabases.value).toEqual([])
    await expect(store.savePreferences('mysql-read', null)).rejects.toThrow('重新加载')
    expect(SaveDatabasePreferences).not.toHaveBeenCalled()
    expect(await store.fetch()).toEqual([])
    expect(store.preferencesReady.value).toBe(false)
    expect(await store.fetch()).toEqual(['other'])
    expect(store.loadError.value).toBe('')
    expect(store.preferencesReady.value).toBe(true)
  })

  it('实例切换后旧偏好延迟到达只更新原实例缓存，不能提交过期草稿', async () => {
    const { Resources, DatabasePreferences, SaveDatabasePreferences, store } = setup()
    let finish!: (names: string[]) => void
    Resources.mockResolvedValue(['a', 'b'])
    DatabasePreferences.mockReturnValueOnce(
      new Promise<string[]>((resolve) => {
        finish = resolve
      }),
    ).mockResolvedValueOnce(['b'])
    const old = store.fetch()
    store.instance.value = 'replica'
    expect(await store.fetch()).toEqual(['b'])
    finish(['a'])
    expect(await old).toEqual([])
    expect(store.list()).toEqual(['b'])
    await expect(store.savePreferences('mysql-read', ['a'])).rejects.toThrow('重新加载')
    expect(SaveDatabasePreferences).not.toHaveBeenCalled()
    store.instance.value = 'mysql-read'
    expect(store.list()).toEqual(['a'])
  })

  it('保存失败保留原偏好，保存中去重，延迟提交不会污染新实例', async () => {
    const { Resources, SaveDatabasePreferences, store } = setup()
    let finish!: () => void
    Resources.mockResolvedValue(['a', 'b'])
    SaveDatabasePreferences.mockRejectedValueOnce(new Error('保存失败')).mockReturnValueOnce(
      new Promise<void>((resolve) => {
        finish = resolve
      }),
    )
    await store.fetch()
    await expect(store.savePreferences('mysql-read', [])).rejects.toThrow('保存失败')
    expect(store.list()).toEqual(['a', 'b'])
    const pending = store.savePreferences('mysql-read', ['a'])
    expect(store.list()).toEqual(['a', 'b'])
    expect(store.savingPreferences.value).toBe(true)
    await expect(store.savePreferences('mysql-read', ['b'])).rejects.toThrow('正在保存')
    store.instance.value = 'replica'
    await store.fetch()
    finish()
    await pending
    expect(store.savingPreferences.value).toBe(false)
    expect(store.list()).toEqual(['a', 'b'])
    store.instance.value = 'mysql-read'
    expect(store.list()).toEqual(['a'])
  })
})

describe('表数和字段分开统计', () => {
  it('加载一个有 216 个字段的表，不改变库下的 2 个名称', async () => {
    const { store, Resources, TableCounts } = setup()
    Resources.mockResolvedValueOnce(['sample'])
      .mockResolvedValueOnce(['a', 'b', 'a'])
      .mockResolvedValueOnce(Array.from({ length: 216 }, (_, i) => 'field_' + i))
    await store.reload()
    expect(store.summary('sample').listed).toBeUndefined()
    await store.expand('sample')
    expect(store.summary('sample').listed).toBe(2)
    await store.expand('sample', 'a')
    expect(store.tree.value[0].listed).toBe(2)
    expect(store.tree.value[0].tables[0].columns).toHaveLength(216)
    expect(TableCounts).not.toHaveBeenCalled()
  })
  it('216 个目录项中仅 52 个名称命中，库名和字段名不参与仅表名搜索', async () => {
    const { store, Resources, TableCounts } = setup()
    const tables = Array.from({ length: 216 }, (_, i) => (i < 52 ? 'outbound_' + i : 'stock_' + i))
    Resources.mockResolvedValueOnce(['sample', 'outbound_db'])
      .mockResolvedValueOnce(tables)
      .mockResolvedValueOnce(['id', 'outbound_id', 'outbound_no'])
      .mockResolvedValueOnce(['stock'])
    await store.reload()
    await store.expand('sample')
    await store.expand('sample', 'stock_53')
    await store.expand('outbound_db')
    store.filter.value = ' OutBound '
    expect(store.tree.value[0].tables).toHaveLength(53)
    store.tablesOnly.value = true
    expect(store.tree.value).toHaveLength(1)
    expect(store.tree.value[0].tables).toHaveLength(52)
    expect(store.tree.value[0].listed).toBe(216)
    store.filter.value = ''
    expect(store.tree.value[0].tables).toHaveLength(216)
    expect(Resources).toHaveBeenCalledTimes(4)
    expect(TableCounts).not.toHaveBeenCalled()
  })
  it('空表列表显示零，错误响应保留未知状态，可重新加载', async () => {
    const { store, Resources, report } = setup()
    Resources.mockResolvedValueOnce(['sample']).mockResolvedValueOnce(null).mockResolvedValueOnce([])
    await store.reload()
    await store.fetch('sample')
    expect(report).toHaveBeenCalled()
    expect(store.summary('sample').listed).toBeUndefined()
    await store.fetch('sample')
    expect(store.summary('sample').listed).toBe(0)
  })
  it('同名库按实例隔离，拒绝或无效的核对结果不会改写目录数', async () => {
    const { store, Resources, TableCounts } = setup()
    Resources.mockResolvedValueOnce(['db']).mockResolvedValueOnce(['stock', 'view'])
    await store.reload()
    await store.expand('db')
    TableCounts.mockResolvedValueOnce({ tables: 1, views: 1 })
      .mockRejectedValueOnce(new Error('无权限'))
      .mockResolvedValueOnce({ tables: null, views: 1 })
    await store.verifyTables('db')
    expect(store.summary('db').check?.value).toEqual({ tables: 1, views: 1 })
    expect(TableCounts).toHaveBeenCalledWith('mysql-read', 'db')
    store.instance.value = 'other'
    expect(store.summary('db').check).toBeUndefined()
    store.instance.value = 'mysql-read'
    expect(store.summary('db').check?.value?.tables).toBe(1)
    await store.verifyTables('db')
    expect(store.summary('db').check?.error).toBe('无权限')
    await store.verifyTables('db')
    expect(store.summary('db').check?.value).toBeUndefined()
    expect(store.summary('db').listed).toBe(2)
  })
  it('手动核对并发去重，刷新后丢弃旧响应', async () => {
    const { store, Resources, TableCounts } = setup()
    Resources.mockResolvedValueOnce(['db']).mockResolvedValueOnce(['stock']).mockResolvedValueOnce(['db'])
    await store.reload()
    await store.expand('db')
    let finish!: (v: { tables: number; views: number }) => void
    TableCounts.mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve
      }),
    )
    const task = store.verifyTables('db')
    await store.verifyTables('db')
    expect(TableCounts).toHaveBeenCalledTimes(1)
    await store.reload()
    finish({ tables: 1, views: 0 })
    await task
    expect(store.summary('db').check).toBeUndefined()
  })
})
