import type { Reply } from '../bridge'
import { quote } from '../stores/catalog'
import type { ExportView } from '../stores/selection'
import { tableDefinition, type TableField } from './tableDefinition'

export const sqlActions = ['INSERT', 'UPDATE', 'DELETE'] as const
type SqlAction = (typeof sqlActions)[number]

const escapes: Record<string, string> = {
  "'": "''",
  '\\': '\\\\',
  '\0': '\\0',
  '\n': '\\n',
  '\r': '\\r',
  '\t': '\\t',
  '\b': '\\b',
  '\x1a': '\\Z',
}

function literal(field: TableField, value: string | null) {
  if (value === null) return 'NULL'
  // 判断依据是表字段类型。长整数和高精度小数始终沿用服务端原文。
  if (
    /^(?:tinyint|smallint|mediumint|int|integer|bigint|decimal|numeric|float|double|real|bit)\b/i.test(
      field.type,
    )
  ) {
    if (!/^-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?$/.test(value))
      throw new Error(`字段 ${field.name} 的值不是有效数值`)
    return value
  }
  return "'" + value.replace(/['\\\0\n\r\t\b\x1a]/g, (c) => escapes[c]) + "'"
}

function resolveColumns(kind: SqlAction, names: string[], ddl: string) {
  const schema = tableDefinition(ddl)
  if (!schema) throw new Error('无法识别表结构，请检查原始 DDL')
  const fields = new Map(schema.fields.map((field) => [field.name.toLowerCase(), field]))
  const columns = names.map((name, index) => {
    const field = fields.get(name.toLowerCase())
    if (!field) throw new Error(`表结构中没有字段 ${name}，请刷新表结构后重试`)
    return { field, index, name: quote(field.name) }
  })
  if (new Set(columns.map((c) => c.name)).size !== columns.length)
    throw new Error('查询结果包含重复字段，请每个字段只查询一次')
  const keys = columns.filter((c) => c.field.primary)
  const values = columns.filter((c) => !c.field.generated && (kind === 'INSERT' || !c.field.primary))
  if (kind !== 'INSERT') {
    const primary = schema.fields.filter((f) => f.primary)
    if (!primary.length) throw new Error('表中没有主键，无法定位单行')
    if (keys.length !== primary.length)
      throw new Error('请在查询中包含全部主键字段（' + primary.map((f) => f.name).join('、') + '）')
  }
  if (kind === 'UPDATE' && !values.length) throw new Error('请至少查询一个可更新的非主键字段')
  if (kind === 'INSERT' && !values.length) throw new Error('没有可插入的字段')
  return { keys, values }
}

export function selectedSql(kind: SqlAction, reply: Reply, view: ExportView, ddl: string) {
  const { queried, data } = reply
  if (!view.selected) throw new Error('请先勾选要复制的行')
  if (
    !queried?.table ||
    !queried.database ||
    !queried.columns?.length ||
    queried.columns.length !== data.columns.length
  )
    throw new Error('仅支持直接查询单表字段的结果')
  if (kind !== 'INSERT' && data.masked) throw new Error('结果已脱敏，无法确认主键原值')
  const { keys, values } = resolveColumns(kind, queried.columns, ddl)
  const ids = view.indices('selected', true)
  if (!ids || ids.length !== view.selected) throw new Error('勾选范围已变化，请重新选择')
  const table = quote(queried.database) + '.' + quote(queried.table)
  const names = values.map((c) => c.name).join(', ')
  const lines: string[] = []
  let length = 0
  for (const id of ids) {
    const row = data.rows[id]
    if (row?.length !== data.columns.length) throw new Error('查询结果不完整，请重新查询')
    const value = (c: (typeof values)[number]) => literal(c.field, row[c.index])
    const pair = (c: (typeof values)[number]) => c.name + ' = ' + value(c)
    let line: string
    if (kind === 'INSERT') {
      line = `INSERT INTO ${table} (${names}) VALUES (${values.map(value).join(', ')});`
    } else {
      if (keys.some((c) => row[c.index] === null))
        throw new Error(`第 ${id + 1} 行主键为 NULL，无法定位单行`)
      const where = keys.map(pair).join(' AND ')
      line =
        kind === 'UPDATE'
          ? `UPDATE ${table} SET ${values.map(pair).join(', ')} WHERE ${where};`
          : `DELETE FROM ${table} WHERE ${where};`
    }
    // 每行都包含表名和字段名，避免全选时在 WebView 和剪贴板间传递过大的文本。
    length += line.length + 1
    if (length > 16 * 1024 * 1024) throw new Error('生成的 SQL 过长，请减少勾选行数后分批复制')
    lines.push(line)
  }
  return lines.join('\n')
}
