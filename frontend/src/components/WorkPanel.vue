<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  ArrowLeft,
  Bell,
  Check,
  ChevronLeft,
  ChevronRight,
  CircleCheck,
  ClipboardList,
  Inbox,
  LoaderCircle,
  Play,
  RotateCw,
  Search,
  ShieldAlert,
  X,
} from '@lucide/vue'
import {
  api,
  message,
  type SQLAudit,
  type WorkAction,
  type WorkBatchActionItem,
  type WorkBatchEntry,
  type WorkDetail,
  type WorkItem,
  type WorkKind,
  type WorkPage,
} from '../bridge'
import { useWorkReviewGate } from '../stores/sqlDeploy'
import { summarizeBatchResult, type BatchReviewAction } from '../stores/workBatch'
import { mergeCandidateUsers, useWorkFilters } from '../stores/workFilters'
import SqlAuditCard from './SqlAuditCard.vue'
import WorkBatchReview from './WorkBatchReview.vue'
import WorkFilterBar from './WorkFilterBar.vue'

const props = defineProps<{
  start: WorkKind
  counts: { sql: number; access: number }
  demo: boolean
  submitted: string
}>()
const emit = defineEmits<{ close: []; refresh: []; newChange: [] }>()
const sections: { kind: WorkKind; label: string }[] = [
  { kind: 'sql', label: 'SQL 待审' },
  { kind: 'access', label: '权限待审' },
  { kind: 'changes', label: '上线工单' },
]
const kind = ref(props.start),
  page = ref(0),
  list = ref<WorkPage>(),
  rawTotal = ref(0),
  scannedCount = ref(0),
  truncatedScan = ref(false),
  rowPageMap = ref<Record<string, number>>({}),
  detailSourcePage = ref(0),
  detail = ref<WorkDetail>(),
  fallbackAudit = ref<SQLAudit>()
const loading = ref(false),
  busy = ref(false),
  error = ref(''),
  notice = ref(props.submitted ? '已提交 SQL 上线工单 #' + props.submitted : '')
const keyword = ref(''),
  statusFilter = ref('all')
const action = ref<WorkAction>(),
  remark = ref('')
const selectedRows = ref<Record<string, { item: WorkItem; sourcePage: number }>>({}),
  batchAction = ref<BatchReviewAction>(),
  batchEntries = ref<WorkBatchEntry[]>([]),
  batchInspecting = ref(false)
const maxBatchSelect = 50
const labels = { approve: '通过', reject: '驳回', execute: '执行上线' }
let version = 0

const {
  confirmedRisks,
  effectiveAudit,
  syntaxValid,
  requiredRisks,
  allRisksConfirmed,
  canApprove,
  canExecuteWork,
  toggleRisk,
  toggleAllRisks,
  resetGate,
} = useWorkReviewGate(kind, detail, fallbackAudit)

const workFilters = useWorkFilters()
const currentSectionLabel = computed(
  () => sections.find((s) => s.kind === kind.value)?.label ?? '工单',
)
const currentTabFilters = computed(() => workFilters.tabs.value[kind.value])
const currentPreset = computed(() => workFilters.activePreset(kind.value))
const currentCandidates = computed(() => {
  const tab = currentTabFilters.value
  const presetUsers = tab.presets.flatMap((p) => p.users)
  const rowOwners = (list.value?.rows ?? []).map((r) => r.owner)
  return mergeCandidateUsers(workFilters.scannedUsers.value[kind.value], rowOwners, presetUsers)
})

const filteredRows = computed(() => {
  const rows = list.value?.rows ?? []
  const term = keyword.value.trim().toLowerCase()
  return rows.filter((r) => {
    if (statusFilter.value !== 'all' && r.status !== statusFilter.value) return false
    if (!term) return true
    return [r.key, r.title, r.owner, r.group, r.instance, r.database, r.sqlType]
      .filter(Boolean)
      .some((v) => v!.toLowerCase().includes(term))
  })
})

