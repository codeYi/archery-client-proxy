import { afterEach, expect, it, vi } from 'vitest'
import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { updates } from '../stores/updates'
import UpdateButton from './UpdateButton.vue'
import UpdateDialog from './UpdateDialog.vue'

afterEach(() => {
  updates.stop()
  vi.unstubAllGlobals()
})

it('下载时显示实际进度，后台下载也可查看，校验完成后清除进度', async () => {
  let notify: ((data: unknown) => void) | undefined
  const file = 'ArcheryDesktop-macos-universal.dmg'
  let finish!: (path: string) => void
  const done = new Promise<string>((resolve) => { finish = resolve })
  const App = {
    UpdateSettings: async () => ({ repository: 'team/app', version: '0.2.0' }),
    CheckUpdate: async () => ({ tag: 'v0.3.0', file, size: 20 * 1048576, ready: true }),
    DownloadUpdate: () => done,
  }
  const runtime = {
    EventsOn(name: string, handler: typeof notify) {
      if (name === 'update:progress') notify = handler
      return () => { notify = undefined }
    },
  }
  vi.stubGlobal('window', { go: { desktop: { App } }, runtime, setTimeout, clearTimeout })
  await updates.start()
  const pending = updates.download()
  try {
    notify?.({ phase: 'downloading', downloaded: 5 * 1048576, speed: 65536 })
    const html = await renderToString(h(UpdateDialog))
    expect(html).toContain('25%')
    expect(html).toContain('5.0 / 20.0 MB')
    expect(html).toContain('64 KB/s')
    expect(await renderToString(h(UpdateButton, { disabled: false }))).toContain('25%')
    notify?.({ phase: 'retrying', downloaded: 5 * 1048576, speed: 0 })
    expect(await renderToString(h(UpdateDialog))).toContain('重试')
    notify?.({ phase: 'verifying', downloaded: 20 * 1048576, speed: 0 })
    expect(await renderToString(h(UpdateDialog))).toContain('正在校验')
  } finally {
    finish('/downloads/update.dmg')
    await pending
  }
  expect(updates.state.saved).toBe('/downloads/update.dmg')
  expect(await renderToString(h(UpdateButton, { disabled: false }))).toContain('下载完成')
})
