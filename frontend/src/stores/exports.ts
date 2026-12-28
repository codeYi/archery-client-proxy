import { computed, onBeforeUnmount, shallowRef } from 'vue'
import { api, message, type ExportTask, type ExportRequest } from '../bridge'
import type { ExportView } from './selection'

export function defaultScope(view: Pick<ExportView, 'selected' | 'hasFilter'>): ExportRequest['scope'] {
  return view.selected ? 'selected' : view.hasFilter ? 'filtered' : 'all'
}

export function filename(base: string, now = new Date()) {
  const part = (n: number) => String(n).padStart(2, '0')
  const prefix = Array.from(base.replace(/[\\/:*?"<>|\u0000-\u001f]/g, '_').trim() || 'query')
    .slice(0, 45)
    .join('')
  return (
    prefix +
    '_' +
    now.getFullYear() +
    part(now.getMonth() + 1) +
    part(now.getDate()) +
    '_' +
    part(now.getHours()) +
    part(now.getMinutes()) +
    part(now.getSeconds())
  )
}

function checkName(name: string) {
  if (!name.trim() || /[\\/:*?"<>|\u0000-\u001f]|\.$/.test(name.trim()))
    return '请输入有效的文件名，不含路径、扩展名或特殊字符'
  return ''
}

export function checkCSVPlan(name: string, batchSize: number, maxRows: number) {
  if (!Number.isSafeInteger(batchSize) || batchSize < 1 || batchSize > 5000)
    return '每批行数须为 1 至 5,000 的整数'
  if (!Number.isSafeInteger(maxRows) || maxRows < 1 || maxRows > 10000000)
    return '导出上限须为 1 至 10,000,000 的整数'
  return checkName(name)
}

export function checkPlan(
  name: string,
  count: number,
  columns: number,
  partSize: number,
  format: string,
  header: boolean,
) {
  const nameError = checkName(name)
  if (nameError) return nameError
  if (count < 1) return '当前范围没有记录'
  if (columns < 1) return '请至少勾选一个字段'
  if (!Number.isSafeInteger(partSize) || partSize < 0 || partSize > 2147483647)
    return '请输入有效的分文件行数'
  if (partSize && Math.ceil(count / partSize) > 1000) return '最多拆成 1,000 个文件，请增加每个文件的行数'
  if (format === 'xlsx' && columns > 16384) return 'Excel 工作表一次最多写入 16,384 列'
  if (format === 'xlsx' && Math.min(partSize || count, count) > 1048576 - Number(header))
    return '超出 Excel 单表容量，请减少每个文件的行数或选 CSV'
  return ''
}

export function completionText(task: Pick<ExportTask, 'done' | 'capped'>) {
  const count = task.done.toLocaleString('zh-CN')
  return task.capped ? '仅导出前 ' + count + ' 行，仍有数据未导出' : '已导出 ' + count + ' 行'
}

export function useExports(notify: (s: string) => void) {
  const tasks = shallowRef<ExportTask[]>([])
  const active = computed(() => tasks.value.filter((t) => !t.ended).length)
  let timer: number,
    stopped = false,
    version = 0
  async function poll() {
    if (stopped) return
    const serial = ++version
    clearTimeout(timer)
    try {
      const list = await api().ExportTasks()
      if (stopped || serial !== version) return
      const prev = new Set(tasks.value.filter((t) => t.ended).map((t) => t.id))
      tasks.value = list
      const updates = list.filter((t) => t.ended && !prev.has(t.id))
      const changed = updates.find((t) => t.error) ?? updates.find((t) => t.capped) ?? updates[0]
      if (changed)
        notify(
          changed.error ||
            (changed.status === 'completed'
              ? completionText(changed) + ' · 可在导出任务中打开文件夹'
              : '导出已取消'),
        )
      if (active.value) timer = window.setTimeout(poll, 450)
    } catch (e) {
      if (stopped || serial !== version) return
      notify(message(e))
      timer = window.setTimeout(poll, 3000)
    }
  }
  async function cancelTask(id: string) {
    try {
      await api().CancelExport(id)
      poll()
    } catch (e) {
      notify(message(e))
    }
  }
  async function openFolder(id: string) {
    try {
      await api().OpenExportFolder(id)
    } catch (e) {
      notify(message(e))
    }
  }
  onBeforeUnmount(() => {
    stopped = true
    clearTimeout(timer)
  })
  return { tasks, active, poll, cancelTask, openFolder }
}