const canBatchReview = computed(() => kind.value === 'sql' || kind.value === 'access')
const selectedKeys = computed(() => Object.keys(selectedRows.value))
const selectedCount = computed(() => selectedKeys.value.length)
const selectedFallbackItems = computed(() => {
  const out: Record<string, WorkItem> = {}
  for (const [k, v] of Object.entries(selectedRows.value)) {
    out[k] = v.item
  }
  return out
})
const allVisibleSelected = computed(
  () =>
    filteredRows.value.length > 0 &&
    filteredRows.value.every((row) => Boolean(selectedRows.value[row.key])),
)

function isSelected(key: string): boolean {
  return Boolean(selectedRows.value[key])
}

function clearSelection() {
  selectedRows.value = {}
}

function toggleSelectRow(row: WorkItem) {
  if (!canBatchReview.value || busy.value) return
  const next = { ...selectedRows.value }
  if (next[row.key]) {
    delete next[row.key]
    selectedRows.value = next
    return
  }
  if (Object.keys(next).length >= maxBatchSelect) {
    error.value = `单次批量审核最多选择 ${maxBatchSelect} 条工单`
    return
  }
  error.value = ''
  next[row.key] = {
    item: row,
    sourcePage: rowPageMap.value[row.key] ?? page.value,
  }
  selectedRows.value = next
}

function toggleSelectVisible() {
  if (!canBatchReview.value || busy.value || !filteredRows.value.length) return
  const next = { ...selectedRows.value }
  if (allVisibleSelected.value) {
    for (const row of filteredRows.value) {
      delete next[row.key]
    }
    selectedRows.value = next
    return
  }
  let count = Object.keys(next).length
  for (const row of filteredRows.value) {
    if (next[row.key]) continue
    if (count >= maxBatchSelect) {
      error.value = `单次批量审核最多选择 ${maxBatchSelect} 条工单，已勾选前 ${maxBatchSelect} 条`
      break
    }
    next[row.key] = {
      item: row,
      sourcePage: rowPageMap.value[row.key] ?? page.value,
    }
    count++
  }
  selectedRows.value = next
}

async function startBatch(nextOp: BatchReviewAction) {
  if (!canBatchReview.value || !selectedCount.value || loading.value || busy.value) return
  const seq = ++version
  batchAction.value = nextOp
  batchEntries.value = []
  batchInspecting.value = true
  error.value = ''
  notice.value = ''
  const targets = Object.entries(selectedRows.value).map(([key, entry]) => ({
    key,
    sourcePage: rowPageMap.value[key] ?? entry.sourcePage,
  }))
  try {
    const client = api()
    let entries: WorkBatchEntry[]
    if (typeof client.InspectWorkBatch === 'function') {
      entries = await client.InspectWorkBatch(kind.value, targets)
    } else {
      entries = await Promise.all(
        targets.map(async (t) => {
          try {
            const d = await client.WorkDetail(kind.value, t.sourcePage, t.key)
            return { key: t.key, sourcePage: t.sourcePage, detail: d }
          } catch (e) {
            return {
              key: t.key,
              sourcePage: t.sourcePage,
              detail: {} as WorkDetail,
              error: message(e),
            }
          }
        }),
      )
    }
    if (seq !== version) return
    batchEntries.value = entries
  } catch (e) {
    if (seq === version) {
      batchAction.value = undefined
      error.value = message(e)
    }
  } finally {
    if (seq === version) batchInspecting.value = false
  }
}

function cancelBatch() {
  if (busy.value) return
  version++
  batchAction.value = undefined
  batchEntries.value = []
  batchInspecting.value = false
}

async function submitBatch(items: WorkBatchActionItem[], batchRemark: string) {
  const op = batchAction.value
  if (!op || !items.length || busy.value || (op === 'reject' && !batchRemark.trim())) return
  busy.value = true
  error.value = ''
  notice.value = ''
  let succeededKeys: string[] = []
  let nextNotice = ''
  let nextError = ''
  try {
    const result = await api().BatchActOnWork(kind.value, items, op, batchRemark, true)
    succeededKeys = result.outcomes.filter((o) => o.success).map((o) => o.key)
    const summary = summarizeBatchResult(op, result)
    nextNotice = summary.notice
    nextError = summary.error
  } catch (e) {
    nextError = message(e) + '。请刷新列表核对各工单最新状态。'
  } finally {
    busy.value = false
    batchAction.value = undefined
    batchEntries.value = []
    batchInspecting.value = false
    if (succeededKeys.length) {
      const next = { ...selectedRows.value }
      for (const k of succeededKeys) delete next[k]
      selectedRows.value = next
    }
    emit('refresh')
  }
  await load(kind.value, page.value)
  if (nextNotice) notice.value = nextNotice
  if (nextError) error.value = nextError
}

