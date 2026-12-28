import { sqlStatement } from './sqlStatement'

// 只用于排序补全项。忽略字符串和注释里的伪表名，未完成的语句仍可补全。
const tokenPattern =
  /(?:--(?=\s|$)|#)[^\r\n]*|\/\*[\s\S]*?(?:\*\/|$)|'(?:\\.|''|[^'\\])*(?:'|$)|"(?:\\.|""|[^"\\])*(?:"|$)|`(?:``|[^`])*`|[\p{L}\d_$]+|[^\s]/gu
const clauses =
  /^(?:on|join|inner|outer|left|right|cross|natural|where|from|values|set|limit|order|group|having|union|using|for|force|use|ignore|returning)$/i
const identifier = (s = '') =>
  s.startsWith('`') ? s.slice(1, -1).replaceAll('``', '`') : /^[\p{L}\d_$]+$/u.test(s) ? s : ''

export function referencedTables(
  text: string,
  offset: number,
  database: string,
  tables: string[],
  qualifier?: string,
) {
  if (!tables.length || text.length > 256 * 1024) return []
  let source: string
  try {
    source = sqlStatement(text, offset)
  } catch {
    return []
  }
  const tokens = Array.from(source.matchAll(tokenPattern), (m) => m[0]).filter(
    (t) => !t.startsWith('--') && !t.startsWith('#') && !t.startsWith('/*'),
  )
  const names = new Set<string>()
  const match = qualifier?.toLowerCase()
  const available = new Set(tables)
  for (let i = 0; i < tokens.length; i++) {
    if (!/^(?:join|from|update|into|table)$/i.test(tokens[i])) continue
    let j = i + 1
    let table = identifier(tokens[j++])
    if (tokens[j] === '.') {
      if (table !== database) continue
      table = identifier(tokens[++j])
      j++
    }
    if (!available.has(table)) continue
    if (/^as$/i.test(tokens[j])) j++
    const alias = clauses.test(tokens[j]) ? '' : identifier(tokens[j])
    if (!match || alias.toLowerCase() === match || table.toLowerCase() === match) names.add(table)
    if (names.size === 4) break
  }
  if (match && !names.size && available.has(qualifier!)) names.add(qualifier!)
  return [...names]
}
