<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  AlertTriangle,
  ArrowDownToLine,
  ArrowRight,
  CheckCircle2,
  FileUp,
  LoaderCircle,
  ShieldCheck,
  X,
} from '@lucide/vue'
import { api, message, type Change, type ChangeReview, type SQLAudit } from '../bridge'
import { buildNumberedWarnings, useRiskCountdown } from '../stores/sqlDeploy'
import SqlAuditCard from './SqlAuditCard.vue'

const props = defineProps<{
  source: Pick<Change, 'sql' | 'database' | 'instance'>
  editorContext?: Pick<Change, 'sql' | 'database' | 'instance'>
  visible: boolean
  demo: boolean
}>()
const emit = defineEmits<{
  close: []
  pause: []
  submitted: [id: string]
  records: []
}>()

const req = reactive<Change>({
  sql: props.source.sql,
  instance: '',
  database: '',
  title: '',
  group: '',
  demandURL: '',
  noBackup: false,
})
const backupEnabled = computed({
  get: () => !req.noBackup,
  set: (val: boolean) => {
    req.noBackup = !val
  },
})

const groups = ref<string[]>([]),
  instances = ref<string[]>([]),
  databases = ref<string[]>([])
const error = ref(''),
  loading = ref(false),
  busy = ref(false),
  review = ref<ChangeReview>(),
  localAudit = ref<SQLAudit>(),
  auditing = ref(false)

// 高危 SQL 红色强警示弹框与 3s 提交倒计时
const {
  open: riskModalOpen,
  countdown,
  trigger: openRiskAlert,
  dismiss: dismissRiskAlert,
  stop: stopCountdown,
} = useRiskCountdown(3)
let auditTimer: ReturnType<typeof setTimeout> | undefined
let auditSeq = 0
let version = 0

function closeRiskAlert() {
  dismissRiskAlert(busy.value)
}

const numberedWarnings = computed(() => buildNumberedWarnings(req, review.value, localAudit.value))

const syntaxReady = computed(() => Boolean(req.sql.trim() && localAudit.value?.valid && !auditing.value))
const valid = computed(() =>
  Boolean(req.title.trim() && req.database && req.instance && req.group && syntaxReady.value),
)

function choose(names: string[], preferred = '') {
  return preferred && names.includes(preferred) ? preferred : names.length === 1 ? names[0] : ''
}

async function load(level: 'group' | 'instance' | 'database', preferredInstance = props.source.instance, preferredDB = props.source.database) {
  const seq = ++version
  review.value = undefined
  if (level === 'group') {
    groups.value = []
    req.group = ''
  }
  if (level !== 'database') {
    instances.value = []
    req.instance = ''
  }
  databases.value = []
  req.database = ''
  error.value = ''
  loading.value = true
  try {
    const client = api()
    if (level === 'group') {
      const items = await client.ChangeGroups()
      if (seq !== version) return
      groups.value = items
      req.group = choose(items)
    }
    if (!req.group) return
    if (level !== 'database') {
      const items = await client.ChangeInstances(req.group)
      if (seq !== version) return
      if (!items.length) throw new Error('该资源组没有可写 MySQL 实例')
      instances.value = items
      req.instance = choose(items, preferredInstance)
    }
    if (!req.instance) return
    const items = await client.ChangeDatabases(req.group, req.instance)
    if (seq !== version) return
    if (!items.length) throw new Error('该实例没有可用数据库')
    databases.value = items
    req.database = preferredDB && !items.includes(preferredDB) ? '' : choose(items, preferredDB)
  } catch (e) {
    if (seq === version) error.value = message(e)
  } finally {
    if (seq === version) loading.value = false
  }
}

function scheduleAudit(immediate = false) {
  if (auditTimer !== undefined) clearTimeout(auditTimer)
  const text = req.sql
  if (!text.trim()) {
    auditSeq++
    localAudit.value = undefined
    auditing.value = false
    return
  }
  auditing.value = true
  const seq = ++auditSeq
  const runAudit = async () => {
    try {
      const res = await api().InspectChangeSQL(text, req.database, req.instance, Boolean(req.noBackup))
      if (seq === auditSeq) localAudit.value = res
    } catch (e) {
      if (seq === auditSeq) {
        localAudit.value = {
          valid: false,
          line: 1,
          column: 1,
          error: message(e),
          statementCount: 0,
          dmlCount: 0,
          ddlCount: 0,
          highRisk: false,
        }
      }
    } finally {
      if (seq === auditSeq) auditing.value = false
    }
  }
  if (immediate) void runAudit()
  else auditTimer = setTimeout(runAudit, 220)
}

watch(
  () => [req.sql, req.database, req.instance, req.noBackup] as const,
  () => {
    if (review.value) review.value = undefined
    scheduleAudit()
  },
)