async function load(target = kind.value, index = 0) {
  if (busy.value) return
  const seq = ++version
  kind.value = target
  page.value = index
  list.value = undefined
  detail.value = undefined
  batchAction.value = undefined
  batchEntries.value = []
  batchInspecting.value = false
  fallbackAudit.value = undefined
  resetGate()
  action.value = undefined
  loading.value = true
  error.value = ''
  try {
    const client = api()
    const preset = workFilters.activePreset(target)
    if (preset && preset.users.length && typeof client.FilteredWorkPage === 'function') {
      const res = await client.FilteredWorkPage(target, index, preset.users)
      if (seq !== version) return
      if (!res.rows.length && index > 0) return load(target, index - 1)
      const pages: Record<string, number> = {}
      res.rows.forEach((row, i) => {
        pages[row.key] = res.sourcePages?.[i] ?? index
      })
      rowPageMap.value = pages
      rawTotal.value = res.rawTotal
      scannedCount.value = res.scanned
      truncatedScan.value = res.truncated
      workFilters.recordScannedUsers(target, res.users)
      list.value = { total: res.total, rows: res.rows }
    } else {
      const result = await client.WorkPage(target, index, false)
      if (seq !== version) return
      if (!result.rows.length && index > 0) return load(target, index - 1)
      const pages: Record<string, number> = {}
      for (const row of result.rows) {
        pages[row.key] = index
      }
      rowPageMap.value = pages
      rawTotal.value = result.total
      scannedCount.value = result.rows.length
      truncatedScan.value = false
      list.value = result
    }
  } catch (e) {
    if (seq === version) error.value = message(e)
  } finally {
    if (seq === version) loading.value = false
  }
}

async function show(key: string) {
  if (loading.value || busy.value) return
  const seq = ++version
  loading.value = true
  error.value = ''
  notice.value = ''
  remark.value = ''
  confirmedRisks.value = []
  fallbackAudit.value = undefined
  try {
    const client = api()
    const srcPage = rowPageMap.value[key] ?? page.value
    detailSourcePage.value = srcPage
    const result = await client.WorkDetail(kind.value, srcPage, key)
    if (seq !== version) return
    if (kind.value !== 'access' && !result.audit && client.InspectChangeSQL) {
      fallbackAudit.value = await client.InspectChangeSQL(
        result.sql,
        result.database,
        result.instance,
        result.backup === '否',
      )
      if (seq !== version) return
    }
    detail.value = result
  } catch (e) {
    if (seq === version) error.value = message(e)
  } finally {
    if (seq === version) loading.value = false
  }
}

function selectKind(target: WorkKind) {
  notice.value = ''
  if (target === 'changes' || kind.value === 'changes') keyword.value = ''
  statusFilter.value = 'all'
  clearSelection()
  load(target)
}

function refresh() {
  emit('refresh')
  notice.value = ''
  load(kind.value, page.value)
}

async function onSelectPreset(presetId: string) {
  if (busy.value) return
  keyword.value = ''
  clearSelection()
  await workFilters.selectPreset(kind.value, presetId)
  await load(kind.value, 0)
}

async function onSavePreset(
  draft: { id?: string; name: string; users: string[] },
  done: (res: { ok: boolean; error?: string }) => void,
) {
  const res = await workFilters.savePreset(kind.value, draft, true)
  done(res)
  if (res.ok) {
    keyword.value = ''
    clearSelection()
    await load(kind.value, 0)
  }
}

async function onRemovePreset(id: string, done: (ok: boolean) => void) {
  const { ok, wasActive } = await workFilters.deletePreset(kind.value, id)
  done(ok)
  if (ok && wasActive) {
    clearSelection()
    await load(kind.value, 0)
  }
}

function back() {
  if (busy.value) return
  if (batchAction.value) {
    cancelBatch()
  } else if (action.value) action.value = undefined
  else if (detail.value) {
    detail.value = undefined
    fallbackAudit.value = undefined
    confirmedRisks.value = []
    error.value = ''
  } else emit('close')
}

