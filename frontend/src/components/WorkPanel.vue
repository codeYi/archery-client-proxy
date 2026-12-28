<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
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
  X,
} from '@lucide/vue'
import { api, message, type WorkAction, type WorkDetail, type WorkKind, type WorkPage } from '../bridge'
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
  { kind: 'changes', label: '变更记录' },
]
const kind = ref(props.start),
  page = ref(0),
  list = ref<WorkPage>(),
  detail = ref<WorkDetail>()
const loading = ref(false),
  busy = ref(false),
  error = ref(''),
  notice = ref(props.submitted ? '已提交变更工单 #' + props.submitted : '')
const action = ref<WorkAction>(),
  remark = ref('')
const labels = { approve: '通过', reject: '驳回', execute: '执行变更' }
let version = 0
async function load(target = kind.value, index = 0) {
  if (busy.value) return
  const seq = ++version
  kind.value = target
  page.value = index
  list.value = undefined
  detail.value = undefined
  action.value = undefined
  loading.value = true
  error.value = ''
  try {
    const result = await api().WorkPage(target, index, false)
    if (seq !== version) return
    if (!result.rows.length && index > 0) return load(target, index - 1)
    list.value = result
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
  try {
    const result = await api().WorkDetail(kind.value, page.value, key)
    if (seq === version) detail.value = result
  } catch (e) {
    if (seq === version) error.value = message(e)
  } finally {
    if (seq === version) loading.value = false
  }
}
function selectKind(target: WorkKind) {
  notice.value = ''
  load(target)
}
function refresh() {
  emit('refresh')
  notice.value = ''
  load(kind.value, page.value)
}
function back() {
  if (busy.value) return
  if (action.value) action.value = undefined
  else if (detail.value) {
    detail.value = undefined
    error.value = ''
  } else emit('close')
}
function key(e: KeyboardEvent) {
  if (e.key === 'Escape') back()
}
async function submit() {
  const op = action.value,
    shown = detail.value
  if (!op || !shown || busy.value || (op === 'reject' && !remark.value.trim())) return
  busy.value = true
  error.value = ''
  try {
    await api().ActOnWork(kind.value, page.value, shown, op, remark.value.trim(), true)
    notice.value =
      '工单 #' +
      shown.id +
      ' ' +
      (op === 'execute'
        ? props.demo
          ? '已模拟执行'
          : '已提交执行，请刷新查看结果'
        : op === 'approve'
          ? '已通过当前审批节点'
          : '已驳回')
  } catch (e) {
    // 可能已经到达服务端，要求重新读取状态后才能再次操作。
    error.value = message(e) + '。请刷新列表核对状态。'
  } finally {
    busy.value = false
    action.value = undefined
    detail.value = undefined
    emit('refresh')
  }
  if (!error.value) await load(kind.value, page.value)
  else list.value = undefined
}
onMounted(() => {
  load()
  window.addEventListener('keydown', key)
})
onBeforeUnmount(() => {
  version++
  window.removeEventListener('keydown', key)
})
</script>
<template>
  <div class="overlay work-overlay" @click.self="!busy && emit('close')">
    <section class="modal work-panel" role="dialog" aria-label="审批与变更" aria-modal="true">
      <header>
        <span class="row"><Bell />审批与变更<span v-if="demo" class="badge">离线演示</span></span>
        <button class="icon" title="关闭" :disabled="busy" @click="emit('close')"><X /></button>
      </header>
      <template v-if="!detail">
        <div class="strip">
          <button
            v-for="s in sections"
            :key="s.kind"
            :class="{ on: kind === s.kind }"
            @click="selectKind(s.kind)"
          >
            {{ s.label
            }}<span v-if="s.kind !== 'changes'" class="num">{{
              s.kind === kind && list ? list.total : counts[s.kind]
            }}</span>
          </button>
          <div class="grow"></div>
          <button title="刷新" aria-label="刷新" :disabled="loading" @click="refresh">
            <RotateCw :class="{ spin: loading }" />
          </button>
        </div>
        <div class="body grow">
          <div v-if="notice" class="success row" role="status"><CircleCheck />{{ notice }}</div>
          <div v-if="error" class="error">
            {{ error }} <button class="textbtn" @click="refresh">刷新</button>
          </div>
          <div v-if="loading" class="center"><LoaderCircle class="spin" />正在读取工单</div>
          <template v-else-if="list">
            <div class="row muted intro">
              {{ kind === 'changes' ? '当前账号可见的变更工单' : '等待我审批' }} · {{ list.total }} 条
              <div class="grow"></div>
              <button v-if="kind === 'changes'" class="textbtn" @click="emit('newChange')">
                新建变更
              </button>
            </div>
            <div class="empty" v-if="!list.rows.length">
              <Inbox />{{ kind === 'changes' ? '暂无变更记录' : '当前没有待审批的工单' }}
            </div>
            <button
              v-for="row in list.rows"
              :key="row.key"
              class="record"
              :class="{ highlight: kind === 'changes' && row.key === submitted }"
              @click="show(row.key)"
            >
              <span class="record-icon"><ClipboardList /></span>
              <span class="grow">
                <b class="truncate" :title="row.title">{{ row.title }}</b>
                <span class="muted truncate"
                  >{{ kind === 'changes' ? '#' + row.key + ' · ' : '' }}{{ row.owner }} ·
                  {{ row.group }}　{{ row.created }}</span
                >
              </span>
              <span
                class="state"
                :class="{ pending: row.status === '待审批', ready: row.status === '待执行' }"
                >{{ row.status }}</span
              >
              <ChevronRight />
            </button>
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
            <h3 class="grow">{{ detail.item.title }}</h3>
            <span class="state">{{ detail.item.status }}</span>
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
            <template v-if="detail.backup"
              ><dt>备份</dt>
              <dd>{{ detail.backup }}</dd></template
            >
            <template v-if="detail.flow"
              ><dt>审批流</dt>
              <dd>{{ detail.flow }}</dd></template
            >
            <template v-if="detail.lastOperation"
              ><dt>最近操作</dt>
              <dd>{{ detail.lastOperation }}</dd></template
            >
          </dl>
          <pre class="work-sql" v-if="detail.sql">{{ detail.sql }}</pre>
          <label v-if="detail.canReview && !action"
            >审批意见<textarea
              class="field"
              v-model="remark"
              maxlength="200"
              rows="3"
              placeholder="驳回时必填，最多 200 字"
            />
          </label>
          <div class="muted" v-if="!detail.canExecute && !detail.canReview">
            {{
              kind === 'changes' && detail.item.status === '待审批'
                ? '当前节点的审批人可在「SQL 待审」处理。'
                : '该工单当前无可用操作。'
            }}
          </div>
          <div v-if="action" class="confirm" :class="{ caution: action !== 'approve' }">
            <b>确认{{ labels[action] }}工单 #{{ detail.id }}？</b>
            <div v-if="action === 'execute'">
              {{
                demo ? '模拟执行，不修改样本数据。' : '将向 Archery 提交执行请求，可能修改目标数据库。'
              }}
            </div>
            <div v-else-if="remark.trim()">{{ remark }}</div>
            <div v-else>
              {{ kind === 'access' ? '流程通过后将授予以上查询权限。' : '通过当前节点后仍需单独执行。' }}
            </div>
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
        <footer v-else-if="detail.canReview">
          <span class="muted grow" v-if="!remark.trim()">请填写意见后驳回</span>
          <button class="ghost reject" :disabled="!remark.trim()" @click="action = 'reject'">
            <X />驳回
          </button>
          <button class="primary" @click="action = 'approve'"><Check />通过</button>
        </footer>
        <footer v-else-if="detail.canExecute">
          <button class="primary" @click="action = 'execute'"><Play />执行变更</button>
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
  width: min(560px, 90vw);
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
  margin-top: 26vh;
  color: var(--muted);
}
.empty svg {
  width: 36px;
  height: 36px;
  color: #9eb1cf;
}
.record {
  width: 100%;
  display: flex;
  align-items: center;
  gap: 12px;
  text-align: left;
  padding: 14px 8px;
  border-bottom: 1px solid #eef1f6;
}
.record:hover,
.highlight {
  background: #f4f8ff;
  border-radius: 8px;
}
.record-icon {
  width: 34px;
  height: 36px;
  border-radius: 8px;
  display: grid;
  place-items: center;
  background: #eef4ff;
  color: var(--blue);
}
.record .truncate {
  display: block;
}
.record b {
  font-size: 14px;
  margin-bottom: 4px;
  font-weight: 550;
}
.record > svg {
  color: #90a0b9;
}
.state {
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
.detail {
  overflow-wrap: anywhere;
  user-select: text;
}
.headline {
  margin: 20px 0 6px;
  font-size: 16px;
}
dl {
  display: grid;
  grid-template-columns: 74px 1fr;
  gap: 10px;
  margin: 22px 0;
}
dt {
  color: var(--muted);
}
dd {
  margin: 0;
}
.detail label,
.detail .confirm {
  display: block;
  margin-top: 20px;
}
textarea {
  margin-top: 8px;
  resize: vertical;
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
