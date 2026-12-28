import { afterEach, expect, it, vi } from 'vitest'
import { useArcheryLogin } from './login'

const saved = { server: 'https://example.test/site', user: 'alice' }

function bridge(methods: Record<string, unknown> = {}) {
  vi.stubGlobal('window', {
    go: { desktop: { App: { SavedLogin: async () => saved, ...methods } } },
  })
}

afterEach(() => vi.unstubAllGlobals())

it('重启后只恢复地址和账号，密码留在系统凭据库，切换目标会清空输入和只读确认', async () => {
  bridge()
  const form = useArcheryLogin('', '')
  await form.restore()
  expect(form.address.value).toBe(saved.server)
  expect(form.name.value).toBe(saved.user)
  expect(form.pass.value).toBe('')
  expect(form.usingSaved.value).toBe(true)
  form.address.value += '/'
  expect(form.usingSaved.value).toBe(true)
  form.pass.value = 'typed'
  form.show.value = true
  form.readOnly.value = true
  expect(form.usingSaved.value).toBe(false)
  form.name.value = 'bob'
  expect(form.usingSaved.value).toBe(false)
  expect(form.pass.value).toBe('')
  expect(form.show.value).toBe(false)
  expect(form.readOnly.value).toBe(false)
  form.name.value = 'alice'
  expect(form.usingSaved.value).toBe(true)
  form.address.value = 'https://example.test/other'
  expect(form.usingSaved.value).toBe(false)
})

it('迟到的读取结果不覆盖用户已输入的目标或手动密码', async () => {
  bridge()
  const form = useArcheryLogin('', '')
  const pending = form.restore()
  form.address.value = 'https://new.example'
  form.pass.value = 'typed'
  await pending
  expect(form.address.value).toBe('https://new.example')
  expect(form.name.value).toBe('')
  expect(form.pass.value).toBe('typed')
  expect(form.usingSaved.value).toBe(false)
})

it('删除失败时仍可重试，成功后不再复用或默认保存', async () => {
  bridge({
    ForgetLogin: async () => {
      throw new Error('locked')
    },
  })
  const form = useArcheryLogin(saved.server, saved.user)
  await form.restore()
  await expect(form.forget()).rejects.toThrow('locked')
  expect(form.usingSaved.value).toBe(true)
  bridge({ ForgetLogin: async () => {} })
  await form.forget()
  expect(form.usingSaved.value).toBe(false)
  expect(form.remember.value).toBe(false)
  expect(form.name.value).toBe('alice')
})

it('取消记住后只使用本次密码，下次打开仍尊重这个选择', async () => {
  const preferences = new Map<string, string>()
  const storage = {
    getItem: (key: string) => preferences.get(key) ?? null,
    setItem: (key: string, value: string) => preferences.set(key, value),
  }
  bridge({
    SavedLogin: async () => ({ server: '', user: '' }),
    Login: async (site: string, user: string, password: string, confirmed: boolean) => {
      if (site !== saved.server || user !== saved.user || password !== ' typed ' || !confirmed)
        throw new Error('登录参数错误')
      return { user, needOTP: false, watermark: true }
    },
  })
  Object.assign(window, { localStorage: storage })
  const form = useArcheryLogin(saved.server, saved.user)
  form.remember.value = false
  form.pass.value = ' typed '
  form.readOnly.value = true
  expect((await form.submit()).user).toBe('alice')
  expect(useArcheryLogin('', '').remember.value).toBe(false)
  expect(Array.from(preferences.values())).toEqual(['false'])
})

it('关闭记住密码后，即使切回已有记录的账号也只使用手动输入', async () => {
  bridge({
    Login: async () => ({ user: 'alice', needOTP: false, watermark: true }),
  })
  const form = useArcheryLogin(saved.server, 'bob')
  await form.restore()
  form.remember.value = false
  form.name.value = 'alice'
  expect(form.usingSaved.value).toBe(false)
  form.pass.value = 'manual'
  expect((await form.submit()).user).toBe('alice')
})