function beginAction(next: WorkAction) {
  if (next === 'approve' && !canApprove.value) return
  if (next === 'execute' && !canExecuteWork.value) return
  if (next === 'reject' && !remark.value.trim()) return
  action.value = next
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') back()
}

async function submit() {
  const op = action.value,
    shown = detail.value
  if (!op || !shown || busy.value || (op === 'reject' && !remark.value.trim())) return
  if (op === 'approve' && !canApprove.value) return
  if (op === 'execute' && !canExecuteWork.value) return
  busy.value = true
  error.value = ''
  try {
    const payload: WorkDetail =
      kind.value === 'sql' && op === 'approve'
        ? { ...shown, confirmedRisks: [...confirmedRisks.value] }
        : shown
    await api().ActOnWork(kind.value, detailSourcePage.value, payload, op, remark.value.trim(), true)
    notice.value =
      '工单 #' +
      shown.id +
      ' ' +
      (op === 'execute'
        ? props.demo
          ? '已模拟执行完成'
          : '已提交执行，请刷新查看最终结果'
        : op === 'approve'
          ? '已通过当前强门禁审批节点'
          : '已驳回')
  } catch (e) {
    // 可能已经到达服务端，要求重新读取状态后才能再次操作。
    error.value = message(e) + '。请刷新列表核对状态。'
  } finally {
    busy.value = false
    action.value = undefined
    detail.value = undefined
    fallbackAudit.value = undefined
    confirmedRisks.value = []
    emit('refresh')
  }
  if (!error.value) await load(kind.value, page.value)
  else list.value = undefined
}

async function bootstrap() {
  await workFilters.init()
  await load(kind.value, 0)
}

onMounted(() => {
  void bootstrap()
  window.addEventListener('keydown', onKey)
})
onBeforeUnmount(() => {
  version++
  window.removeEventListener('keydown', onKey)
})
</script>

