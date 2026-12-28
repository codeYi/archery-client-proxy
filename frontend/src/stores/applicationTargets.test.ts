import { reactive, ref } from 'vue'
import { afterEach, expect, it, vi } from 'vitest'
import type { Application } from '../bridge'
import { useApplicationTargets } from './applicationTargets'

afterEach(() => vi.unstubAllGlobals())

function setup(groups = ['东区', '西区'], matching: string[] = [], instance = 'east') {
  const initial = Object.freeze({ instance, database: 'commerce', table: 'orders', sql: '' })
  const req = reactive<Application>({
    group: '',
    instance: '',
    database: '',
    table: '',
    title: '核对订单',
    expires: '2099-01-01',
    limit: 500,
  })
  const scope = ref<'db' | 'table'>('table')
  const context = { groups, matching, incomplete: false, database: 'commerce', table: 'orders' }
  const ApplicationContext = vi.fn().mockResolvedValue(context)
  const GroupInstances = vi.fn(async (group: string) =>
    group === '东区' ? ['east', 'archive'] : ['west'],
  )
  const Resources = vi.fn(async (instance: string, db: string) =>
    db ? ['orders'] : instance === 'west' ? ['sales'] : ['commerce'],
  )
  vi.stubGlobal('window', { go: { desktop: { App: { ApplicationContext, GroupInstances, Resources } } } })
  const targets = useApplicationTargets(req, scope, initial)
  function choose(group: string) {
    req.group = group
    return targets.update('group')
  }
  return {
    ...targets,
    choose,
    req,
    scope,
    initial,
    context,
    ApplicationContext,
    GroupInstances,
    Resources,
  }
}

it('未选组时不加载实例和库表，首次选组按工作台目标逐级校验', async () => {
  const s = setup()
  await s.update()
  expect(s.hint.value).toContain('未找到与实例 east 匹配')
  expect(s.instances.value).toEqual([])
  expect(s.GroupInstances).not.toHaveBeenCalled()
  expect(s.Resources).not.toHaveBeenCalled()
  await s.choose('东区')
  expect(s.GroupInstances).toHaveBeenCalledWith('东区')
  expect(s.instances.value).toEqual(['east', 'archive'])
  expect(s.req).toMatchObject({ instance: 'east', database: 'commerce', table: 'orders' })
  expect(s.validTarget.value).toBe(true)
  s.req.table = '不存在的表'
  expect(s.validTarget.value).toBe(false)
  s.scope.value = 'db'
  await s.update('scope')
  expect(s.validTarget.value).toBe(true)
  s.req.database = '不存在的库'
  expect(s.validTarget.value).toBe(false)
})

it('没有当前实例时单组自动加载，仅查询该组唯一实例的数据库', async () => {
  const s = setup(['西区'], [], '')
  await s.update()
  expect(s.req).toMatchObject({ group: '西区', instance: 'west', database: '', table: '' })
  expect(s.Resources.mock.calls).toEqual([['west', '', '']])
  expect(s.validTarget.value).toBe(false)
  expect(s.initial).toEqual({ instance: '', database: 'commerce', table: 'orders', sql: '' })
})

it('只有一个可见组但不匹配时不得代选，用户选组后也不能自动改用其他实例', async () => {
  const s = setup(['西区'])
  await s.update()
  expect(s.req.group).toBe('')
  expect(s.GroupInstances).not.toHaveBeenCalled()
  await s.choose('西区')
  expect(s.instances.value).toEqual(['west'])
  expect(s.req.instance).toBe('')
  expect(s.Resources).not.toHaveBeenCalled()
  expect(s.hint.value).toContain('不包含当前实例')
})

it('唯一匹配组自动预填，按后端解析的跨库单表结果逐级验证，不沿用旧表', async () => {
  const s = setup(undefined, ['东区'])
  const source = { ...s.initial, table: '', sql: 'SELECT id FROM reports.refunds' }
  const target = useApplicationTargets(s.req, s.scope, source)
  s.context.database = 'reports'
  s.context.table = 'refunds'
  s.Resources.mockResolvedValueOnce(['commerce', 'reports']).mockResolvedValueOnce(['orders', 'refunds'])
  await target.update()
  expect(s.ApplicationContext).toHaveBeenCalledWith('east', 'commerce', '', source.sql)
  expect(s.req).toMatchObject({ group: '东区', instance: 'east', database: 'reports', table: 'refunds' })
  expect(target.validTarget.value).toBe(true)
})

it('存在多个候选时只标注匹配项，选一次组即可带出库表', async () => {
  const s = setup(['东区', '西区', '共享'], ['东区', '共享'])
  await s.update()
  expect(s.req.group).toBe('')
  expect(s.candidates.value).toEqual(['东区', '共享'])
  expect(s.GroupInstances).not.toHaveBeenCalled()
  await s.choose('东区')
  expect(s.req).toMatchObject({ instance: 'east', database: 'commerce', table: 'orders' })
  expect(s.validTarget.value).toBe(true)
})

