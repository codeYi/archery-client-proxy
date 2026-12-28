export interface TableField {
  name: string
  type: string
  nullable: boolean
  primary: boolean
  generated: boolean
  auto: boolean
  defaultValue?: string
  comment: string
}

export interface TableIndex {
  name: string
  kind: string
  columns: string
  method?: string
  comment: string
}

// 按 SHOW CREATE TABLE 的最外层逗号分行，保留类型、表达式及引号内的空格和逗号。
function definitions(ddl: string): string[][] | null {
  const rows: string[][] = []
  let tokens: string[] = []
  let token = ''
  let quote = ''
  let depth = 0
  const push = () => {
    if (token) tokens.push(token)
    token = ''
  }
  for (let i = 0; i < ddl.length; i++) {
    const c = ddl[i]
    if (quote) {
      token += c
      if ((c === '\\' && quote !== '`') || (c === quote && ddl[i + 1] === quote)) {
        token += ddl[++i] ?? ''
      } else if (c === quote) {
        quote = ''
      }
    } else if (c === '`' || c === "'" || c === '"') {
      quote = c
      token += c
    } else if (ddl.startsWith('/*', i)) {
      const end = ddl.indexOf('*/', i + 2)
      if (end === -1) return null
      i = end + 1
    } else if (c === '(') {
      if (++depth === 1) token = ''
      else token += c
    } else if (depth === 1 && (c === ',' || c === ')')) {
      push()
      if (!tokens.length) return null
      rows.push(tokens)
      if (c === ')') return rows
      tokens = []
    } else if (depth === 1 && /\s/.test(c)) {
      push()
    } else if (depth > 0) {
      if (c === ')') depth--
      token += c
    }
  }
  return null
}

function unquote(token = '') {
  const quote = token[0]
  if (!quote || !['`', "'", '"'].includes(quote) || token.at(-1) !== quote) return token
  const value = token.slice(1, -1).replaceAll(quote + quote, quote)
  return quote === '`' ? value : value.replace(/\\(['"\\])/g, '$1')
}

const modifiers = new Set([
  'NOT',
  'NULL',
  'DEFAULT',
  'AUTO_INCREMENT',
  'COMMENT',
  'ON',
  'CHARACTER',
  'COLLATE',
  'GENERATED',
  'AS',
  'PRIMARY',
  'UNIQUE',
  'CHECK',
  'INVISIBLE',
  'VISIBLE',
  'COLUMN_FORMAT',
  'STORAGE',
  'REFERENCES',
  'SRID',
])
const kinds: Record<string, string> = {
  PRIMARY: '主键',
  UNIQUE: '唯一索引',
  FULLTEXT: '全文索引',
  SPATIAL: '空间索引',
  INDEX: '普通索引',
  KEY: '普通索引',
}

// 仅解析服务端返回的定义，不执行 DDL。无法可靠识别时由视图展示原文。
export function tableDefinition(ddl: string) {
  if (!/^\s*CREATE\s+(?:TEMPORARY\s+)?TABLE\s+/i.test(ddl)) return null
  const rows = definitions(ddl)
  if (!rows) return null
  const fields: TableField[] = []
  const indexes: TableIndex[] = []
  const primary = new Set<string>()
  for (const tokens of rows) {
    if (tokens.length < 2) return null
    const words = tokens.map((t) => t.toUpperCase())
    const first = words[0]
    const after = (key: string) => {
      const i = words.indexOf(key)
      return i < 0 ? undefined : tokens[i + 1]
    }
    const comment = unquote(after('COMMENT'))
    if (['CONSTRAINT', 'CHECK', 'FOREIGN'].includes(first)) continue
    if (Object.hasOwn(kinds, first)) {
      const group = tokens.find((t) => t.startsWith('('))
      if (!group?.endsWith(')')) return null
      const name =
        first === 'PRIMARY' ? 'PRIMARY' : unquote(tokens[['KEY', 'INDEX'].includes(words[1]) ? 2 : 1])
      if (first === 'PRIMARY') {
        const parts = definitions(group)
        if (!parts) return null
        for (const item of parts) primary.add(unquote(item[0].replace(/\(\d+\)$/, '')))
      }
      indexes.push({
        name,
        kind: kinds[first],
        columns: group.slice(1, -1),
        method: after('USING'),
        comment,
      })
      continue
    }
    const stop = words.findIndex((word, index) => index > 1 && modifiers.has(word))
    const name = unquote(tokens[0])
    if (words.includes('PRIMARY')) {
      primary.add(name)
      indexes.push({ name: 'PRIMARY', kind: kinds.PRIMARY, columns: tokens[0], comment: '' })
    }
    fields.push({
      name,
      type: tokens.slice(1, stop < 0 ? undefined : stop).join(' '),
      nullable: after('NOT')?.toUpperCase() !== 'NULL',
      primary: false,
      generated: words.includes('GENERATED') || words.includes('AS'),
      auto: words.includes('AUTO_INCREMENT'),
      defaultValue: after('DEFAULT'),
      comment,
    })
  }
  for (const field of fields) {
    if (primary.has(field.name)) {
      field.primary = true
      field.nullable = false
    }
  }
  // 不能把只识别了一部分的联合主键当作完整的定位条件。
  if (fields.filter((field) => field.primary).length !== primary.size) return null
  return fields.length ? { fields, indexes } : null
}
