import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { afterEach, expect, it, vi } from 'vitest'
import { copyText } from '../bridge'
import ApplicationLink from './ApplicationLink.vue'

const detail = 'https://example.invalid/archery/queryapplydetail/701/'
const list = 'https://example.invalid/archery/queryapplylist/'
const active = () => true

function clipboard() {
  const ClipboardSetText = vi.fn()
  const writeText = vi.fn().mockResolvedValue(undefined)
  vi.stubGlobal('window', { runtime: { ClipboardSetText } })
  vi.stubGlobal('navigator', { clipboard: { writeText } })
  return { ClipboardSetText, writeText }
}
afterEach(() => vi.unstubAllGlobals())

it('回执显示完整的详情链接，列表链接独立标注，缺少链接时不提供按钮', async () => {
  const receipt = await renderToString(h(ApplicationLink, { kind: 'detail', url: detail }))
  expect(receipt).toContain('>' + detail + '</span>')
  expect(receipt).toContain('复制链接')
  const fallback = await renderToString(h(ApplicationLink, { kind: 'list', url: list }))
  expect(fallback).toContain('>' + list + '</span>')
  expect(fallback).toContain('复制申请列表链接')
  expect(fallback).not.toContain('复制链接')
  const absent = await renderToString(h(ApplicationLink, { kind: 'record', url: '' }))
  expect(absent).not.toContain('<button')
})

it('优先使用原生剪贴板，失败后再尝试浏览器，两个都失败时可转为手动复制', async () => {
  const { ClipboardSetText, writeText } = clipboard()
  ClipboardSetText.mockResolvedValueOnce(true)
    .mockResolvedValueOnce(false)
    .mockRejectedValueOnce(new Error())
  expect(await copyText(detail, active)).toBe(true)
  expect(ClipboardSetText).toHaveBeenCalledWith(detail)
  expect(writeText).not.toHaveBeenCalled()
  expect(await copyText(list, active)).toBe(true)
  expect(writeText).toHaveBeenCalledWith(list)
  writeText.mockRejectedValueOnce(new Error())
  expect(await copyText(detail, active)).toBe(false)
})

it('切换页面后原生复制失败，不再把旧链接写入浏览器剪贴板', async () => {
  const { ClipboardSetText, writeText } = clipboard()
  let current = true
  ClipboardSetText.mockResolvedValue(false)
  const pending = copyText(detail, () => current)
  current = false
  expect(await pending).toBe(false)
  expect(writeText).not.toHaveBeenCalled()
})
