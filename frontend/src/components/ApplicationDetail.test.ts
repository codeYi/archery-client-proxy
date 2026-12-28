import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { expect, it } from 'vitest'
import type { Grant } from '../bridge'
import ApplicationDetail from './ApplicationDetail.vue'

const row: Grant = {
  applyID: '9007199254740993',
  detailURL: 'https://example.invalid/archery/queryapplydetail/9007199254740993/',
  title: '<b>核对订单</b>',
  status: '待审核',
  group: '分析组',
  owner: '演示用户',
  instance: 'analytics-mysql',
  database: 'commerce',
  table: 'orders',
  limit: 100,
  expires: '2099-01-01',
}

it('直接呈现申请记录、长编号和状态，只将服务端内容作为文本显示', async () => {
  const html = await renderToString(h(ApplicationDetail, { row }))
  expect(html).toContain('&lt;b&gt;核对订单&lt;/b&gt;')
  expect(html).toContain('>9007199254740993</dd>')
  expect(html).toContain('>待审核</dd>')
  expect(html).toContain('>分析组</dd>')
  expect(html).toContain('>orders</dd>')
  expect(html).toContain('刷新进度')
  expect(html).toContain('复制链接')
  expect(html).not.toContain('<a ')
})

it('缺少申请编号仍显示基础详情，不显示无效的刷新和复制操作', async () => {
  const record = { ...row, applyID: undefined, detailURL: '', table: '' }
  const html = await renderToString(h(ApplicationDetail, { row: record }))
  expect(html).toContain('>全库</dd>')
  expect(html).toContain('记录缺少申请编号')
  expect(html).not.toContain('刷新进度')
  expect(html).not.toContain('复制链接')
})
