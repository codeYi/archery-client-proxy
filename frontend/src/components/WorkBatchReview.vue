<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArrowLeft,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  LoaderCircle,
  ShieldAlert,
  ShieldCheck,
  X,
} from '@lucide/vue'
import type { WorkBatchActionItem, WorkBatchEntry, WorkItem, WorkKind } from '../bridge'
import {
  buildBatchActionPayload,
  classifyBatchEntries,
  collectBatchRiskItems,
  type BatchReviewAction,
} from '../stores/workBatch'

const props = defineProps<{
  kind: WorkKind
  action: BatchReviewAction
  entries: WorkBatchEntry[]
  inspecting: boolean
  busy: boolean
  demo: boolean
  fallbackItems: Record<string, WorkItem>
}>()

const emit = defineEmits<{
  cancel: []
  submit: [items: WorkBatchActionItem[], remark: string]
}>()

const remark = ref('')
const excludedKeys = ref<Set<string>>(new Set())
const confirmedComposite = ref<Set<string>>(new Set())
const expandedSqlKeys = ref<Set<string>>(new Set())

watch(
  () => [props.kind, props.action, props.entries],
  () => {
    excludedKeys.value = new Set()
    confirmedComposite.value = new Set()
    expandedSqlKeys.value = new Set()
  },
)

const classification = computed(() =>
  classifyBatchEntries(
    props.kind,
    props.action,
    props.entries,
    props.fallbackItems,
    excludedKeys.value,
  ),
)

const eligible = computed(() => classification.value.eligible)
const blocked = computed(() => classification.value.blocked)

const riskItems = computed(() =>
  collectBatchRiskItems(props.kind, props.action, eligible.value),
)

const confirmedRiskCount = computed(
  () => riskItems.value.filter((item) => confirmedComposite.value.has(item.compositeId)).length,
)

const allRisksConfirmed = computed(
  () =>
    riskItems.value.length === 0 ||
    confirmedRiskCount.value === riskItems.value.length,
)

const highRiskCount = computed(
  () => riskItems.value.filter((item) => item.risk.level === 'high').length,
)

const canSubmit = computed(() => {
  if (props.inspecting || props.busy || eligible.value.length === 0) return false
  if (props.action === 'reject' && !remark.value.trim()) return false
  if (props.action === 'approve' && !allRisksConfirmed.value) return false
  return true
})

function excludeEntry(key: string) {
  if (props.busy) return
  const next = new Set(excludedKeys.value)
  next.add(key)
  excludedKeys.value = next
}

function toggleSqlPreview(key: string) {
  const next = new Set(expandedSqlKeys.value)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  expandedSqlKeys.value = next
}

function toggleRisk(compositeId: string) {
  const next = new Set(confirmedComposite.value)
  if (next.has(compositeId)) next.delete(compositeId)
  else next.add(compositeId)
  confirmedComposite.value = next
}

function toggleAllRisks() {
  if (allRisksConfirmed.value) {
    confirmedComposite.value = new Set()
    return
  }
  confirmedComposite.value = new Set(riskItems.value.map((r) => r.compositeId))
}

function onConfirm() {
  if (!canSubmit.value) return
  const payload = buildBatchActionPayload(
    props.kind,
    props.action,
    eligible.value,
    confirmedComposite.value,
  )
  emit('submit', payload, remark.value.trim())
}
</script>

