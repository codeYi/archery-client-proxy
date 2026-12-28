import { afterEach, expect, it, vi } from 'vitest'
import { approvalCounts } from './approvals'

afterEach(() => vi.unstubAllGlobals())
it('提醒只读取 SQL 和权限的个人待办总数，失败保留旧值', async () => {
  const WorkPage = vi.fn(async (kind: string) => ({ total: kind === 'sql' ? 2 : 3, rows: [] }))
  vi.stubGlobal('window', { go: { desktop: { App: { WorkPage } } } })
  const state = approvalCounts()
  await state.refresh()
  expect(WorkPage.mock.calls).toEqual([
    ['sql', 0, true],
    ['access', 0, true],
  ])
  expect(state.total.value).toBe(5)
  WorkPage.mockRejectedValueOnce(new Error('网络错误'))
  await state.refresh()
  expect(state.total.value).toBe(5)
  expect(state.error.value).toBe('网络错误')
})
it('审批后强制刷新的计数不被旧响应和退出后的响应覆盖', async () => {
  let resolve!: (arg: { total: number }) => void
  const WorkPage = vi
    .fn()
    .mockResolvedValue({ total: 0 })
    .mockImplementationOnce(
      () =>
        new Promise((r) => {
          resolve = r
        }),
    )
  vi.stubGlobal('window', { go: { desktop: { App: { WorkPage } } } })
  const state = approvalCounts()
  const old = state.refresh()
  await state.refresh(true)
  resolve({ total: 9 })
  await old
  expect(state.total.value).toBe(0)
  WorkPage.mockResolvedValue({ total: 7 })
  const final = state.refresh()
  state.stop()
  await final
  expect(state.total.value).toBe(0)
})
