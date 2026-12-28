// 只处理编辑器的选区和光标定位。只读校验由 Go 和服务端负责。
interface Segment {
  start: number
  end: number
  unfinished: boolean
}

function segments(sql: string): Segment[] {
  const result: Segment[] = []
  let start = 0
  let hasCode = false
  let unfinished = false

  function finish(end: number) {
    if (hasCode || unfinished) result.push({ start, end, unfinished })
    start = end + 1
    hasCode = false
  }

  let i = 0
  while (i < sql.length) {
    const c = sql[i]!
    if (c === ';') {
      finish(i++)
    } else if (/\s/.test(c)) {
      i++
    } else if (
      c === '#' ||
      (sql.startsWith('--', i) && (sql.charCodeAt(i + 2) <= 32 || i + 2 === sql.length))
    ) {
      while (i < sql.length && sql[i] !== '\r' && sql[i] !== '\n') i++
    } else if (sql.startsWith('/*', i)) {
      const end = sql.indexOf('*/', i + 2)
      if (end < 0) {
        unfinished = true
        break
      }
      i = end + 2
    } else if (c === "'" || c === '"' || c === '`') {
      hasCode = true
      unfinished = true
      i++
      while (i < sql.length) {
        if (sql[i] === '\\' && c !== '`') {
          i += 2
        } else if (sql[i] === c) {
          i++
          if (sql[i] === c) {
            i++ // MySQL 可以连续写两次引号表示转义
          } else {
            unfinished = false
            break
          }
        } else {
          i++
        }
      }
    } else {
      hasCode = true
      i++
    }
  }
  finish(sql.length)
  return result
}

export function sqlStatement(sql: string, cursor: number, selection = ''): string {
  // 显式选中空白时提示用户，不能悄悄执行选区外的 SQL。
  const selected = selection.length > 0
  const source = selected ? selection : sql
  const parts = segments(source)
  if (selected && parts.length > 1) throw new Error('请一次只选中一条 SQL 语句')
  const part = parts.find((s) => selected || cursor <= s.end) ?? parts.at(-1)
  if (!part) throw new Error('请先输入 SQL 语句')
  if (part.unfinished) throw new Error('请检查 SQL 的引号或注释是否完整')
  return source.slice(part.start, part.end).trim()
}

// 面向 SQL 上线提取：优先使用完整选区（支持多条分号分隔的 DML/DDL），无选区时返回整个脚本。
export function sqlChangeBatch(sql: string, selection = ''): string {
  const source = selection.length > 0 ? selection : sql
  const parts = segments(source)
  if (!parts.length) return ''
  if (parts.some((p) => p.unfinished)) throw new Error('请检查 SQL 的引号或注释是否完整')
  const first = parts[0]!
  const last = parts.at(-1)!
  const end = source[last.end] === ';' ? last.end + 1 : last.end
  return source.slice(first.start, end).trim()
}
