import { afterEach, describe, expect, it, vi } from 'vitest'
import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import ResultPane from '../components/ResultPane.vue'
import { selectRows } from './selection'
import { applicationSource, useTabs } from './tabs'

const sql = 'SELECT order_id FROM orders'
const response = { id: 'response', data: { rows: [['90071992547409931234']], columns: ['order_id'] } }

function setup() {
  const Query = vi.fn()
  const Release = vi.fn().mockResolvedValue(undefined)
  vi.stubGlobal('window', { go: { desktop: { App: { Query, Release } } } })
  const store = useTabs(vi.fn())
  const origin = store.add('mysql-read', 'commerce', 'orders', sql)!
  return { Query, Release, store, origin }
}

afterEach(() => vi.unstubAllGlobals())

describe('查询标签', () => {
  it('结果区仅在已勾选、筛选完成且能定位源字段时启用复制为 SQL', async () => {
    const { store, Query, origin } = setup()
    const queried = { instance: 'mysql-read', database: 'commerce', table: 'orders', columns: ['order_id'] }
    Query.mockResolvedValueOnce({ ...response, exportReason: '', queried })
    await store.run(sql)
    const render = () => renderToString(h(ResultPane, { tab: origin, shortcut: 'Ctrl Enter' }))
    const disabled = /<select[^>]*aria-label="复制为 SQL"[^>]*disabled/
    origin.selection.ready = true
    expect(await render()).toMatch(disabled)
    selectRows(origin.selection, 1, 'check')
    const selected = await render()
    expect(selected).toContain('aria-label="复制为 SQL"')
    expect(selected).not.toMatch(disabled)
    for (const kind of ['INSERT', 'UPDATE', 'DELETE']) expect(selected).toContain('>' + kind + '</option>')
    origin.search = 'new'
    expect(await render()).toMatch(disabled)
    origin.search = ''
    delete origin.response!.queried
    expect(await render()).toMatch(disabled)
  })

  it('同一标签只能发起一次查询，返回结果和历史不会串到新标签', async () => {
    const { store, Query, origin } = setup()
    Query.mockResolvedValue(response)
    const task = store.run(sql)
    const repeat = store.run(sql)
    const next = store.add('mysql-read', 'reports')!
    await Promise.all([task, repeat])
    expect(Query).toHaveBeenCalledTimes(1)
    expect(origin.busy).toBe(false)
    expect(origin.response).toEqual(response)
    expect(origin.filtered).toBe(1)
    expect(next.response).toBeUndefined()
    expect(store.history.value[0]).toMatchObject({ sql, instance: 'mysql-read', database: 'commerce' })
  })

  it('关闭标签释放查询，忽略迟到的结果', async () => {
    const { store, Query, Release, origin } = setup()
    Query.mockResolvedValue(response)
    const task = store.run(sql)
    store.close(origin)
    await task
    expect(Release).toHaveBeenCalledWith(origin.id)
    expect(origin.response).toBeUndefined()
    expect(store.history.value).toHaveLength(0)
  })

  it('缺少查询权限时仅在结果区提供手动入口，之后的语法错误清除目标', async () => {
    const { store, Query, origin } = setup()
    Query.mockResolvedValueOnce({
      denied: { database: 'commerce', table: 'orders' },
    }).mockRejectedValueOnce(new Error('语法错误'))
    await store.run(sql)
    expect(origin.target).toEqual({ instance: 'mysql-read', database: 'commerce', table: 'orders' })
    const render = () => renderToString(h(ResultPane, { tab: origin, shortcut: 'Ctrl Enter' }))
    const html = await render()
    expect(html).toContain('缺少查询权限')
    expect(html).toContain('查看表结构')
    expect(html).toContain('申请查询权限')
    expect(html).not.toContain('role="dialog"')
    await store.run(sql)
    expect(origin.target).toBeUndefined()
    expect(await render()).not.toContain('申请查询权限')
    expect(origin.error).toBe('语法错误')
    expect(store.history.value).toHaveLength(0)
  })

  it('无法定位唯一表时仅提供申请入口', async () => {
    const { store, Query, origin } = setup()
    Query.mockResolvedValueOnce({ denied: { database: 'commerce', table: '' } })
    await store.run('SELECT * FROM orders JOIN order_items USING (order_id)')
    const html = await renderToString(h(ResultPane, { tab: origin, shortcut: 'Ctrl Enter' }))
    expect(html).not.toContain('查看表结构')
    expect(html).toContain('申请查询权限')
  })

  it('后台标签权限不足只在原标签记录错误', async () => {
    const { store, Query, origin } = setup()
    Query.mockResolvedValue({ denied: { database: 'commerce', table: 'orders' } })
    const task = store.run(sql)
    const next = store.add('mysql-read', 'reports')!
    await task
    expect(origin.target?.table).toBe('orders')
    expect(next.target).toBeUndefined()
    expect(next.error).toBe('')
  })

  it('仅看建表语句遇到错误时不按错误文字推断需要申请查询权限', async () => {
    const { store, Query, origin } = setup()
    Query.mockRejectedValue(new Error('缺少查询权限'))
    await store.run('SHOW CREATE TABLE orders')
    expect(origin.target).toBeUndefined()
    const html = await renderToString(h(ResultPane, { tab: origin, shortcut: 'Ctrl Enter' }))
    expect(html).toContain('缺少查询权限')
    expect(html).not.toContain('申请查询权限')
  })

  it('拒绝提示使用执行时的实例和服务返回的库表，重新打开不受编辑器变化影响', async () => {
    const { store, Query, origin } = setup()
    Query.mockResolvedValue({ denied: { database: 'archive', table: 'refunds' } })
    const task = store.run('SELECT id FROM archive.refunds')
    origin.sql = 'SELECT id FROM shipments'
    origin.instance = 'other'
    await task
    const read = vi.fn(() => origin.sql)
    expect(applicationSource(origin, true, read)).toEqual({
      instance: 'mysql-read',
      database: 'archive',
      table: 'refunds',
      sql: '',
    })
    expect(read).not.toHaveBeenCalled()
    expect(applicationSource(origin, false, read)).toEqual({
      instance: 'other',
      database: 'commerce',
      table: '',
      sql: origin.sql,
    })
  })

  it('手动申请冻结当前语句，无法选定唯一语句时不使用旧表名', () => {
    const { origin } = setup()
    const selected = 'SELECT id FROM shipments'
    origin.sql += ';' + selected
    const source = applicationSource(origin, false, () => selected)
    origin.database = 'archive'
    expect(source).toEqual({ instance: 'mysql-read', database: 'commerce', sql: selected, table: '' })
    expect(
      applicationSource(origin, false, () => {
        throw new Error('未选定单条语句')
      }),
    ).toMatchObject({ sql: '', table: '' })
    origin.sql = ''
    expect(applicationSource(origin, false, () => undefined)).toMatchObject({ sql: '', table: 'orders' })
  })
})
