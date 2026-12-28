import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { expect, it } from 'vitest'
import type { ExportTask } from '../bridge'
import { createSelection, exportView } from '../stores/selection'
import CSVExportDialog from './CSVExportDialog.vue'
import ExportDialog from './ExportDialog.vue'
import ExportTasks from './ExportTasks.vue'

it('后台导出无需查询结果，可确认即将执行的语句、库及两个行数限制', async () => {
  const query = {
    instance: 'demo-east',
    database: 'commerce',
    sql: 'SELECT id FROM orders WHERE city IS NULL ORDER BY id LIMIT 20',
    limit: 0,
  }
  const form = await renderToString(h(CSVExportDialog, { query, base: 'orders' }))
  expect(form).toContain(query.sql)
  expect(form).toContain('demo-east / commerce')
  expect(form).toContain('value="100000"')
  expect(form).toContain('value="1000"')
  expect(form).toContain('字段名或别名')
  expect(form).not.toContain('disabled')
})

it('当前结果仍可选范围，默认带字段表头的 CSV', async () => {
  const rows = [['001']]
  const reply = {
    id: 'demo',
    exportReason: '',
    data: { rows, columns: ['id'], duration: '', delay: '', masked: false, ruleHit: false },
  }
  const view = exportView(createSelection(), rows)
  const form = await renderToString(h(ExportDialog, { view, reply, base: 'orders', tabId: 'a' }))
  expect(form).toMatch(/<input (?=[^>]*value="csv")[^>]*checked/)
  expect(form).toMatch(/<input [^>]*checked[^>]*>包含表头/)
  expect(form).not.toMatch(/<button class="primary" disabled/)
})

const task: ExportTask = {
  id: '1',
  path: 'demo.csv',
  format: 'csv',
  parts: 1,
  direct: true,
  done: 2000,
  total: 0,
  started: Date.now(),
  ended: 0,
  batches: 2,
  status: 'running',
  capped: false,
  masked: true,
  error: '',
}

it('后台任务总数未知时展示已处理行数和批次，支持取消', async () => {
  const html = await renderToString(h(ExportTasks, { tasks: [task] }))
  expect(html).toContain('已处理')
  expect(html).toContain('2 批')
  expect(html).toContain('已脱敏')
  expect(html).toContain('取消')
  expect(html).not.toContain('/ 0 行')
  expect(html).not.toContain('max="0"')
})

it('确有剩余行的后台任务才显示上限提示，仍可打开已保存的文件夹', async () => {
  const result = async (capped: boolean) =>
    renderToString(
      h(ExportTasks, {
        tasks: [{ ...task, total: 2000, ended: Date.now(), status: 'completed', capped }],
      }),
    )
  const partial = await result(true)
  expect(partial).toContain('已达上限')
  expect(partial).toContain('仅导出前 2,000 行，仍有数据未导出')
  expect(partial).toContain('打开文件夹')
  const full = await result(false)
  expect(full).toContain('已完成')
  expect(full).toContain('已导出 2,000 行')
  expect(full).not.toContain('上限')
})
