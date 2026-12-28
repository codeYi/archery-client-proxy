import { afterEach, expect, it, vi } from 'vitest'
import { useDescriptions } from './descriptions'

const target = ['demo-east', 'commerce', 'orders'] as const

function setup() {
  const Describe = vi.fn().mockResolvedValue('表结构')
  vi.stubGlobal('window', { go: { desktop: { App: { Describe } } } })
  return { Describe, ...useDescriptions() }
}

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

it('合并同表并发读取，强制刷新时所有调用等待新结果', async () => {
  const { describe, Describe } = setup()
  Describe.mockResolvedValueOnce('初版').mockResolvedValueOnce('新版')
  const first = describe(...target)
  expect(describe(...target)).toBe(first)
  expect(await first).toBe('初版')
  expect(await describe(...target)).toBe('初版')
  const refresh = describe(...target, true)
  expect(describe(...target)).toBe(refresh)
  expect(describe(...target, true)).toBe(refresh)
  expect(await refresh).toBe('新版')
  expect(await describe(...target)).toBe('新版')
  expect(Describe.mock.calls).toEqual([target, target])
})

it('按工作台、实例、库、表精确区分，不受标识符中的分隔符影响', async () => {
  const { describe, Describe } = setup()
  await describe(...target)
  await describe('demo-west', 'commerce', 'orders')
  await describe('demo-east', 'reports', 'orders')
  await describe('demo-east', 'commerce', 'Orders')
  await describe('demo-east', 'commerce.public', 'orders')
  await describe('demo-east', 'commerce', 'public.orders')
  await useDescriptions().describe(...target)
  await describe(...target)
  expect(Describe).toHaveBeenCalledTimes(7)
})

it('过期时间从响应成功计时，重复读取不延长有效期', async () => {
  vi.useFakeTimers()
  const { describe, Describe } = setup()
  await describe(...target)
  vi.advanceTimersByTime(59_999)
  await describe(...target)
  expect(Describe).toHaveBeenCalledTimes(1)
  vi.advanceTimersByTime(1)
  await describe(...target)
  expect(Describe).toHaveBeenCalledTimes(2)
})

it('强制刷新失败或返回空值后不会复用旧结果，下次可重试', async () => {
  const { describe, Describe } = setup()
  await describe(...target)
  Describe.mockRejectedValueOnce(new Error('读取失败')).mockResolvedValueOnce('  ')
  await expect(describe(...target, true)).rejects.toThrow('读取失败')
  await expect(describe(...target)).rejects.toThrow('未返回表结构')
  expect(await describe(...target)).toBe('表结构')
  expect(Describe).toHaveBeenCalledTimes(4)
})

it.each([true, false])('清空前的请求晚到不会回填或移除新请求（旧请求先返回 %s）', async (oldFirst) => {
  const { describe, Describe, clear } = setup()
  let finishOld!: (ddl: string) => void
  let finishNew!: (ddl: string) => void
  Describe.mockReturnValueOnce(
    new Promise<string>((resolve) => {
      finishOld = resolve
    }),
  ).mockReturnValueOnce(
    new Promise<string>((resolve) => {
      finishNew = resolve
    }),
  )
  const old = describe(...target)
  clear()
  const fresh = describe(...target)
  if (oldFirst) {
    finishOld('旧')
    await old
    expect(describe(...target)).toBe(fresh)
  }
  finishNew('新')
  await fresh
  if (!oldFirst) {
    finishOld('旧')
    await old
  }
  expect(await describe(...target)).toBe('新')
  clear()
  expect(await describe(...target)).toBe('表结构')
  expect(Describe).toHaveBeenCalledTimes(3)
})

it('仅保留最近使用的 64 张表，超长定义完整返回但不缓存', async () => {
  const { describe, Describe } = setup()
  const read = (n: number) => describe('demo-east', 'commerce', 'orders_' + n)
  for (let i = 0; i < 64; i++) await read(i)
  await read(0)
  await read(64)
  await read(0)
  expect(Describe).toHaveBeenCalledTimes(65)
  await read(1)
  expect(Describe).toHaveBeenCalledTimes(66)
  const large = '字'.repeat(65_537)
  Describe.mockResolvedValueOnce(large)
  expect(await describe(...target)).toBe(large)
  expect(await describe(...target)).toBe('表结构')
})
