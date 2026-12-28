<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, toRaw, watch } from 'vue'
import {
  CellStyleModule,
  ClientSideRowModelModule,
  ColumnApiModule,
  ColumnAutoSizeModule,
  LocaleModule,
  QuickFilterModule,
  RowApiModule,
  TooltipModule,
  createGrid,
  themeQuartz,
  type ColDef,
  type GridApi,
  type ICellRendererParams,
} from 'ag-grid-community'

import {
  checked,
  clearSelection,
  compareValues,
  searchKey,
  selectRows,
  setVisibility,
  type SelectionState,
} from '../stores/selection'

type Row = (string | null)[]

const props = defineProps<{ columns: string[]; rows: Row[]; search: string; selection: SelectionState }>()
const emit = defineEmits<{ filtered: [count: number] }>()
const host = ref<HTMLDivElement>()
let grid: GridApi<Row> | undefined
let searchTimer: ReturnType<typeof setTimeout> | undefined

const theme = themeQuartz.withParams({
  accentColor: '#235cce',
  fontFamily: ['Segoe UI', 'PingFang SC', 'Microsoft YaHei', 'sans-serif'],
  fontSize: 13,
  headerFontSize: 12,
  headerFontWeight: 600,
  headerTextColor: '#40526b',
  headerBackgroundColor: '#f5f7fb',
  headerCellHoverBackgroundColor: '#ebf0f8',
  headerColumnBorder: { color: '#dfe5ef' },
  headerColumnBorderHeight: '100%',
  headerColumnResizeHandleColor: 'transparent',
  headerHeight: 34,
  headerRowBorder: { color: '#dfe5ef' },
  foregroundColor: '#23344e',
  borderColor: '#e2e7ef',
  rowHeight: 32,
  rowBorder: { color: '#ebeff5' },
  columnBorder: { color: '#ebeff5' },
  rowHoverColor: '#eef5ff',
  oddRowBackgroundColor: '#fbfcfe',
  cellHorizontalPadding: 12,
  wrapperBorder: false,
  wrapperBorderRadius: 0,
})

// 估算初始列宽，只查看少量行和有限长度的前缀，不复制整份结果。
function contentWidth(text: string) {
  let width = 0
  for (const c of text.slice(0, 40)) width += c.charCodeAt(0) < 128 ? 8 : 14
  return width
}

let anchor: number | null = null
const selection = props.selection

function ready() {
  return selection.ready && selection.appliedSearch === searchKey(props.search)
}

function syncHeader(box: HTMLInputElement) {
  const count = selection.visibility?.length ?? props.rows.length
  box.checked = count > 0 && selection.visibleSelected === count
  box.indeterminate = selection.visibleSelected > 0 && selection.visibleSelected < count
  box.disabled = !ready() || !count
  box.title = (box.checked ? '取消全选' : '全选') + (selection.visibility ? '筛选结果' : '全部结果')
  box.setAttribute('aria-label', box.title)
}

// 仅更新虚拟视窗内的复选框。新滚入的行由渲染器读取同一个选择状态。
function syncBoxes() {
  const header = host.value?.querySelector<HTMLInputElement>('input.select-all')
  if (header) syncHeader(header)
  host.value?.querySelectorAll<HTMLInputElement>('input.select-row').forEach((box) => {
    box.checked = checked(selection, Number(box.dataset.id))
    box.disabled = !ready()
  })
}
function invert() {
  if (!ready()) return
  selectRows(selection, props.rows.length, 'invert')
  anchor = null
  syncBoxes()
}
function clear() {
  clearSelection(selection)
  anchor = null
  syncBoxes()
}
defineExpose({ invert, clear })

class HeaderCheckbox {
  private box = document.createElement('input')
  init() {
    this.box.type = 'checkbox'
    this.box.className = 'select-all'
    syncHeader(this.box)
    this.box.addEventListener('click', (event) => {
      event.stopPropagation()
      if (!ready()) return
      selectRows(selection, props.rows.length, this.box.checked ? 'check' : 'uncheck')
      anchor = null
      syncBoxes()
    })
  }
  getGui() {
    return this.box
  }
}

