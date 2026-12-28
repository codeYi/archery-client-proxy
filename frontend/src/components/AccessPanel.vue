<script setup lang="ts">
import { computed, ref, reactive, watch, onMounted, onBeforeUnmount } from 'vue'
import { X, RotateCw, LoaderCircle, ShieldCheck } from '@lucide/vue'
import { api, message, type Grant, type Application, type ApplicationReceipt } from '../bridge'
import { useApplicationTargets, type TargetChange } from '../stores/applicationTargets'
import type { ApplicationSource } from '../stores/tabs'
import ApplicationLink from './ApplicationLink.vue'
import ApplicationDetail from './ApplicationDetail.vue'
const props = defineProps<{
  source: ApplicationSource
  demo: boolean
  denied: boolean
  startOnForm: boolean
}>()
const emit = defineEmits<{ close: []; submitted: [] }>()
const sections = ['申请权限', '申请记录', '已有权限']
const mode = ref(props.startOnForm ? 0 : 1),
  reading = ref(false),
  submitting = ref(false),
  confirming = ref(false)
const rows = ref<Grant[]>([])
const selected = ref<Grant>()
const error = ref(''),
  receipt = ref<ApplicationReceipt>(),
  scope = ref<'db' | 'table'>('table')
function day(offset: number) {
  const d = new Date()
  d.setDate(d.getDate() + offset)
  return [
    d.getFullYear(),
    String(d.getMonth() + 1).padStart(2, '0'),
    String(d.getDate()).padStart(2, '0'),
  ].join('-')
}
const req = reactive<Application>({
  instance: '',
  database: '',
  table: '',
  group: '',
  limit: 1000,
  expires: day(7),
  title: '',
})
const { groups, candidates, instances, dbs, tables, phase, validTarget, failed, hint, update, stop } =
  useApplicationTargets(req, scope, props.source)
