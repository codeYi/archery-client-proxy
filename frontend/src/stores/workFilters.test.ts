import { beforeEach, describe, expect, it, vi } from 'vitest'
import { resetBridge } from '../bridge'
import { dedupeUsers, mergeCandidateUsers, parseManualUsers, useWorkFilters } from './workFilters'

describe('workFilters helpers', () => {
  it('parses and deduplicates batch user names with Chinese/English delimiters', () => {
    expect(parseManualUsers(' 黎明强、杨辰卓，甯明洁,杨辰卓;\n赖伟祥 ')).toEqual([
      '黎明强',
      '杨辰卓',
      '甯明洁',
      '赖伟祥',
    ])
    expect(dedupeUsers(['Alice', ' alice ', 'Bob'])).toEqual(['Alice', 'Bob'])
  })

  it('merges scanned user counts with row owners and saved zero-count users', () => {
    const merged = mergeCandidateUsers(
      [
        { user: '杨辰卓', count: 5 },
        { user: '黎明强', count: 2 },
      ],
      ['黎明强', '新同事'],
      ['暂未提单同事', '杨辰卓'],
    )
    expect(merged).toEqual([
      { user: '杨辰卓', count: 5 },
      { user: '黎明强', count: 2 },
      { user: '新同事', count: 1 },
      { user: '暂未提单同事', count: 0 },
    ])
  })
})

describe('useWorkFilters store', () => {
  const WorkFilters = vi.fn()
  const SaveWorkFilters = vi.fn()
  const WorkUsers = vi.fn()

  beforeEach(() => {
    resetBridge()
    WorkFilters.mockReset()
    SaveWorkFilters.mockReset()
    WorkUsers.mockReset()
    vi.stubGlobal('window', {
      go: {
        desktop: {
          App: {
            WorkFilters,
            SaveWorkFilters,
            WorkUsers,
          },
        },
      },
    })
  })

  it('两类待审共用条件和选中项，上线工单独立', async () => {
    WorkFilters.mockResolvedValue({
      sql: {
        activeId: 'sql-team',
        presets: [{ id: 'sql-team', name: 'DBA重点', users: ['张三'] }],
      },
      access: { activeId: '', presets: [] },
      changes: { activeId: '', presets: [] },
    })
    SaveWorkFilters.mockResolvedValue(undefined)

    const store = useWorkFilters()
    await store.init()

    expect(store.activePreset('sql')?.name).toBe('DBA重点')
    expect(store.activePreset('access')?.name).toBe('DBA重点')

    const created = await store.savePreset('access', {
      name: 'ERP组',
      users: ['黎明强', '杨辰卓', '黎明强'],
    })
    expect(created.ok).toBe(true)
    expect(store.activePreset('access')?.users).toEqual(['黎明强', '杨辰卓'])
    expect(store.tabs.value.sql.presets.map((p) => p.name)).toEqual(['DBA重点', 'ERP组'])
    expect(store.activePreset('sql')?.name).toBe('ERP组')
    expect(SaveWorkFilters).toHaveBeenCalledTimes(1)

    // 同一组待审条件不可重名，上线工单可以独立使用同名条件
    const dupSameTab = await store.savePreset('sql', { name: 'erp组', users: ['王五'] })
    expect(dupSameTab.ok).toBe(false)
    const sameNameOtherTab = await store.savePreset('changes', { name: 'ERP组', users: ['王五'] })
    expect(sameNameOtherTab.ok).toBe(true)

    // 切换回「全部」并记住状态
    await store.selectPreset('access', '')
    expect(store.activePreset('access')).toBeUndefined()
    expect(store.tabs.value.sql.activeId).toBe('')
    expect(store.activePreset('changes')?.name).toBe('ERP组')

    // 删除当前选中的条件会自动回退至「全部」
    await store.selectPreset('sql', 'sql-team')
    expect(store.activePreset('access')?.id).toBe('sql-team')
    await store.savePreset('access', { id: 'sql-team', name: '运维', users: ['李四'] })
    expect(store.activePreset('sql')?.users).toEqual(['李四'])
    const removed = await store.deletePreset('sql', 'sql-team')
    expect(removed).toEqual({ ok: true, wasActive: true })
    expect(store.activePreset('sql')).toBeUndefined()
    expect(store.tabs.value.access.presets.map((p) => p.name)).toEqual(['ERP组'])
    expect(store.activePreset('changes')?.users).toEqual(['王五'])
  })

  it('保存失败后两类待审一起回退，候选工单数保持按页统计', async () => {
    WorkFilters.mockResolvedValue({
      access: { activeId: 'a', presets: [{ id: 'a', name: '研发', users: ['李四'] }] },
    })
    const store = useWorkFilters()
    await store.init()
    expect(store.activePreset('sql')?.name).toBe('研发')
    store.recordScannedUsers('sql', [{ user: '李四', count: 2 }])
    store.recordScannedUsers('access', [{ user: '李四', count: 1 }])
    SaveWorkFilters.mockRejectedValueOnce(new Error('保存失败'))
    const result = store.selectPreset('sql', '')
    expect(store.activePreset('access')).toBeUndefined()
    expect(await result).toBe(false)
    for (const kind of ['sql', 'access'] as const) expect(store.activePreset(kind)?.id).toBe('a')
    expect(store.scannedUsers.value.sql[0].count).toBe(2)
    expect(store.scannedUsers.value.access[0].count).toBe(1)
  })
})