function importSQL(source: typeof props.source) {
  if (!source.sql.trim() || busy.value) return
  req.sql = source.sql.trim()
  review.value = undefined
  if (source.instance && instances.value.includes(source.instance) && req.instance !== source.instance) {
    req.instance = source.instance
    void load('database', source.instance, source.database)
  } else if (source.database && databases.value.includes(source.database)) {
    req.database = source.database
  }
  scheduleAudit(true)
}

watch(() => props.source, importSQL)

function dismiss() {
  if (busy.value || riskModalOpen.value) return
  if (req.title.trim() || req.sql.trim() || req.demandURL.trim()) emit('pause')
  else emit('close')
}

function back() {
  if (busy.value) return
  if (riskModalOpen.value) {
    closeRiskAlert()
  } else if (review.value) {
    review.value = undefined
    error.value = ''
  } else {
    emit('close')
  }
}

function onKeydown(e: KeyboardEvent) {
  if (!props.visible || e.key !== 'Escape') return
  if (riskModalOpen.value || review.value) back()
  else dismiss()
}

onMounted(() => {
  load('group')
  scheduleAudit(true)
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  version++
  auditSeq++
  stopCountdown()
  if (auditTimer !== undefined) clearTimeout(auditTimer)
  window.removeEventListener('keydown', onKeydown)
})

async function check() {
  if (!valid.value || busy.value || loading.value || review.value) return
  busy.value = true
  error.value = ''
  try {
    review.value = await api().ReviewChange({ ...req })
  } catch (e) {
    error.value = message(e)
  } finally {
    busy.value = false
  }
}

function requestSubmit() {
  if (!review.value || review.value.errors || !review.value.audit?.valid || busy.value) return
  if (review.value.audit.highRisk) {
    openRiskAlert()
    return
  }
  void executeSubmit()
}