<template>
  <div class="body grow batch-review">
    <button type="button" class="textbtn" :disabled="busy" @click="emit('cancel')">
      <ArrowLeft />返回列表
    </button>

    <div class="batch-head row">
      <h3 class="grow">
        {{ action === 'approve' ? '批量审批通过' : '批量驳回工单' }} ·
        {{ kind === 'sql' ? 'SQL 待审' : '权限待审' }}
      </h3>
      <span class="batch-pill" :class="action">
        {{ inspecting ? '预检中' : `可执行 ${eligible.length} 条` }}
      </span>
    </div>

    <div v-if="inspecting" class="center batch-loading">
      <LoaderCircle class="spin" />正在拉取所选 {{ entries.length || '' }} 条工单详情并校验风险门禁…
    </div>

    <template v-else>
      <div v-if="blocked.length" class="blocked-box" role="alert">
        <div class="blocked-title row">
          <ShieldAlert />
          <b>已自动拦截/跳过 {{ blocked.length }} 条不可{{ action === 'approve' ? '批量通过' : '驳回' }}的工单</b>
        </div>
        <ul class="blocked-list">
          <li v-for="b in blocked" :key="b.key">
            <b>#{{ b.id }} {{ b.title }}</b>
            <span v-if="b.owner" class="muted">（{{ b.owner }}）</span>：{{ b.reason }}
          </li>
        </ul>
      </div>

      <section v-if="kind === 'sql' && action === 'approve' && eligible.length" class="gate-box">
        <template v-if="riskItems.length">
          <div class="gate-head row">
            <AlertTriangle />
            <b class="grow">
              SQL 风险强门禁汇总（共 {{ riskItems.length }} 项<template v-if="highRiskCount"
                >，含 {{ highRiskCount }} 项高危</template
              >）
            </b>
            <span class="gate-progress" :class="{ done: allRisksConfirmed }">
              已确认 {{ confirmedRiskCount }} / {{ riskItems.length }}
            </span>
            <button type="button" class="textbtn small-link" :disabled="busy" @click="toggleAllRisks">
              {{ allRisksConfirmed ? '清空勾选' : '全部确认' }}
            </button>
          </div>
          <ol class="batch-risk-list">
            <li
              v-for="(item, idx) in riskItems"
              :key="item.compositeId"
              class="batch-risk-item"
              :class="[item.risk.level, { checked: confirmedComposite.has(item.compositeId) }]"
            >
              <label class="batch-risk-label">
                <input
                  type="checkbox"
                  :disabled="busy"
                  :checked="confirmedComposite.has(item.compositeId)"
                  @change="toggleRisk(item.compositeId)"
                />
                <div class="batch-risk-body">
                  <div class="batch-risk-top">
                    <span class="risk-idx">{{ idx + 1 }}.</span>
                    <span class="risk-level" :class="item.risk.level">
                      {{ item.risk.level === 'high' ? '高危' : '提醒' }}
                    </span>
                    <strong>{{ item.risk.title }}</strong>
                    <span class="risk-ticket muted">
                      #{{ item.ticketId }} {{ item.ticketTitle }}（{{ item.owner }}）
                    </span>
                  </div>
                  <div class="risk-desc">{{ item.risk.detail }}</div>
                </div>
              </label>
            </li>
          </ol>
          <div v-if="!allRisksConfirmed" class="gate-hint">
            强门禁要求：请核对并勾选确认以上全部风险项（或将对应高危工单移出本次批量）后方可批量通过。
          </div>
        </template>
        <div v-else class="gate-safe row">
          <ShieldCheck />所选 {{ eligible.length }} 条 SQL 工单均已通过 MySQL 语法校验，未检出高危风险项。
        </div>
      </section>

      <div class="eligible-section">
        <div class="section-caption row">
          <b>待{{ action === 'approve' ? '通过' : '驳回' }}工单明细（{{ eligible.length }} 条）</b>
          <span class="grow"></span>
          <span class="muted">点击工单右侧 × 可移出本次批量</span>
        </div>

        <div v-if="!eligible.length" class="empty-batch muted">
          没有可执行的工单，请返回列表重新选择。
        </div>

        <div v-else class="eligible-list">
          <article v-for="entry in eligible" :key="entry.key" class="batch-item">
            <div class="batch-item-top row">
              <span
                v-if="entry.detail.sqlType"
                class="type-tag"
                :class="entry.detail.sqlType.toLowerCase()"
              >
                {{ entry.detail.sqlType }}
              </span>
              <b class="truncate grow" :title="entry.detail.item.title">
                #{{ entry.detail.id }} {{ entry.detail.item.title }}
              </b>
              <span class="muted item-owner">{{ entry.detail.item.owner }} · {{ entry.detail.item.group }}</span>
              <button
                v-if="eligible.length > 1"
                type="button"
                class="icon remove-item"
                :disabled="busy"
                title="移出本次批量"
                @click="excludeEntry(entry.key)"
              >
                <X />
              </button>
            </div>
            <div class="batch-item-meta muted">
              {{ entry.detail.instance }} / {{ entry.detail.database }}
              <template v-if="kind === 'access'">
                · 范围：{{ entry.detail.tables || '整库' }} · 上限 {{ entry.detail.limit }} 行 · 有效期至
                {{ entry.detail.expires }}
              </template>
              <template v-else>
                <template v-if="entry.detail.backup"> · 备份：{{ entry.detail.backup }}</template>
                <template v-if="entry.detail.audit?.statementCount">
                  · {{ entry.detail.audit.statementCount }} 条语句
                </template>
              </template>
            </div>
            <template v-if="kind === 'sql' && entry.detail.sql">
              <button
                type="button"
                class="sql-toggle textbtn"
                @click="toggleSqlPreview(entry.key)"
              >
                <ChevronDown v-if="expandedSqlKeys.has(entry.key)" />
                <ChevronRight v-else />
                {{ expandedSqlKeys.has(entry.key) ? '收起 SQL 语句' : '查看 SQL 语句' }}
              </button>
              <pre v-if="expandedSqlKeys.has(entry.key)" class="work-sql batch-sql">{{
                entry.detail.sql
              }}</pre>
            </template>
          </article>
        </div>
      </div>

      <label v-if="eligible.length" class="remark-field">
        <span>统一审批意见{{ action === 'reject' ? '（必填）' : '（选填）' }}</span>
        <textarea
          v-model="remark"
          class="field"
          rows="3"
          maxlength="200"
          :disabled="busy"
          :placeholder="
            action === 'reject'
              ? '请填写驳回原因（必填，最多 200 字，将统一应用到本次驳回的全部工单）'
              : '选填审批意见（最多 200 字，将统一应用到本次通过的全部工单）'
          "
        />
      </label>

      <div v-if="eligible.length" class="batch-notice" :class="{ caution: action === 'reject' }">
        <CheckCircle2 v-if="action === 'approve'" />
        <AlertTriangle v-else />
        <span>
          {{
            action === 'approve'
              ? kind === 'access'
                ? `确认后将依次审批通过以上 ${eligible.length} 条查询权限申请。`
                : `确认后将依次通过以上 ${eligible.length} 条 SQL 工单的当前审批节点（终审通过后仍需单独确认执行上线）。`
              : `确认后将以同一原因依次驳回以上 ${eligible.length} 条工单。`
          }}
        </span>
      </div>
    </template>
  </div>

  <footer class="batch-footer">
    <span v-if="!inspecting && action === 'approve' && !allRisksConfirmed" class="warn-hint grow">
      请先确认全部 {{ riskItems.length }} 项 SQL 风险提醒
    </span>
    <span v-else-if="!inspecting && action === 'reject' && !remark.trim()" class="muted grow">
      请填写统一驳回原因
    </span>
    <span v-else class="muted grow">
      {{ demo ? '离线演示仅模拟批量审批流转' : '逐条复核服务端状态后提交' }}
    </span>
    <button type="button" class="ghost" :disabled="busy" @click="emit('cancel')">取消</button>
    <button
      type="button"
      class="primary"
      :class="{ danger: action === 'reject' }"
      :disabled="!canSubmit"
      @click="onConfirm"
    >
      <LoaderCircle v-if="busy" class="spin" />
      <Check v-else-if="action === 'approve'" />
      <X v-else />
      {{
        busy
          ? '正在批量提交…'
          : `确认批量${action === 'approve' ? '通过' : '驳回'} (${eligible.length})`
      }}
    </button>
  </footer>