<template>
  <div class="overlay work-overlay" @click.self="!busy && emit('close')">
    <section class="modal work-panel" role="dialog" aria-label="审批与 SQL 上线" aria-modal="true">
      <header>
        <span class="row"><Bell />审批与 SQL 上线<span v-if="demo" class="badge">离线演示</span></span>
        <button class="icon" title="关闭" :disabled="busy" @click="emit('close')"><X /></button>
      </header>
      <WorkBatchReview
        v-if="batchAction"
        :kind="kind"
        :action="batchAction"
        :entries="batchEntries"
        :inspecting="batchInspecting"
        :busy="busy"
        :demo="demo"
        :fallback-items="selectedFallbackItems"
        @cancel="cancelBatch"
        @submit="submitBatch"
      />
      <template v-else-if="!detail">
        <div class="strip">
          <button
            v-for="s in sections"
            :key="s.kind"
            :class="{ on: kind === s.kind }"
            :disabled="workFilters.saving.value"
            @click="selectKind(s.kind)"
          >
            {{ s.label
            }}<span v-if="s.kind !== 'changes'" class="num">{{
              s.kind === kind && list ? rawTotal : counts[s.kind]
            }}</span>
          </button>
          <div class="grow"></div>
          <button title="刷新" aria-label="刷新" :disabled="loading" @click="refresh">
            <RotateCw :class="{ spin: loading }" />
          </button>
        </div>
        <WorkFilterBar
          :kind="kind"
          :kind-label="currentSectionLabel"
          :tab-filters="currentTabFilters"
          :candidates="currentCandidates"
          :loading-users="workFilters.loadingUsers.value"
          :saving="workFilters.saving.value"
          :demo="demo"
          :disabled="busy || !workFilters.ready.value"
          :error="workFilters.filterError.value"
          @select="onSelectPreset"
          @save="onSavePreset"
          @remove="onRemovePreset"
          @open-editor="workFilters.refreshCandidates(kind)"
        />
        <div class="body grow">
          <div v-if="notice" class="success row" role="status">
            <CircleCheck /><span class="grow">{{ notice }}</span>
            <button
              v-if="submitted && currentPreset && list && !list.rows.some((r) => r.key === submitted)"
              type="button"
              class="textbtn"
              @click="onSelectPreset('')"
            >
              切换全部查看
            </button>
          </div>
          <div v-if="error" class="error">
            {{ error }} <button class="textbtn" @click="refresh">刷新</button>
          </div>
          <div v-if="loading" class="center"><LoaderCircle class="spin" />正在读取工单</div>
          <template v-else-if="list">
            <div class="row muted intro">
              <template v-if="currentPreset">
                快捷条件「{{ currentPreset.name }}」 · {{ list.total }} / {{ rawTotal }} 条<span
                  v-if="truncatedScan"
                  >（扫描最近 {{ scannedCount }} 条）</span
                >
              </template>
              <template v-else>
                {{ kind === 'changes' ? '当前账号可见的 SQL 上线工单' : '等待我审批' }} · {{ list.total }} 条
              </template>
              <div class="grow"></div>
              <button v-if="kind !== 'access'" class="textbtn" @click="emit('newChange')">
                + 提交 SQL 上线
              </button>
            </div>
            <div v-if="list.rows.length" class="filter-bar row">
              <div class="control-search grow">
                <Search />
                <input
                  v-model="keyword"
                  placeholder="搜索本页标题、发起人、实例、库名或编号"
                  aria-label="搜索本页工单"
                />
                <button v-if="keyword" class="icon" title="清空" @click="keyword = ''"><X /></button>
              </div>
              <select
                v-if="kind === 'changes'"
                v-model="statusFilter"
                class="field status-select"
                aria-label="按工单状态筛选"
              >
                <option value="all">全部状态</option>
                <option value="待审批">待审批</option>
                <option value="待执行">待执行</option>
                <option value="执行中">执行中</option>
                <option value="执行完成">执行完成</option>
                <option value="已终止">已终止</option>
                <option value="执行异常">执行异常</option>
              </select>
            </div>
            <div
              v-if="canBatchReview && (filteredRows.length || selectedCount)"
              class="batch-toolbar row"
              :class="{ active: selectedCount > 0 }"
            >
              <label v-if="filteredRows.length" class="batch-select-all row">
                <input
                  type="checkbox"
                  :checked="allVisibleSelected"
                  @change="toggleSelectVisible"
                />
                <span>全选本页（{{ filteredRows.length }}）</span>
              </label>
              <template v-if="selectedCount">
                <span class="selected-badge">已选 {{ selectedCount }} 条</span>
                <button type="button" class="textbtn batch-clear" @click="clearSelection">
                  清空
                </button>
                <span class="grow"></span>
                <button
                  type="button"
                  class="ghost reject batch-act-btn"
                  @click="startBatch('reject')"
                >
                  <X />批量驳回
                </button>
                <button
                  type="button"
                  class="primary batch-act-btn"
                  @click="startBatch('approve')"
                >
                  <Check />批量通过
                </button>
              </template>
              <span v-else class="muted batch-tip">勾选工单可批量通过或驳回</span>
            </div>
            <div class="empty" v-if="!filteredRows.length">
              <Inbox />
              <span>{{
                list.rows.length
                  ? '当前页没有匹配筛选条件的工单'
                  : currentPreset
                    ? `条件「${currentPreset.name}」下暂无${kind === 'changes' ? '工单记录' : '待审批工单'}`
                    : kind === 'changes'
                      ? '暂无 SQL 上线记录'
                      : '当前没有待审批的工单'
              }}</span>
              <button
                v-if="!list.rows.length && currentPreset"
                type="button"
                class="ghost"
                @click="onSelectPreset('')"
              >
                查看全部工单
              </button>
            </div>
            <div
              v-for="row in filteredRows"
              :key="row.key"
              class="record-wrap"
              :class="{
                selected: canBatchReview && isSelected(row.key),
                highlight: kind === 'changes' && row.key === submitted,
              }"
            >
              <label
                v-if="canBatchReview"
                class="record-check"
                :title="isSelected(row.key) ? '取消勾选' : '勾选加入批量审核'"
              >
                <input
                  type="checkbox"
                  :checked="isSelected(row.key)"
                  :aria-label="'选择工单 ' + row.title"
                  @change="toggleSelectRow(row)"
                />
              </label>
              <button type="button" class="record grow" @click="show(row.key)">
                <span class="record-icon"><ClipboardList /></span>
                <span class="grow record-main">
                  <span class="row record-title-row">
                    <span v-if="row.sqlType" class="type-pill" :class="row.sqlType.toLowerCase()">
                      {{ row.sqlType }}
                    </span>
                    <b class="truncate" :title="row.title">{{ row.title }}</b>
                  </span>
                  <span class="muted truncate">
                    {{ kind === 'changes' ? '#' + row.key + ' · ' : '' }}{{ row.owner }} · {{ row.group }}
                    <template v-if="row.instance"> · {{ row.instance }}</template>
                    <template v-if="row.database"> / {{ row.database }}</template>
                    <template v-if="row.backup"> · 备份:{{ row.backup }}</template>
                    　{{ row.created }}
                  </span>
                </span>
                <span
                  class="state"
                  :class="{
                    pending: row.status === '待审批',
                    ready: row.status === '待执行',
                    done: row.status === '执行完成',
                  }"
                  >{{ row.status }}</span
                >
                <ChevronRight />
              </button>
            </div>
          </template>
        </div>
        <footer v-if="list && (page > 0 || list.total > 20)">
          <button class="icon" title="上一页" :disabled="page === 0" @click="load(kind, page - 1)">
            <ChevronLeft />
          </button>
          {{ page + 1 }} / {{ Math.ceil(list.total / 20) }}
          <button
            class="icon"
            title="下一页"
            :disabled="(page + 1) * 20 >= list.total"
            @click="load(kind, page + 1)"
          >
            <ChevronRight />
          </button>
        </footer>
      </template>

      <template v-else>
        <div class="body grow detail">
          <button class="textbtn" :disabled="busy" @click="back">
            <ArrowLeft />{{ action ? '返回详情' : '返回列表' }}
          </button>
          <div class="row headline">
            <span v-if="detail.sqlType" class="type-pill" :class="detail.sqlType.toLowerCase()">
              {{ detail.sqlType }}
            </span>
            <h3 class="grow">{{ detail.item.title }}</h3>
            <span
              class="state"
              :class="{
                pending: detail.item.status === '待审批',
                ready: detail.item.status === '待执行',
                done: detail.item.status === '执行完成',
              }"
              >{{ detail.item.status }}</span
            >
          </div>
          <div class="muted">
            #{{ detail.id }}　{{ detail.item.owner }} · {{ detail.item.group }}　{{ detail.item.created }}
          </div>
          <dl>
            <dt>目标实例</dt>
            <dd>{{ detail.instance }}</dd>
            <dt>数据库</dt>
            <dd>{{ detail.database }}</dd>
            <template v-if="kind === 'access'">
              <dt>授权范围</dt>
              <dd>{{ detail.tables || '整库' }}</dd>
              <dt>行数上限</dt>
              <dd>{{ detail.limit }}</dd>
              <dt>有效期至</dt>
              <dd>{{ detail.expires }}</dd>
            </template>
            <template v-if="detail.backup">
              <dt>执行备份</dt>
              <dd>{{ detail.backup }}</dd>
            </template>
            <template v-if="detail.flow">
              <dt>审批流程</dt>
              <dd>{{ detail.flow }}</dd>
            </template>
            <template v-if="detail.lastOperation">
              <dt>最近操作</dt>
              <dd>{{ detail.lastOperation }}</dd>
            </template>
          </dl>

          <SqlAuditCard
            v-if="kind !== 'access' && effectiveAudit"
            :audit="effectiveAudit"
            :backup="detail.backup"
            :checkable="Boolean(detail.canReview && !action)"
            :confirmed="confirmedRisks"
            @toggle="toggleRisk"
            @toggle-all="toggleAllRisks"
          />

          <pre class="work-sql" v-if="detail.sql">{{ detail.sql }}</pre>

          <label v-if="detail.canReview && !action"
            >审批意见<textarea
              class="field"
              v-model="remark"
              maxlength="200"
              rows="3"
              :placeholder="
                !syntaxValid
                  ? '当前 SQL 语法校验未通过，请填写驳回原因要求发起人修正（必填）'
                  : '驳回时必填，通过时选填（最多 200 字）'
              "
            />
          </label>

          <div class="muted status-note" v-if="!detail.canExecute && !detail.canReview">
            {{
              kind === 'changes' && detail.item.status === '待审批'
                ? '强门禁提示：工单须经全部审批节点审核通过后方可执行，审批人可在「SQL 待审」处理。'
                : '该工单当前无可用审批或执行操作。'
            }}
          </div>

          <div v-if="action" class="confirm" :class="{ caution: action !== 'approve' }">
            <b>确认{{ labels[action] }}工单 #{{ detail.id }}？</b>
            <div v-if="action === 'execute'">
              {{
                demo
                  ? '演示模式仅模拟状态流转为执行完成，不修改内存样本数据。'
                  : `工单已通过强门禁终审，将向 Archery 提交在「${detail.instance} / ${detail.database}」执行上线。`
              }}
            </div>
            <template v-else>
              <div v-if="action === 'approve' && requiredRisks.length">
                已逐项勾选确认 {{ requiredRisks.length }} 项 SQL 风险评估提醒。
              </div>
              <div v-if="remark.trim()">审批意见：{{ remark }}</div>
              <div v-else>
                {{
                  kind === 'access'
                    ? '流程通过后将授予以上查询权限。'
                    : '通过当前审批节点；全部节点终审通过后才允许执行上线。'
                }}
              </div>
            </template>
          </div>
        </div>

        <footer v-if="action">
          <button class="ghost" :disabled="busy" @click="back">取消</button>
          <button
            class="primary"
            :class="{ danger: action !== 'approve' }"
            :disabled="busy"
            @click="submit"
          >
            <LoaderCircle v-if="busy" class="spin" />确认{{ labels[action] }}
          </button>
        </footer>

        <footer v-else-if="detail.canReview" class="review-footer">
          <span v-if="!syntaxValid" class="gate-blocked grow row">
            <ShieldAlert />语法校验未通过，门禁已禁止通过，请填写意见后驳回
          </span>
          <span v-else-if="!allRisksConfirmed" class="gate-pending grow">
            请先勾选确认全部 {{ requiredRisks.length }} 项风险提醒（{{ confirmedRisks.length }}/{{
              requiredRisks.length
            }}）
          </span>
          <span v-else-if="!remark.trim()" class="muted grow">驳回时需填写审批意见</span>
          <span v-else class="grow"></span>
          <button class="ghost reject" :disabled="!remark.trim()" @click="beginAction('reject')">
            <X />驳回
          </button>
          <button
            class="primary"
            :disabled="!canApprove"
            :title="
              !syntaxValid
                ? 'SQL 语法或范围校验未通过，禁止审批通过'
                : !allRisksConfirmed
                  ? '请先逐项勾选确认所有风险提醒'
                  : '审批通过当前节点'
            "
            @click="beginAction('approve')"
          >
            <Check />通过
          </button>
        </footer>

        <footer v-else-if="detail.canExecute">
          <span v-if="!syntaxValid" class="gate-blocked grow row">
            <ShieldAlert />SQL 语法校验未通过，强门禁已拦截执行
          </span>
          <button class="primary" :disabled="!canExecuteWork" @click="beginAction('execute')">
            <Play />执行上线
          </button>
        </footer>
      </template>
    </section>
  </div>