const loading = computed(() => (mode.value === 0 ? !!phase.value : reading.value))
const submitted = computed(() => {
  const url = receipt.value?.detailURL
  if (!url || mode.value !== 1 || loading.value || error.value) return
  const matches = rows.value.filter((row) => row.detailURL === url)
  if (matches.length === 1) return matches[0]
})
const valid = computed(
  () =>
    validTarget.value &&
    req.title.trim() &&
    req.expires >= day(0) &&
    req.limit > 0 &&
    Number.isInteger(req.limit),
)
let version = 0
async function load() {
  const seq = ++version
  selected.value = undefined
  error.value = ''
  confirming.value = false
  if (mode.value === 0) return update()
  stop()
  reading.value = true
  try {
    const result = await (mode.value === 1 ? api().Applications() : api().Privileges())
    if (seq === version) rows.value = result ?? []
  } catch (e) {
    if (seq === version) {
      error.value = mode.value === 1 ? '申请记录读取失败，请刷新记录。' + message(e) : message(e)
    }
  } finally {
    if (seq === version) reading.value = false
  }
}
function escape(e: KeyboardEvent) {
  if (e.key === 'Escape' && !submitting.value) {
    if (selected.value) selected.value = undefined
    else if (confirming.value) confirming.value = false
    else emit('close')
  }
}
onMounted(() => {
  load()
  window.addEventListener('keydown', escape)
})
onBeforeUnmount(() => {
  version++
  stop()
  window.removeEventListener('keydown', escape)
})
watch(mode, load, { flush: 'sync' })
function change(source: TargetChange) {
  confirming.value = false
  error.value = ''
  update(source)
}
async function submit() {
  if (mode.value !== 0 || !valid.value || loading.value || submitting.value) return
  if (!confirming.value) {
    confirming.value = true
    return
  }
  submitting.value = true
  receipt.value = undefined
  error.value = ''
  try {
    const result = await api().Apply(
      { ...req, title: req.title.trim(), table: scope.value === 'db' ? '' : req.table },
      true,
    )
    emit('submitted')
    // 回执仅取自本次提交。记录列表可能包含其他用户的申请，不能用第一条推断详情。
    receipt.value = result ?? { detailURL: '', listURL: '' }
    req.title = ''
    mode.value = 1
  } catch (e) {
    error.value = message(e) + '。若提交结果不确定，请先查看申请记录再决定是否重试。'
  } finally {
    confirming.value = false
    submitting.value = false
  }
}
</script>
<template>
  <div class="overlay" @click.self="!submitting && emit('close')">
    <section class="modal access" role="dialog" aria-modal="true" aria-label="查询权限">
      <header>
        <span class="row"><ShieldCheck />查询权限</span
        ><button class="icon" :disabled="submitting" @click="emit('close')" title="关闭"><X /></button>
      </header>
      <div class="strip">
        <button
          v-for="(item, i) in sections"
          :key="item"
          :class="{ on: mode === i }"
          :disabled="submitting"
          @click="selected = undefined; mode = i"
        >
          {{ item }}
        </button>
        <div class="grow"></div>
        <button v-if="!selected" title="刷新" :disabled="loading || submitting" @click="load">
          <RotateCw :class="{ spin: loading }" />
        </button>
      </div>
      <ApplicationDetail
        v-if="selected"
        :row="selected"
        @back="selected = undefined"
        @status="(status) => { if (selected) selected.status = status }"
      />
      <div v-else :key="mode" class="body">
        <div class="ok" v-if="mode === 1 && receipt" role="status">
          <b>{{ demo ? '模拟申请已提交，未发送真实请求。' : '申请已提交。' }}</b>
          <button v-if="submitted" class="textbtn" @click="selected = submitted">查看本次申请</button>
          <span v-else-if="!loading && !error">请在申请记录中核对本次申请，或刷新列表。</span>
          <span v-if="demo">链接仅为示例。</span>
          <ApplicationLink
            v-if="receipt.detailURL || receipt.listURL"
            :url="receipt.detailURL || receipt.listURL"
            :kind="receipt.detailURL ? 'detail' : 'list'"
          />
        </div>
        <div v-if="error" class="error">{{ error }}</div>
        <template v-if="mode === 0">
          <p v-if="denied && source.table" class="target-hint">
            原查询目标为 {{ source.instance }} / {{ source.database }} / {{ source.table }}
          </p>
          <p v-else-if="denied" class="warn">无法确定缺少权限的具体表，请核对要申请的数据库和数据表。</p>
          <div v-if="hint" :class="failed ? 'error' : 'target-hint'" role="status">{{ hint }}</div>
          <fieldset :disabled="submitting" class="form" @input="confirming = false">
            <label
              >资源组<select
                v-model="req.group"
                :disabled="!groups.length"
                class="field"
                @change="change('group')"
              >
                <option value="" disabled>请选择资源组</option>
                <option v-for="g in groups" :key="g" :value="g">
                  {{ g }}{{ candidates.includes(g) ? '（匹配当前实例）' : '' }}
                </option>
              </select></label
            >
            <label
              >实例<select
                v-model="req.instance"
                :disabled="!instances.length"
                class="field"
                @change="change('instance')"
              >
                <option value="" disabled>{{ req.group ? '请选择实例' : '请先选择资源组' }}</option>
                <option v-for="i in instances" :key="i">{{ i }}</option>
              </select></label
            >
            <label
              >数据库<select
                v-model="req.database"
                :disabled="!dbs.length"
                class="field"
                @change="change('database')"
              >
                <option value="" disabled>{{ req.instance ? '请选择数据库' : '请先选择实例' }}</option>
                <option v-for="d in dbs" :key="d">{{ d }}</option>
              </select></label
            >
            <label
              >授权范围<select
                v-model="scope"
                :disabled="!req.instance || !!phase"
                class="field"
                @change="change('scope')"
              >
                <option value="table">指定数据表</option>
                <option value="db">整个数据库</option>
              </select></label
            >
            <label v-if="scope === 'table'" class="full"
              >数据表<select v-model="req.table" :disabled="!tables.length" class="field">
                <option value="" disabled>{{ req.database ? '请选择数据表' : '请先选择数据库' }}</option>
                <option v-for="t in tables" :key="t">{{ t }}</option>
              </select></label
            >
            <label>有效期至<input v-model="req.expires" class="field" type="date" :min="day(0)" /></label>
            <label
              >申请行数<input v-model.number="req.limit" class="field" type="number" min="1" step="1"
            /></label>
            <label class="full"
              >申请原因<input
                v-model="req.title"
                class="field"
                maxlength="100"
                placeholder="请说明使用目的，作为申请标题"
            /></label>
          </fieldset>
          <p v-if="confirming" class="warn">
            确认{{ demo ? '模拟提交' : '向 Archery 提交' }} {{ req.group }} / {{ req.instance }} /
            {{ req.database }} / {{ scope === 'db' ? '全库' : req.table }} 的查询申请？{{
              demo ? '' : '提交后将进入服务端审批流程。'
            }}
          </p>
        </template>
        <template v-else>
          <p class="muted">
            显示当前账号可见的最近 100 条记录，包含角色授权范围内的其他用户。
            <span v-if="demo && mode === 1 && !receipt">演示链接仅为示例。</span>
          </p>
          <div v-if="loading" class="center"><LoaderCircle class="spin" />正在读取</div>
          <template v-else-if="!error">
            <table v-if="rows.length">
              <thead>
                <tr>
                  <th>用户 / 实例</th>
                  <th>范围与用途</th>
                  <th>行数</th>
                  <th>有效期至</th>
                  <th>状态</th>
                  <th v-if="mode === 1">申请详情</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(r, i) in rows" :key="i">
                  <td>
                    {{ r.owner || '—' }}<br /><small>{{ r.instance }}</small>
                  </td>
                  <td>
                    {{ r.database }} · {{ r.table || '全库' }}<br /><small>{{ r.title }}</small>
                  </td>
                  <td>{{ r.limit }}</td>
                  <td>{{ r.expires }}</td>
                  <td>{{ r.status }}</td>
                  <td v-if="mode === 1">
                    <button class="textbtn" @click="selected = r">查看详情</button>
                    <ApplicationLink
                      v-if="r.detailURL"
                      :key="r.detailURL"
                      :url="r.detailURL"
                      kind="record"
                    />
                  </td>
                </tr>
              </tbody>
            </table>
            <div v-else class="center">暂无记录</div>
          </template>
        </template>
      </div>
      <footer v-if="mode === 0">
        <span class="muted grow">{{
          demo ? '仅在本次演示会话中生效' : '仅提交查询权限申请'
        }}</span><button
          class="ghost"
          :disabled="submitting"
          @click="confirming ? (confirming = false) : emit('close')"
        >
          {{ confirming ? '返回修改' : '取消' }}</button
        ><button class="primary" :disabled="!valid || loading || submitting" @click="submit">
          {{ submitting ? '提交中…' : confirming ? '确认提交' : '核对申请' }}
        </button>
      </footer>
    </section>
  </div>
