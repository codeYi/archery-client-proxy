import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createUpdates } from './updates'

const repository = 'team/desktop'
const current = { tag: '', ready: false, size: 0, file: '' }
const release = { tag: 'v0.2.0', ready: true, size: 5024, file: 'ArcheryDesktop-macos-universal.dmg' }
const bridge = {
  UpdateSettings: vi.fn(async () => ({ repository, version: '0.1.0' })),
  CheckUpdate: vi.fn(async (_repo: string) => current),
  DownloadUpdate: vi.fn(async (_tag: string) => '/desktop/update.dmg'),
  CancelUpdate: vi.fn(),
}
beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('window', { go: { desktop: { App: bridge } }, setTimeout, clearTimeout })
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  vi.useRealTimers()
})

it('启动时检查固定仓库，发现未发布标签后 10 分钟重查，退出后停止', async () => {
  const updates = createUpdates()
  bridge.CheckUpdate.mockResolvedValueOnce({ ...release, ready: false }).mockResolvedValueOnce(release)
  await updates.start()
  expect(bridge.CheckUpdate).toHaveBeenCalledWith(repository)
  expect(updates.state.result?.ready).toBe(false)
  await updates.download()
  expect(bridge.DownloadUpdate).not.toHaveBeenCalled()
  await vi.advanceTimersByTimeAsync(600000)
  expect(updates.state.result?.ready).toBe(true)
  expect(bridge.DownloadUpdate).not.toHaveBeenCalled()
  await updates.download()
  expect(bridge.DownloadUpdate).toHaveBeenCalledWith(release.tag)
  expect(updates.state.saved).toBe('/desktop/update.dmg')
  updates.stop()
  await vi.advanceTimersByTimeAsync(24 * 3600000)
  expect(bridge.CheckUpdate).toHaveBeenCalledTimes(2)
})

it('网络失败时静默记录错误，保留手动重试，并按六小时间隔检查', async () => {
  const updates = createUpdates()
  bridge.CheckUpdate.mockRejectedValueOnce(new Error('网络异常'))
  await updates.start()
  expect(updates.state.visible).toBe(false)
  expect(updates.state.error).toBe('网络异常')
  await updates.check(repository)
  expect(updates.state.error).toBe('')
  expect(updates.state.result?.tag).toBe('')
  await vi.advanceTimersByTimeAsync(6 * 3600000)
  expect(bridge.CheckUpdate).toHaveBeenCalledTimes(3)
  updates.stop()
})