</template>

<style scoped>
.work-overlay {
  justify-items: end;
  background: #0d1f403b;
}
.work-panel {
  height: 100%;
  max-height: 100%;
  width: min(620px, 92vw);
  border-radius: 0;
  border: 0;
}
.strip {
  gap: 24px;
}
.strip button {
  display: flex;
  align-items: center;
  gap: 6px;
}
.num {
  font-size: 11px;
  padding: 0 6px;
  border-radius: 8px;
  background: var(--light);
  font-variant-numeric: tabular-nums;
}
.on .num {
  background: var(--tint);
}
.intro {
  margin-bottom: 10px;
}
.filter-bar {
  margin-bottom: 10px;
  gap: 8px;
}
.batch-toolbar {
  margin-bottom: 8px;
  padding: 7px 10px;
  border-radius: 7px;
  background: #f5f8fd;
  border: 1px solid #e4ecf7;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 12.5px;
}
.batch-toolbar.active {
  background: #eef4ff;
  border-color: #c6dafc;
}
.batch-select-all {
  cursor: pointer;
  gap: 6px;
  font-weight: 500;
  color: #2d4363;
}
.batch-select-all input,
.record-check input {
  accent-color: var(--blue);
  width: 15px;
  height: 15px;
  margin: 0;
  cursor: pointer;
}
.selected-badge {
  font-size: 12px;
  font-weight: 600;
  color: var(--blue);
  background: white;
  border: 1px solid #c6dafc;
  padding: 1px 8px;
  border-radius: 11px;
  font-variant-numeric: tabular-nums;
}
.batch-clear {
  font-size: 12px;
  min-height: 22px;
}
.batch-tip {
  font-size: 12px;
}
.batch-act-btn {
  height: 28px;
  padding: 0 10px;
  font-size: 12px;
  gap: 4px;
}
.batch-act-btn svg {
  width: 13px;
  height: 13px;
}
.record-wrap {
  display: flex;
  align-items: stretch;
  border-bottom: 1px solid #eef1f6;
}
.record-wrap:hover,
.record-wrap.highlight {
  background: #f4f8ff;
  border-radius: 8px;
}
.record-wrap.selected {
  background: #eef4ff;
  border-radius: 8px;
}
.record-check {
  display: grid;
  place-items: center;
  padding: 0 4px 0 8px;
  cursor: pointer;
  flex-shrink: 0;
}
.record {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 12px;
  text-align: left;
  padding: 13px 8px;
}
.status-select {
  width: 116px;
  min-height: 32px;
  padding: 4px 8px;
  font-size: 12.5px;
}
.success,
.confirm {
  margin-bottom: 14px;
  color: #176b55;
  background: #edf9f5;
  padding: 12px;
  border-radius: 7px;
}
.confirm.caution {
  background: #fff4eb;
  color: #994615;
}
.empty {
  display: grid;
  justify-items: center;
  gap: 12px;
  margin-top: 22vh;
  color: var(--muted);
}
.empty svg {
  width: 36px;
  height: 36px;
  color: #9eb1cf;
}
.record-icon {
  width: 34px;
  height: 36px;
  border-radius: 8px;
  display: grid;
  place-items: center;
  background: #eef4ff;
  color: var(--blue);
  flex-shrink: 0;
}
.record-main {
  min-width: 0;
}
.record-title-row {
  margin-bottom: 4px;
  gap: 6px;
}
.record .truncate {
  display: block;
}
.record b {
  font-size: 14px;
  font-weight: 550;
}
.record > svg {
  color: #90a0b9;
  flex-shrink: 0;
}
.type-pill {
  flex-shrink: 0;
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 6px;
  border-radius: 4px;
  background: #e8effc;
  color: #2457b5;
}
.type-pill.ddl {
  background: #fff0db;
  color: #9a5808;
}
.state {
  flex-shrink: 0;
  padding: 3px 8px;
  font-size: 12px;
  border-radius: 5px;
  background: var(--light);
  color: var(--muted);
}
.pending {
  background: #fff6e4;
  color: #976206;
}
.ready {
  background: var(--tint);
  color: var(--blue);
}
.done {
  background: #e7f7ef;
  color: #157359;
}
.detail {
  overflow-wrap: anywhere;
  user-select: text;
}
.headline {
  margin: 18px 0 6px;
  font-size: 16px;
}
dl {
  display: grid;
  grid-template-columns: 74px 1fr;
  gap: 9px;
  margin: 16px 0;
}
dt {
  color: var(--muted);
}
dd {
  margin: 0;
}
.detail .work-sql {
  margin-top: 12px;
}
.detail label,
.detail .confirm,
.status-note {
  display: block;
  margin-top: 16px;
}
textarea {
  margin-top: 8px;
  resize: vertical;
}
.review-footer {
  flex-wrap: wrap;
}
.gate-blocked {
  color: #b42525;
  font-size: 12px;
  font-weight: 550;
}
.gate-pending {
  color: #96570c;
  font-size: 12px;
  font-weight: 500;
}
.danger,
.danger:enabled:hover {
  background: #c33b39;
  border-color: #c33b39;
}
.reject {
  color: #b73939;
}
</style>