it('当前实例不包含目标数据库时提示核对，不采用列表中的其他库', async () => {
  const s = setup(undefined, ['东区'])
  s.context.database = 'other_db'
  await s.update()
  expect(s.hint.value).toContain('没有数据库 other_db')
  expect(s.req).toMatchObject({ instance: 'east', database: '', table: '' })
  expect(s.validTarget.value).toBe(false)
  expect(s.Resources).toHaveBeenCalledTimes(1)
})

it('表不在可见列表时说明原因，不代选其他表或全库', async () => {
  const s = setup(undefined, ['东区'])
  s.context.table = 'refunds'
  await s.update()
  expect(s.hint.value).toContain('没有表 refunds')
  expect(s.req).toMatchObject({ instance: 'east', database: 'commerce', table: '' })
  expect(s.scope.value).toBe('table')
  expect(s.validTarget.value).toBe(false)
})

it('匹配不完整时不自动选组，表名不明确时不得改为全库或选择其他表', async () => {
  const s = setup(undefined, ['东区'])
  s.context.incomplete = true
  s.context.table = ''
  await s.update()
  expect(s.hint.value).toContain('未能核实')
  expect(s.req.group).toBe('')
  await s.choose('东区')
  expect(s.req).toMatchObject({ instance: 'east', database: 'commerce', table: '' })
  expect(s.scope.value).toBe('table')
  expect(s.validTarget.value).toBe(false)
})

it('刷新时若原唯一匹配组变为多个匹配组，清空自动选择并提示核对', async () => {
  const s = setup(undefined, ['东区'])
  await s.update()
  expect(s.validTarget.value).toBe(true)
  s.context.matching.push('西区')
  await s.update()
  expect(s.req.group).toBe('')
  expect(s.validTarget.value).toBe(false)
  expect(s.hint.value).toContain('多个资源组')
})

it('切组立即移除旧选项及下级值，保留用户填写的原因、行数和有效期，忽略迟到实例', async () => {
  const s = setup()
  await s.update()
  await s.choose('东区')
  let resolve!: (names: string[]) => void
  s.GroupInstances.mockReturnValueOnce(
    new Promise<string[]>((r) => {
      resolve = r
    }),
  )
  const stale = s.choose('西区')
  expect(s.instances.value).toEqual([])
  expect(s.dbs.value).toEqual([])
  expect(s.tables.value).toEqual([])
  expect(s.req).toMatchObject({ instance: '', database: '', table: '' })
  expect(s.validTarget.value).toBe(false)
  await s.choose('东区')
  resolve(['west'])
  await stale
  expect(s.instances.value).toEqual(['east', 'archive'])
  expect(s.req).toMatchObject({
    group: '东区',
    instance: '',
    title: '核对订单',
    expires: '2099-01-01',
    limit: 500,
  })
})

it('快速切组时旧数据库请求失败不污染新组，离开表单时废弃未结束的表查询', async () => {
  const s = setup()
  await s.update()
  let reject!: (e: Error) => void
  s.Resources.mockReturnValueOnce(
    new Promise<string[]>((_, r) => {
      reject = r
    }),
  )
  const stale = s.choose('东区')
  await vi.waitFor(() => expect(s.phase.value).toBe('数据库'))
  await s.choose('西区')
  s.req.instance = 'west'
  await s.update('instance')
  reject(new Error('迟到的错误'))
  await stale
  expect(s.failed.value).toBe('')
  expect(s.dbs.value).toEqual(['sales'])
  s.req.database = 'sales'
  const pending = s.update('database')
  s.stop()
  await pending
  expect(s.tables.value).toEqual([])
})

it('刷新重新检查组和实例，空组或接口失败可再次刷新，移除已失效的范围', async () => {
  const s = setup(['东区'], ['东区'])
  await s.update()
  expect(s.validTarget.value).toBe(true)
  s.GroupInstances.mockRejectedValueOnce(new Error('网络异常'))
  await s.update()
  expect(s.failed.value).toMatch(/实例读取失败.*刷新/)
  expect(s.instances.value).toEqual([])
  expect(s.validTarget.value).toBe(false)
  s.GroupInstances.mockResolvedValueOnce([])
  await s.update()
  expect(s.failed.value).toBe('')
  expect(s.hint.value).toMatch(/没有可查询.*刷新/)
  s.ApplicationContext.mockResolvedValueOnce({ ...s.context, groups: ['西区'], matching: [] })
  await s.update()
  expect(s.ApplicationContext).toHaveBeenCalledTimes(4)
  expect(s.GroupInstances).toHaveBeenCalledTimes(3)
  expect(s.req).toMatchObject({ group: '', instance: '', database: '', table: '' })
})
