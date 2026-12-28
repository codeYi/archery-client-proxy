import { shallowReactive } from 'vue'

type Sort = { column: number; direction: 'asc' | 'desc' }
type Row = (string | null)[]
type Scope = 'all' | 'filtered' | 'selected'

export type ExportView = {
  total: number
  filtered: number
  selected: number
  hidden: number
  hasFilter: boolean
  hasSort: boolean
  indices: (scope: Scope, sorted: boolean) => number[] | null
}

// 所有行号都是服务端响应中的原始下标。全选后只记录未选行，避免给每个单元格建响应式对象。
export type SelectionState = {
  all: boolean
  exceptions: Set<number>
  selected: number
  visibleSelected: number
  visibility: Int32Array | null
  sortedRows: Int32Array | null
  sort: Sort[]
  appliedSearch: string
  ready: boolean
}
export function createSelection(): SelectionState {
  return shallowReactive<SelectionState>({
    all: false,
    exceptions: new Set(),
    selected: 0,
    visibleSelected: 0,
    visibility: null,
    sortedRows: null,
    sort: [],
    appliedSearch: '',
    ready: false,
  })
}

export function checked(s: SelectionState, id: number) {
  return s.all !== s.exceptions.has(id)
}

// AG Grid 会把快速筛选词转为大写，单独变更大小写不会再次触发 modelUpdated。
export function searchKey(value: string) {
  return value.trim().toUpperCase()
}

// 新筛选保留此前的选择。没有筛选时无需维护第二个完整的行号数组。
export function setVisibility(s: SelectionState, ids: Int32Array | null) {
  s.visibility = ids
  if (!ids) s.visibleSelected = s.selected
  else {
    let hits = 0
    if (s.exceptions.size) for (const id of ids) if (s.exceptions.has(id)) hits++
    s.visibleSelected = s.all ? ids.length - hits : hits
  }
}

export function clearSelection(s: SelectionState) {
  s.all = false
  s.exceptions.clear()
  s.selected = s.visibleSelected = 0
}

// ids 为当前可见行的子集，可用于单行、连续范围和筛选后的批量操作。
export function selectRows(
  s: SelectionState,
  total: number,
  action: 'check' | 'uncheck' | 'invert',
  ids: number[] | Int32Array | null = s.visibility,
) {
  if (ids === null || ids.length === total) {
    if (action === 'invert') s.all = !s.all
    else {
      s.exceptions.clear()
      s.all = action === 'check'
    }
    s.selected = s.visibleSelected = s.all ? total - s.exceptions.size : s.exceptions.size
    return
  }
  const changes = s.exceptions,
    all = s.all
  let delta = 0
  for (const id of ids) {
    const was = all !== changes.has(id)
    const next = action === 'invert' ? !was : action === 'check'
    if (was === next) continue
    if (next === all) changes.delete(id)
    else changes.add(id)
    delta += next ? 1 : -1
  }
  s.selected += delta
  s.visibleSelected += delta
  if (s.selected === 0 || s.selected === total) {
    s.all = s.selected === total
    changes.clear()
  }
}

const collator = new Intl.Collator('zh-CN', { numeric: true })
export function compareValues(a: string | null, b: string | null) {
  return a === b ? 0 : a == null ? -1 : b == null ? 1 : collator.compare(a, b)
}

// 冻结打开对话框时的筛选、排序和勾选范围，只在实际提交时生成需要的下标。
// AG Grid 只对命中筛选条件的行排序，导出全部或隐藏选中行时复用同一比较器。
export function exportView(s: SelectionState, rows: Row[]): ExportView {
  const { selected, visibleSelected, visibility, sortedRows, all } = s
  const changes = new Set(s.exceptions)
  const sort = s.sort.slice()
  const total = rows.length
  return {
    total,
    selected,
    hidden: selected - visibleSelected,
    hasFilter: visibility !== null,
    filtered: visibility?.length ?? total,
    hasSort: sort.length > 0,
    indices(scope, sorted) {
      const ordered = sorted && sort.length > 0
      if (scope === 'all' && !ordered) return null
      let ids: number[]
      if (scope === 'filtered') {
        if (!visibility) return []
        ids = Array.from(visibility)
        // 下标由网格的最终显示顺序产生，不重复排序。
        return !ordered && sort.length ? ids.sort((a, b) => a - b) : ids
      }
      // 网格已有完整排序，或所有勾选行均在筛选结果内时，直接取显示顺序。
      if (ordered) {
        const order =
          sortedRows ?? (scope === 'selected' && selected === visibleSelected ? visibility : null)
        if (order) {
          if (scope === 'all') return Array.from(order)
          ids = []
          for (const id of order) if (all !== changes.has(id)) ids.push(id)
          return ids
        }
      }
      if (scope === 'selected' && !all) {
        ids = Array.from(changes)
        if (!ordered) return ids.sort((a, b) => a - b)
      } else {
        ids = []
        for (let id = 0; id < total; id++) if (scope === 'all' || !changes.has(id)) ids.push(id)
      }
      if (ordered)
        ids.sort((a, b) => {
          for (const { column, direction } of sort) {
            const cmp = compareValues(rows[a][column], rows[b][column])
            if (cmp) return direction === 'asc' ? cmp : -cmp
          }
          return a - b
        })
      return ids
    },
  }
}