</template>
<style scoped>
.access {
  width: min(780px, 92vw);
  min-height: 395px;
}
.body {
  flex: 1;
}
.form {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 20px;
}
.field:disabled {
  color: var(--muted);
  background: #f6f8fc;
  cursor: not-allowed;
}
.target-hint {
  color: #355480;
  margin-bottom: 12px;
  overflow-wrap: anywhere;
}
.field {
  margin-top: 5px;
}
.full {
  grid-column: 1/-1;
}
.warn,
.ok,
.error {
  padding: 10px 12px;
  border-radius: 6px;
  margin-bottom: 14px;
}
.warn {
  background: #fff7e6;
  color: #8b560c;
  overflow-wrap: anywhere;
}
.ok {
  background: #eaf9f2;
  color: #176953;
}
.ok .application-link {
  margin-top: 6px;
}
.ok button {
  margin: 0 8px;
}
.form + .warn {
  margin: 16px 0 0;
}
table {
  width: 100%;
  border-collapse: collapse;
}
th,
td {
  text-align: left;
  border-bottom: 1px solid var(--line);
  padding: 10px 9px;
  overflow-wrap: anywhere;
  max-width: 240px;
}
th {
  white-space: nowrap;
  background: #f6f8fc;
  color: #5f708a;
  font-weight: 550;
}
td:nth-child(n + 3) {
  white-space: nowrap;
}
small {
  color: var(--muted);
}
</style>