async function executeSubmit() {
  if (!review.value || review.value.errors || busy.value || countdown.value > 0) return
  busy.value = true
  error.value = ''
  try {
    const id = await api().SubmitChange({ ...req }, true)
    stopCountdown()
    riskModalOpen.value = false
    emit('submitted', id)
  } catch (e) {
    stopCountdown()
    riskModalOpen.value = false
    review.value = undefined
    error.value = message(e) + '。请先查看变更记录，核对后再决定是否重新提交。'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="visible" class="overlay" @click.self="dismiss">
    <section
      class="modal change"
      role="dialog"
      aria-modal="true"
      aria-label="SQL 上线申请"
      :inert="riskModalOpen"
    >
      <header>
        <span class="row">
          <FileUp />SQL 上线申请
          <span class="badge" v-if="demo">离线演示</span>
          <span
            v-if="localAudit"
            class="syntax-pill"
            :class="!localAudit.valid ? 'bad' : localAudit.highRisk ? 'warn' : 'ok'"
          >
            {{
              !localAudit.valid
                ? '语法或范围待修正'
                : `语法通过 · ${localAudit.statementCount} 条 ${localAudit.sqlType || 'SQL'}`
            }}
          </span>
        </span>
        <div class="row">
          <button
            v-if="!review && editorContext?.sql.trim()"
            type="button"
            class="ghost mini"
            :disabled="busy"
            @click="importSQL(editorContext)"
          >
            <ArrowDownToLine />从编辑器带入 SQL
          </button>
          <button
            type="button"
            class="icon"
            title="关闭"
            aria-label="关闭"
            :disabled="busy"
            @click="emit('close')"
          >
            <X />
          </button>
        </div>
      </header>
      <div class="body">
        <fieldset v-if="!review" :disabled="busy" class="deploy-form">
          <div class="form-top">
            <label class="title-field"
              >工单标题<input
                class="field"
                v-model.trim="req.title"
                maxlength="50"
                placeholder="简要说明 SQL 上线目的（必填，最多 50 字）"
                autofocus
            /></label>
            <label class="demand-field"
              >需求或工单链接<input
                class="field"
                v-model.trim="req.demandURL"
                maxlength="500"
                aria-label="需求链接"
                placeholder="https://...（选填）"
            /></label>
          </div>
          <div class="targets">
            <label
              >资源组<select class="field" v-model="req.group" @change="load('instance')">
                <option value="" disabled>选择资源组</option>
                <option v-for="name in groups" :key="name">{{ name }}</option>
              </select></label
            >
            <label
              >目标可写实例<select
                class="field"
                :disabled="!instances.length"
                v-model="req.instance"
                @change="load('database')"
              >
                <option value="" disabled>选择可写实例</option>
                <option v-for="name in instances" :key="name">{{ name }}</option>
              </select></label
            >
            <label
              >目标数据库<select class="field" :disabled="!databases.length" v-model="req.database">
                <option value="" disabled>选择数据库</option>
                <option v-for="name in databases" :key="name">{{ name }}</option>
              </select></label
            >
            <label class="backup-toggle">
              <span>执行备份</span>
              <span class="backup-box field">
                <input type="checkbox" v-model="backupEnabled" />
                <span>{{ backupEnabled ? '开启备份（推荐）' : '关闭备份' }}</span>
              </span>
            </label>
          </div>
        </fieldset>

        <div v-else class="precheck-banner">
          <div class="row">
            <h3>{{ req.title }}</h3>
            <span class="badge">{{ backupEnabled ? '请求备份：是' : '请求备份：否' }}</span>
          </div>
          <div class="row target">
            {{ req.group }} <ArrowRight /> {{ req.instance }} / {{ req.database }}
          </div>
          <div class="muted">审批流程：{{ review.flow || '以 Archery 服务端资源组配置为准' }}</div>
        </div>

        <div
          v-if="
            req.instance &&
            source.instance &&
            (req.instance !== source.instance || (req.database && req.database !== source.database))
          "
          class="review warn"
        >
          提示：当前查询窗口连接为 {{ source.instance }} / {{ source.database }}，请核对上线目标实例与目标库。
        </div>

        <div class="sql-section">
          <div class="sql-label row">
            <b>上线 SQL 语句（支持单条或多条分号分隔的 DML / DDL）</b>
            <span class="grow"></span>
            <button
              v-if="!review"
              type="button"
              class="textbtn"
              :disabled="busy"
              @click="emit('pause')"
            >
              暂存并返回工作台
            </button>
          </div>
          <textarea
            v-if="!review"
            v-model="req.sql"
            class="field sql-textarea"
            rows="6"
            spellcheck="false"
            aria-label="上线 SQL 语句"
            :disabled="busy"
            placeholder="请输入 INSERT、REPLACE、UPDATE、DELETE 或表/索引 DDL 语句；多条语句请以分号 ; 分隔"
          />
          <pre v-else class="work-sql">{{ req.sql }}</pre>
        </div>

        <SqlAuditCard
          v-if="review?.audit || localAudit"
          :audit="(review?.audit ?? localAudit)!"
          :backup="backupEnabled ? '是' : '否'"
        />

        <div
          class="review"
          v-if="review"
          role="status"
          :class="{ warn: review.warnings || review.audit?.highRisk, failed: review.errors }"
        >
          <b class="row">
            <CheckCircle2 v-if="!review.errors" />
            {{ demo ? '模拟服务端预检' : review.errors ? '服务端预检未通过' : '服务端预检通过' }}
            · {{ review.errors }} 个错误，{{ review.warnings }} 个警告
          </b>
          <div v-if="review.affected > 0">服务端预计影响 {{ review.affected }} 行</div>
          <div v-if="review.advice">{{ review.advice }}</div>
        </div>

        <div v-if="error" role="alert" class="error">
          {{ error }}
          <button type="button" class="textbtn" v-if="!databases.length" @click="load('group')">
            重新加载目标
          </button>
        </div>
        <div v-else-if="loading" class="muted row"><LoaderCircle class="spin" />正在加载可上线资源组与实例</div>
        <div class="muted row" v-else>
          <ShieldCheck />{{
            demo
              ? '演示模式仅模拟工单流转与强门禁审核，不修改内存样本数据。'
              : '所有客户端均可提交上线申请；工单须通过语法校验及强门禁审批后，方可由授权人员执行。'
          }}
        </div>
      </div>

      <footer>
        <button type="button" class="textbtn" :disabled="busy" @click="emit('records')">
          上线工单与审批记录
        </button>
        <div class="grow"></div>
        <button type="button" class="ghost" :disabled="busy" @click="back">
          {{ review ? '返回修改 SQL' : '取消' }}
        </button>
        <button
          v-if="!review"
          type="button"
          class="primary"
          :disabled="busy || loading || !valid"
          @click="check"
        >
          <LoaderCircle class="spin" v-if="busy || auditing" />语法校验并预检
        </button>
        <button v-else-if="review.errors || !review.audit?.valid" type="button" class="primary" @click="review = undefined">
          返回修正错误
        </button>
        <button
          v-else
          type="button"
          class="primary"
          :class="{ 'warn-submit': review.audit.highRisk }"
          :disabled="busy"
          @click="requestSubmit"
        >
          <LoaderCircle class="spin" v-if="busy" />
          {{
            review.audit.highRisk
              ? '高危变更 · 核对并提交'
              : review.warnings
                ? '确认警告并提交工单'
                : '确认提交上线工单'
          }}
        </button>
      </footer>
    </section>
  </div>

  <div
    v-if="visible && riskModalOpen"
    class="overlay risk-alert-overlay"
    @click.self="closeRiskAlert"
  >
    <section
      role="alertdialog"
      aria-modal="true"
      aria-label="高危 SQL 上线风险提醒"
      class="modal risk-alert-modal"
    >
      <header class="risk-alert-head">
        <span class="row"><AlertTriangle />高危 SQL 上线风险提醒</span>
        <button type="button" class="icon" :disabled="busy" title="关闭" @click="closeRiskAlert">
          <X />
        </button>
      </header>
      <div class="body risk-alert-body">
        <p class="risk-alert-lead">
          检测到当前提交的 SQL 含有无条件更新/删除或高危结构变更操作，请逐条核对以下风险：
        </p>
        <ol class="red-risk-list">
          <li v-for="(item, index) in numberedWarnings" :key="index">
            <span class="red-num">{{ index + 1 }}.</span>
            <span>{{ item }}</span>
          </li>
        </ol>
      </div>
      <footer class="risk-alert-foot">
        <button type="button" class="ghost" :disabled="busy" @click="closeRiskAlert">
          返回修改 SQL
        </button>
        <button
          type="button"
          class="primary danger-btn"
          :disabled="busy || countdown > 0"
          @click="executeSubmit"
        >
          <LoaderCircle class="spin" v-if="busy" />
          {{
            countdown > 0
              ? `确认风险并提交 (${countdown}s)`
              : '确认风险并提交'
          }}
        </button>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.change {
  width: min(780px, 92vw);
}
.syntax-pill {
  font-size: 11.5px;
  padding: 2px 8px;
  border-radius: 10px;
  font-weight: 500;
}
.syntax-pill.ok {
  background: #e3f6ee;
  color: #136c55;
}
.syntax-pill.warn {
  background: #ffe8e6;
  color: #ad2525;
}
.syntax-pill.bad {
  background: #ffe3e2;
  color: #b02323;
}
.mini {
  padding: 0 10px;
  font-size: 12px;
}
.change > .body {
  display: grid;
  gap: 13px;
  overflow-wrap: anywhere;
}
.deploy-form {
  display: grid;
  gap: 12px;
}
.form-top {
  display: grid;
  grid-template-columns: 1.4fr 1fr;
  gap: 12px;
}
.targets {
  display: grid;
  grid-template-columns: 1fr 1.3fr 1fr auto;
  gap: 12px;
}
label {
  display: grid;
  gap: 5px;
  min-width: 0;
  font-size: 12.5px;
  color: #364963;
}
.backup-box {
  display: flex;
  align-items: center;
  gap: 7px;
  cursor: pointer;
  user-select: none;
}
.precheck-banner {
  display: grid;
  gap: 5px;
  padding: 10px 12px;
  background: #f5f8fe;
  border: 1px solid #dde7f7;
  border-radius: 8px;
}
.target {
  font-weight: 600;
  color: var(--blue);
}
.sql-section {
  display: grid;
  gap: 6px;
}
.sql-textarea {
  font:
    13px/1.6 'SFMono-Regular',
    Consolas,
    Menlo,
    monospace;
  min-height: 118px;
  max-height: 26vh;
  resize: vertical;
  color: #1f3352;
}
.review {
  color: #126d5b;
  background: #edf9f5;
  border-radius: 7px;
  padding: 11px 13px;
}
.review.warn {
  color: #946012;
  background: #fff7e5;
}
.review.failed {
  color: #a73636;
  background: #fff3f3;
}
.warn-submit {
  background: #c73434;
  border-color: #c73434;
}
.warn-submit:hover:enabled {
  background: #ab2424;
}
.risk-alert-overlay {
  z-index: 120;
  background: #220b0b66;
}
.risk-alert-modal {
  width: min(580px, 92vw);
  border: 2px solid #dc3d3d;
  box-shadow: 0 24px 80px #480e0e45;
}
.risk-alert-head {
  background: #fef0f0;
  color: #b41d1d;
  border-bottom: 1px solid #f5c2c2;
}
.risk-alert-body {
  background: #fffafa;
}
.risk-alert-lead {
  color: #8f1d1d;
  font-weight: 600;
  margin-bottom: 12px;
}
.red-risk-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 9px;
}
.red-risk-list li {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 10px 12px;
  border-radius: 7px;
  background: #ffeaea;
  border: 1px solid #f4b4b4;
  color: #8c1919;
  font-size: 13px;
  line-height: 1.55;
}
.red-num {
  font-weight: 700;
  color: #c62222;
  flex-shrink: 0;
  font-variant-numeric: tabular-nums;
}
.risk-alert-foot {
  background: #fff5f5;
  border-top: 1px solid #f5cccc;
}
.danger-btn {
  background: #cc2929;
  border-color: #cc2929;
  min-width: 168px;
  font-variant-numeric: tabular-nums;
}
.danger-btn:hover:enabled {
  background: #ad1d1d;
}
@media (max-width: 820px) {
  .form-top,
  .targets {
    grid-template-columns: 1fr 1fr;
  }
}
</style>
