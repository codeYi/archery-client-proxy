import { describe, expect, it } from 'vitest'
import { checkCSVPlan, checkPlan, defaultScope, filename } from './exports'

describe('导出参数', () => {
  it('勾选优先，其次是筛选，最后才是本次全部', () => {
    expect(defaultScope({ selected: 2, hasFilter: true })).toBe('selected')
    expect(defaultScope({ selected: 2, hasFilter: false })).toBe('selected')
    expect(defaultScope({ selected: 0, hasFilter: true })).toBe('filtered')
    expect(defaultScope({ selected: 0, hasFilter: false })).toBe('all')
  })
  it('默认名移除路径特殊字符并使用本地时间', () => {
    expect(filename('n/a:b?', new Date(2026, 2, 2, 10, 9, 8))).toBe('n_a_b__20260302_100908')
    expect(checkPlan('../dir', 20, 5, 0, 'csv', true)).not.toBe('')
  })
  it('空行、空字段和错误拆分参数不能提交', () => {
    for (const [rows, cols, part] of [
      [0, 2, 0],
      [10, 0, 0],
      [2, 2, -1],
      [3, 2, 1.5],
      [1001, 1, 1],
    ]) {
      expect(checkPlan('file', rows, cols, part, 'csv', true)).not.toBe('')
    }
    expect(checkPlan('file', 1000, 1, 1, 'csv', true)).toBe('')
  })
  it('Excel 容量按每份计算且包含表头', () => {
    expect(checkPlan('file', 1048576, 1, 0, 'xlsx', true)).not.toBe('')
    expect(checkPlan('file', 1048576, 1, 0, 'xlsx', false)).toBe('')
    expect(checkPlan('file', 2000000, 1, 100000, 'xlsx', true)).toBe('')
    expect(checkPlan('file', 1, 16385, 0, 'xlsx', true)).not.toBe('')
  })
  it('后台 CSV 任务的每批行数和总上限都必须为正整数，且有明确上界', () => {
    expect(checkCSVPlan('orders', 1, 1)).toBe('')
    expect(checkCSVPlan('orders', 5000, 10000000)).toBe('')
    expect(checkCSVPlan('orders', 1000, 20)).toBe('')
    expect(checkCSVPlan('a/b', 500, 100)).toMatch(/文件名/)
    for (const n of [0, -1, 1.2, Number.NaN, Infinity]) {
      expect(checkCSVPlan('orders', n, 1)).toMatch(/每批/)
      expect(checkCSVPlan('orders', 1, n)).toMatch(/上限/)
    }
    expect(checkCSVPlan('orders', 5001, 1000)).toMatch(/每批/)
    expect(checkCSVPlan('orders', 1000, 10000001)).toMatch(/上限/)
  })
})
