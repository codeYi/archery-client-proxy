<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ArrowRight, CheckCircle2, FilePenLine, LoaderCircle, ShieldCheck, X } from '@lucide/vue'
import { api, message, type Change, type ChangeReview } from '../bridge'

const props = defineProps<{
  source: Pick<Change, 'sql' | 'database' | 'instance'> & { risk: string }
  demo: boolean
}>()
const emit = defineEmits<{ close: []; submitted: [id: string]; records: [] }>()
const req = reactive<Change>({
  sql: props.source.sql,
  instance: '',
  database: '',
  title: '',
  group: '',
  demandURL: '',
})
const groups = ref<string[]>([]),
  instances = ref<string[]>([]),
  databases = ref<string[]>([])
const error = ref(''),
  loading = ref(false),
  busy = ref(false),
  review = ref<ChangeReview>()
const valid = computed(() => Boolean(req.title.trim() && req.database && req.instance && req.group))
let version = 0
function choose(names: string[], preferred = '') {
  return preferred && names.includes(preferred) ? preferred : names.length === 1 ? names[0] : ''
}
async function load(level: 'group' | 'instance' | 'database') {
  const seq = ++version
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
      req.instance = choose(items, props.source.instance)
    }
    if (!req.instance) return
    const items = await client.ChangeDatabases(req.group, req.instance)
    if (seq !== version) return
    if (!items.length) throw new Error('该实例没有可用数据库')
    databases.value = items
    req.database =
      props.source.database && !items.includes(props.source.database)
        ? ''
        : choose(items, props.source.database)
  } catch (e) {
    if (seq === version) error.value = message(e)
  } finally {
    if (seq === version) loading.value = false
  }
}
function back() {
  if (busy.value) return
  if (review.value) {
    review.value = undefined
    error.value = ''
  } else emit('close')
}
function key(e: KeyboardEvent) {
  if (e.key === 'Escape') back()
}
onMounted(() => {
  load('group')
  window.addEventListener('keydown', key)
})
onBeforeUnmount(() => {
  version++
  window.removeEventListener('keydown', key)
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
async function submit() {
  if (!review.value || review.value.errors || busy.value) return
  busy.value = true
  error.value = ''
  try {
    const id = await api().SubmitChange({ ...req }, true)
    emit('submitted', id)
  } catch (e) {
    review.value = undefined
    error.value = message(e) + '。请先查看变更记录，核对后再决定是否重新提交。'
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="overlay" @click.self="!busy && emit('close')">
    <section role="dialog" class="modal change" aria-modal="true" aria-label="发起 SQL 变更">
      <header>
        <span class="row"
          ><FilePenLine />发起 SQL 变更 <span class="badge" v-if="demo">离线演示</span></span
        >
        <button class="icon" title="关闭" :disabled="busy" @click="emit('close')"><X /></button>
      </header>
      <div class="body">
        <fieldset v-if="!review" :disabled="busy">
          <label
            >工单标题<input
              class="field"
              v-model.trim="req.title"
              maxlength="50"
              placeholder="说明变更目的"
              autofocus
          /></label>
          <div class="targets">
            <label
              >资源组<select class="field" v-model="req.group" @change="load('instance')">
                <option value="" disabled>选择资源组</option>
                <option v-for="name in groups" :key="name">{{ name }}</option>
              </select></label
            >
            <label
              >可写实例<select
                class="field"
                :disabled="!instances.length"
                v-model="req.instance"
                @change="load('database')"
              >
                <option value="" disabled>选择实例</option>
                <option v-for="name in instances" :key="name">{{ name }}</option>
              </select></label
            >
            <label
              >目标库<select class="field" :disabled="!databases.length" v-model="req.database">
                <option value="" disabled>选择数据库</option>
                <option v-for="name in databases" :key="name">{{ name }}</option>
              </select></label
            >
          </div>
          <input
            class="field"
            v-model.trim="req.demandURL"
            maxlength="500"
            aria-label="需求链接"
            placeholder="需求链接（选填）"
          />
        </fieldset>
        <template v-else>
          <h3>{{ req.title }}</h3>
          <div class="row target">
            {{ req.group }} <ArrowRight /> {{ req.instance }} / {{ req.database }}
          </div>
          <div class="muted">审批流　{{ review.flow || '以 Archery 配置为准' }}</div>
        </template>
        <div
          v-if="
            req.instance &&
            source.instance &&
            (req.instance !== source.instance || (req.database && req.database !== source.database))
          "
          class="review warn"
        >
          编辑器当前连接为 {{ source.instance }} / {{ source.database }}，请核对变更目标。
        </div>
        <div class="sql-label row">
          变更 SQL <span class="grow"></span
          ><button class="textbtn" :disabled="busy" @click="emit('close')">返回编辑器修改</button>
        </div>
        <pre class="work-sql">{{ req.sql }}</pre>
        <div v-if="source.risk" class="review warn" role="alert">{{ source.risk }}</div>
        <div
          class="review"
          v-if="review"
          role="status"
          :class="{ warn: review.warnings, failed: review.errors }"
        >
          <b class="row"
            ><CheckCircle2 v-if="!review.errors" />{{
              demo ? '模拟预检' : review.errors ? '预检未通过' : '预检通过'
            }}
            · {{ review.errors }} 个错误，{{ review.warnings }} 个警告</b
          >
          <div v-if="review.affected > 0">预计影响 {{ review.affected }} 行</div>
          <div v-if="review.advice">{{ review.advice }}</div>
        </div>
        <div v-if="error" role="alert" class="error">
          {{ error }}
          <button class="textbtn" v-if="!databases.length" @click="load('group')">重新加载</button>
        </div>
        <div v-else-if="loading" class="muted row"><LoaderCircle class="spin" />正在加载变更目标</div>
        <div class="muted row" v-else>
          <ShieldCheck />{{
            demo ? '仅模拟工单流转，不修改数据。' : '提交时请求备份。审批通过后，需有权限的用户另行执行。'
          }}
        </div>
      </div>
      <footer>
        <button class="textbtn" :disabled="busy" @click="emit('records')">变更记录</button>
        <div class="grow"></div>
        <button class="ghost" :disabled="busy" @click="back">{{ review ? '修改工单' : '取消' }}</button>
        <button v-if="!review" class="primary" :disabled="busy || loading || !valid" @click="check">
          <LoaderCircle class="spin" v-if="busy" />SQL 预检
        </button>
        <button v-else-if="review.errors" class="primary" @click="emit('close')">返回编辑器</button>
        <button v-else class="primary" :disabled="busy" @click="submit">
          <LoaderCircle class="spin" v-if="busy" />{{
            review.warnings ? '确认警告并提交' : '确认提交工单'
          }}
        </button>
      </footer>
    </section>
  </div>
</template>
<style scoped>
fieldset {
  display: grid;
  gap: 15px;
  overflow-wrap: anywhere;
}
.change .body {
  overflow-wrap: anywhere;
}
.change .body > * + * {
  margin-top: 14px;
}
.targets {
  display: grid;
  grid-template-columns: 1fr 1.3fr 1fr;
  gap: 12px;
}
label {
  display: grid;
  gap: 6px;
  min-width: 0;
}
.target {
  font-weight: 600;
  color: var(--blue);
}
.change .work-sql {
  margin-top: 7px;
  max-height: 26vh;
}
.review {
  color: #126d5b;
  background: #edf9f5;
  border-radius: 7px;
  padding: 12px;
}
.review.warn {
  color: #946012;
  background: #fff7e5;
}
.review.failed {
  color: #a73636;
  background: #fff3f3;
}
</style>