function rowCheckbox({ node, api }: ICellRendererParams<Row>) {
  const id = node.sourceRowIndex
  const box = document.createElement('input')
  box.type = 'checkbox'
  box.className = 'select-row'
  box.dataset.id = String(id)
  box.checked = checked(selection, id)
  box.disabled = !ready()
  box.title = '按住 Shift 可连续勾选'
  box.setAttribute('aria-label', '选择第 ' + (id + 1) + ' 行')
  box.addEventListener('click', (event) => {
    event.stopPropagation()
    if (!ready() || node.rowIndex === null) return
    const pos = node.rowIndex
    let ids = [id]
    if (event.shiftKey && anchor !== null) {
      const start = Math.min(pos, anchor),
        end = Math.max(pos, anchor)
      ids = []
      for (let i = start; i <= end; i++) {
        const row = api.getDisplayedRowAtIndex(i)
        if (row) ids.push(row.sourceRowIndex)
      }
    } else anchor = pos
    selectRows(selection, props.rows.length, box.checked ? 'check' : 'uncheck', ids)
    syncBoxes()
  })
  return box
}

function modelUpdated(api: GridApi<Row>) {
  if (api.isDestroyed()) return
  anchor = null
  const search = api.getGridOption('quickFilterText')?.trim() ?? ''
  selection.sort = api
    .getColumnState()
    .filter((c) => c.sort === 'asc' || c.sort === 'desc')
    .sort((a, b) => (a.sortIndex ?? 0) - (b.sortIndex ?? 0))
    .map((c) => ({ column: Number(c.colId), direction: c.sort as 'asc' | 'desc' }))
  const count = api.getDisplayedRowCount()
  let visible: Int32Array | null = null
  if (search || selection.sort.length) {
    visible = new Int32Array(count)
    for (let i = 0; i < count; i++) visible[i] = api.getDisplayedRowAtIndex(i)!.sourceRowIndex
  }
  setVisibility(selection, search ? visible : null)
  selection.sortedRows = count === props.rows.length && selection.sort.length ? visible : null
  selection.appliedSearch = search
  selection.ready = true
  emit('filtered', count)
  syncBoxes()
}

function definitions(): ColDef<Row>[] {
  const rows = toRaw(props.rows)
  const boxes: ColDef<Row> = {
    colId: 'selection',
    headerComponent: HeaderCheckbox,
    width: 40,
    pinned: 'left',
    lockPosition: 'left',
    cellClass: 'check-cell',
    headerClass: 'check-header',
    sortable: false,
    resizable: false,
    suppressNavigable: true,
    getQuickFilterText: () => '',
    valueGetter: ({ node }) => node?.sourceRowIndex,
    cellRenderer: rowCheckbox,
    suppressKeyboardEvent: ({ event }) => event.code === 'Space',
    suppressHeaderKeyboardEvent: ({ event }) => event.code === 'Space',
  }
  const ordinal: ColDef<Row> = {
    colId: 'ordinal',
    headerName: '#',
    width: Math.max(50, Math.min(84, String(rows.length).length * 8 + 23)),
    pinned: 'left',
    lockPosition: 'left',
    cellClass: 'row-number',
    headerClass: 'row-number-header',
    sortable: false,
    resizable: false,
    suppressNavigable: true,
    getQuickFilterText: () => '',
    headerTooltip: '结果中的原始行号',
    valueGetter: ({ node }) => (node?.sourceRowIndex ?? 0) + 1,
  }
  // 按位置读取，避免同名列、带点号的别名互相覆盖。长 ID 始终是文本。
  const columns = props.columns.map((name, index): ColDef<Row> => {
    let width = contentWidth(name) + 48
    for (let i = 0; i < Math.min(rows.length, 32); i++) {
      width = Math.max(width, contentWidth(rows[i][index] ?? '') + 34)
    }
    const sortIndex = selection.sort.findIndex((s) => s.column === index)
    const minimum = Math.max(105, Math.min(width, 295))
    return {
      colId: String(index),
      headerName: name || '（空列名）',
      headerTooltip: name,
      minWidth: minimum,
      initialFlex: minimum,
      resizable: true,
      valueGetter: ({ data }) => data?.[index] ?? null,
      valueFormatter: ({ value }) => value ?? 'NULL',
      tooltipValueGetter: ({ value }) => value ?? 'NULL',
      getQuickFilterText: ({ value }) => value ?? 'NULL',
      cellClassRules: { 'is-null': ({ value }) => value === null },
      sortable: true,
      initialSort: selection.sort[sortIndex]?.direction,
      initialSortIndex: sortIndex < 0 ? undefined : sortIndex,
      comparator: compareValues,
    }
  })
  return [boxes, ordinal, ...columns]
}

