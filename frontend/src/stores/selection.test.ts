import { describe, expect, it } from 'vitest'
import {
  checked,
  clearSelection,
  createSelection,
  exportView,
  searchKey,
  selectRows,
  setVisibility,
} from './selection'

describe('勾选查询结果', () => {
  it('仅大小写或首尾空白变化不会误判为等待网格筛选', () => {
    expect(searchKey('  Alpha  ')).toBe(searchKey('ALPHA'))
    expect(searchKey('   ')).toBe('')
  })
  it('百万行全选及反选只存储例外行，可重复勾选同一行', () => {
    const s = createSelection()
    const total = 1_000_000
    selectRows(s, total, 'check')
    expect(s.selected).toBe(total)
    expect(s.exceptions.size).toBe(0)
    selectRows(s, total, 'uncheck', [5, 5, 7])
    expect(s.selected).toBe(total - 2)
    expect(s.exceptions.size).toBe(2)
    selectRows(s, total, 'invert')
    expect(s.selected).toBe(2)
    expect(checked(s, 5)).toBe(true)
    expect(checked(s, 6)).toBe(false)
    selectRows(s, total, 'uncheck')
    expect(s.selected).toBe(0)
    expect(s.exceptions.size).toBe(0)
  })
  it('筛选后的全选、反选和取消全选只改动可见行，清空包括隐藏行', () => {
    const s = createSelection()
    selectRows(s, 8, 'check', [1, 5])
    setVisibility(s, new Int32Array([4, 5, 6]))
    expect(s.visibleSelected).toBe(1)
    selectRows(s, 8, 'invert')
    expect(s.visibleSelected).toBe(2)
    expect(s.selected).toBe(3)
    selectRows(s, 8, 'check')
    expect(s.visibleSelected).toBe(3)
    expect(s.selected).toBe(4)
    selectRows(s, 8, 'uncheck')
    expect(s.visibleSelected).toBe(0)
    expect(s.selected).toBe(1)
    expect(checked(s, 1)).toBe(true)
    clearSelection(s)
    expect(s.selected).toBe(0)
    expect(checked(s, 1)).toBe(false)
  })
  it('全选后的筛选与取消筛选能正确更新命中数', () => {
    const s = createSelection()
    selectRows(s, 8, 'check')
    selectRows(s, 8, 'uncheck', [2, 7])
    setVisibility(s, new Int32Array([7, 5, 3]))
    expect(s.visibleSelected).toBe(2)
    selectRows(s, 8, 'invert')
    expect(s.visibleSelected).toBe(1)
    expect(s.selected).toBe(5)
    setVisibility(s, null)
    expect(s.visibleSelected).toBe(5)
    expect(checked(s, 7)).toBe(true)
  })
})

describe('导出范围快照', () => {
  const rows = [
    ['b', '2'],
    ['a', '11'],
    ['b', '2'],
    ['a', '2'],
    [null, '3'],
  ]
  it('原始行号与网格排序相互独立，多列排序、同值行和隐藏勾选都稳定', () => {
    const s = createSelection()
    s.sort = [
      { column: 0, direction: 'asc' },
      { column: 1, direction: 'desc' },
    ]
    selectRows(s, rows.length, 'check', [3, 2, 0, 1])
    setVisibility(s, new Int32Array([4, 3, 0]))
    const view = exportView(s, rows)
    clearSelection(s)
    setVisibility(s, null)
    s.sort = []
    expect(view).toMatchObject({
      total: 5,
      selected: 4,
      hidden: 2,
      filtered: 3,
      hasSort: true,
      hasFilter: true,
    })
    expect(view.indices('all', true)).toEqual([4, 1, 3, 0, 2])
    expect(view.indices('all', false)).toBeNull()
    expect(view.indices('selected', true)).toEqual([1, 3, 0, 2])
    expect(view.indices('selected', false)).toEqual([0, 1, 2, 3])
    expect(view.indices('filtered', true)).toEqual([4, 3, 0])
    expect(view.indices('filtered', false)).toEqual([0, 3, 4])
  })
  it('零匹配和零勾选均返回空下标，不回退到全部', () => {
    const s = createSelection()
    setVisibility(s, new Int32Array(0))
    const view = exportView(s, rows)
    expect(view).toMatchObject({ filtered: 0, selected: 0, hasFilter: true })
    expect(view.indices('filtered', true)).toEqual([])
    expect(view.indices('selected', false)).toEqual([])
  })
  it('使用排除集时只发送选中的行号', () => {
    const s = createSelection()
    selectRows(s, rows.length, 'check')
    selectRows(s, rows.length, 'uncheck', [3])
    const view = exportView(s, rows)
    expect(view.indices('selected', true)).toEqual([0, 1, 2, 4])
    expect(view.indices('all', true)).toBeNull()
    expect(view.hasSort).toBe(false)
  })
  it('已有全量排序时复用网格顺序，筛选结果覆盖全部勾选时同样适用', () => {
    const s = createSelection()
    s.sort = [{ column: 0, direction: 'asc' }]
    s.sortedRows = new Int32Array([4, 1, 3, 0, 2])
    selectRows(s, rows.length, 'check', [0, 3, 4])
    const view = exportView(s, rows)
    expect(view.hasFilter).toBe(false)
    expect(view.indices('all', true)).toEqual([4, 1, 3, 0, 2])
    expect(view.indices('selected', true)).toEqual([4, 3, 0])
    s.sortedRows = null
    setVisibility(s, new Int32Array([4, 3, 0]))
    expect(exportView(s, rows).indices('selected', true)).toEqual([4, 3, 0])
  })
})