</template>

<style scoped>
.batch-review {
  display: flex;
  flex-direction: column;
  gap: 14px;
  user-select: text;
}
.batch-head {
  margin-top: 4px;
}
.batch-head h3 {
  margin: 0;
  font-size: 16px;
}
.batch-pill {
  font-size: 12px;
  font-weight: 600;
  padding: 3px 9px;
  border-radius: 12px;
  background: var(--tint);
  color: var(--blue);
}
.batch-pill.reject {
  background: #ffe9e8;
  color: #b62d2b;
}
.batch-loading {
  padding: 40px 0;
}
.blocked-box {
  background: #fff3f2;
  border: 1px solid #f2bcbc;
  border-radius: 8px;
  padding: 10px 12px;
  color: #9e2727;
  font-size: 12.5px;
}
.blocked-title {
  gap: 6px;
  margin-bottom: 6px;
}
.blocked-title svg {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
}
.blocked-list {
  margin: 0;
  padding-left: 18px;
  display: grid;
  gap: 4px;
  line-height: 1.5;
}
.gate-box {
  border: 1px solid #efd3a1;
  background: #fffaf0;
  border-radius: 8px;
  padding: 10px 12px;
  display: grid;
  gap: 8px;
}
.gate-head {
  font-size: 12.5px;
  color: #874e08;
  gap: 6px;
}
.gate-head svg {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
}
.gate-progress {
  font-size: 11.5px;
  padding: 1px 7px;
  border-radius: 10px;
  background: #ffe8c2;
  color: #8f5309;
  font-variant-numeric: tabular-nums;
}
.gate-progress.done {
  background: #e1f6ed;
  color: #136b54;
}
.small-link {
  font-size: 12px;
  min-height: 20px;
}
.batch-risk-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 6px;
  max-height: 190px;
  overflow-y: auto;
}
.batch-risk-item {
  background: white;
  border: 1px solid #efd8ad;
  border-radius: 6px;
  padding: 7px 9px;
}
.batch-risk-item.high {
  border-color: #f3bcbc;
  background: #fff7f6;
}
.batch-risk-item.checked {
  border-color: #bdd9ce;
  background: #f6fcf9;
}
.batch-risk-label {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  cursor: pointer;
}
.batch-risk-label input {
  margin-top: 3px;
  accent-color: var(--blue);
}
.batch-risk-body {
  display: grid;
  gap: 3px;
  min-width: 0;
}
.batch-risk-top {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 5px;
  font-size: 12px;
}
.risk-idx {
  font-weight: 700;
}
.risk-level {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 5px;
  border-radius: 4px;
  background: #ffe9be;
  color: #8b5407;
}
.risk-level.high {
  background: #ffd8d6;
  color: #ad2121;
}
.risk-ticket {
  font-size: 11.5px;
}
.risk-desc {
  font-size: 12px;
  color: #465873;
  line-height: 1.45;
  overflow-wrap: anywhere;
}
.gate-hint {
  font-size: 12px;
  color: #a83030;
  font-weight: 500;
}
.gate-safe {
  color: #166c55;
  font-size: 12.5px;
  gap: 6px;
}
.gate-safe svg {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
}
.eligible-section {
  display: grid;
  gap: 8px;
}
.section-caption {
  font-size: 12.5px;
}
.eligible-list {
  display: grid;
  gap: 7px;
  max-height: 240px;
  overflow-y: auto;
  padding-right: 2px;
}
.batch-item {
  border: 1px solid #e4ebf5;
  border-radius: 7px;
  padding: 9px 11px;
  background: #fcfdff;
  display: grid;
  gap: 4px;
}
.batch-item-top {
  gap: 6px;
  font-size: 13px;
}
.item-owner {
  font-size: 12px;
  flex-shrink: 0;
}
.remove-item {
  min-width: 22px;
  min-height: 22px;
}
.remove-item svg {
  width: 13px;
  height: 13px;
}
.type-tag {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 5px;
  border-radius: 4px;
  background: #e8effc;
  color: #2457b5;
  flex-shrink: 0;
}
.type-tag.ddl {
  background: #fff0db;
  color: #9a5808;
}
.batch-item-meta {
  font-size: 12px;
  line-height: 1.45;
  overflow-wrap: anywhere;
}
.sql-toggle {
  justify-self: start;
  font-size: 12px;
  min-height: 20px;
  gap: 2px;
}
.sql-toggle svg {
  width: 13px;
  height: 13px;
}
.batch-sql {
  margin: 2px 0 0;
  max-height: 140px;
  font-size: 12px;
  padding: 8px 10px;
}
.empty-batch {
  padding: 22px;
  text-align: center;
  border: 1px dashed var(--line);
  border-radius: 7px;
}
.remark-field {
  display: grid;
  gap: 6px;
  font-size: 13px;
}
.remark-field textarea {
  resize: vertical;
}
.batch-notice {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border-radius: 7px;
  background: #edf9f5;
  color: #176b55;
  font-size: 12.5px;
}
.batch-notice.caution {
  background: #fff4eb;
  color: #994615;
}
.batch-notice svg {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
}
.batch-footer {
  flex-wrap: wrap;
}
.warn-hint {
  color: #96570c;
  font-size: 12px;
  font-weight: 500;
}
.danger,
.danger:enabled:hover {
  background: #c33b39;
  border-color: #c33b39;
}
</style>