// 保留浏览器的文本选择行为；没有选中文本时，只复制焦点单元格。
function copyCell(event: ClipboardEvent) {
  if (!grid || !event.clipboardData || window.getSelection()?.toString()) return
  const cell = grid.getFocusedCell()
  if (!cell || !/^\d+$/.test(cell.column.getColId())) return
  const data = grid.getDisplayedRowAtIndex(cell.rowIndex)?.data
  if (!data) return
  event.clipboardData.setData('text/plain', data[Number(cell.column.getColId())] ?? 'NULL')
  event.preventDefault()
}

onMounted(() => {
  grid = createGrid<Row>(
    host.value!,
    {
      theme,
      columnDefs: definitions(),
      rowData: toRaw(props.rows),
      quickFilterText: searchKey(props.search),
      defaultColDef: { cellDataType: false, suppressHeaderMenuButton: true },
      enableCellTextSelection: true,
      ensureDomOrder: true,
      enableBrowserTooltips: true,
      suppressDragLeaveHidesColumns: true,
      animateRows: false,
      localeText: { noRowsToShow: '没有匹配的记录', loadingOoo: '正在加载…' },
      onModelUpdated: ({ api }) => modelUpdated(api),
    },
    {
      modules: [
        ClientSideRowModelModule,
        ColumnApiModule,
        RowApiModule,
        CellStyleModule,
        QuickFilterModule,
        ColumnAutoSizeModule,
        TooltipModule,
        LocaleModule,
      ],
    },
  )
})

watch([() => props.rows, () => props.columns], () => {
  clearTimeout(searchTimer)
  grid?.updateGridOptions({
    columnDefs: definitions(),
    rowData: toRaw(props.rows),
    quickFilterText: searchKey(props.search),
  })
})

watch(
  () => props.search,
  () => {
    clearTimeout(searchTimer)
    syncBoxes()
    const text = searchKey(props.search)
    if (text !== grid?.getGridOption('quickFilterText')) {
      searchTimer = setTimeout(() => grid?.setGridOption('quickFilterText', text), 120)
    }
  },
)

onBeforeUnmount(() => {
  clearTimeout(searchTimer)
  selection.ready = false
  selection.visibility = null
  selection.sortedRows = null
  grid?.destroy()
  grid = undefined
})
</script>

<template>
  <div ref="host" class="query-grid" aria-label="查询结果" @copy="copyCell"></div>
</template>

<style scoped>
.query-grid {
  min-width: 0;
  min-height: 0;
  width: 100%;
  height: 100%;
  font-variant-numeric: tabular-nums;
}
.query-grid :deep(.check-cell),
.query-grid :deep(.check-header .ag-header-cell-comp-wrapper) {
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 0;
}
.query-grid :deep(input[type='checkbox']) {
  display: block;
  width: 15px;
  height: 15px;
  accent-color: #235cce;
  cursor: pointer;
  margin: 0;
}
.query-grid :deep(input[type='checkbox']:disabled) {
  cursor: wait;
}
.query-grid :deep(.ag-row:has(.select-row:checked) .row-number) {
  background: #edf4ff;
  color: #2056b1;
}
.query-grid :deep(.row-number-header .ag-header-cell-label) {
  justify-content: center;
}
.query-grid :deep(.row-number) {
  font-size: 12px;
  text-align: right;
  color: #8794a9;
  background: #f8fafd;
}
.query-grid :deep(.is-null) {
  color: #8696af;
  font-size: 12px;
  font-style: italic;
}
.query-grid :deep(.ag-cell-focus:not(.row-number)) {
  background: #eef5ff;
}
</style>
