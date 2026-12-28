import { expect, it } from 'vitest'
import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import SignIn from './SignIn.vue'

it('登录页直接显示 Archery 表单，不提供其他连接方式', async () => {
  const html = await renderToString(h(SignIn, { address: '', username: '', notice: '' }))
  // public 内的图标由应用提供，不能让测试运行器按 Windows 文件路径加载。
  expect(html).toContain('src="/mark.svg"')
  expect(html).toContain('登录 Archery')
  expect(html).toContain('服务地址')
  expect(html).toContain('进入离线演示')
  expect(html).not.toContain('aria-label="连接方式"')
  expect(html).not.toContain('MySQL 直连')
})

it('Archery 登录默认记住密码，只读确认仍需手动勾选', async () => {
  const html = await renderToString(h(SignIn, { address: '', username: '', notice: '' }))
  const checks = html.match(/<input[^>]*type="checkbox"[^>]*>/g) ?? []
  expect(checks).toHaveLength(2)
  expect(checks.find((tag) => tag.includes('required'))).not.toContain('checked')
  expect(checks.find((tag) => !tag.includes('required'))).toContain('checked')
  expect(html).toContain('在本机记住密码')
})
