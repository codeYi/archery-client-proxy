<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Database, LoaderCircle, RotateCw, Search, X } from '@lucide/vue'
import type { MCPScope } from '../bridge'
import { mcpCatalog } from '../stores/mcp'

const props = defineProps<{
  initialInstance: string
  initialDatabase: string
  demo: boolean
  locked: boolean
}>()
const scopes = defineModel<MCPScope[]>({ required: true })
const { instance, database, instances, databases, tables, loading, error, load } = mcpCatalog()
const search = ref('')
const current = computed(() =>
  scopes.value.find((s) => s.instance === instance.value && s.database === database.value),
)
const selected = computed(() => new Set(current.value?.tables))
const matches = computed(() => {
  const term = search.value.trim().toLowerCase()
  return tables.value.filter((name) => name.toLowerCase().includes(term))
})
const environment = ref('')
const production = computed(() => /(^|[^a-z0-9])prod(uction)?([^a-z0-9]|$)|生产/i.test(instance.value))
const knownEnvironment = computed(
  () => scopes.value.find((s) => s.instance === instance.value)?.environment,
)
watch(
  [instance, knownEnvironment],
  () => {
    environment.value = knownEnvironment.value || (props.demo && !production.value ? 'TEST' : '')
  },
  { flush: 'sync' },
)
watch([instance, database], () => (search.value = ''))
onMounted(() => {
  const first = scopes.value[0]
  void load(first?.instance ?? props.initialInstance, first?.database ?? props.initialDatabase)
})
function setEnvironment(value: string) {
  environment.value = value
  for (const item of scopes.value) {
    if (item.instance === instance.value) item.environment = value
  }
}
function remove(scope: MCPScope) {
  scopes.value = scopes.value.filter((s) => s !== scope)
}
function toggle(table: string) {
  if (props.locked || !environment.value || !database.value || !tables.value.includes(table)) return
  const target = current.value
  if (!target) {
    scopes.value.push({
      instance: instance.value,
      database: database.value,
      environment: environment.value,
      tables: [table],
      note: '',
    })
  } else if (!selected.value.has(table)) target.tables.push(table)
  else if (target.tables.length === 1) remove(target)
  else target.tables = target.tables.filter((name) => name !== table)
}
</script>

<template>
  <div class="row heading">
    <strong>可访问的库表</strong>
    <span class="muted grow">仅开放勾选的表，使用时还需核实当前账号的直接查询授权。</span>
    <button class="textbtn" :disabled="loading" @click="load(instance, database, true)">
      <RotateCw />刷新目录
    </button>
  </div>
  <div class="columns">
    <section>
      <div class="row">
        <label class="grow"
          >实例
          <select
            class="field"
            :value="instance"
            @change="load(($event.target as HTMLSelectElement).value)"
          >
            <option value="" disabled>选择实例</option>
            <option v-for="name in instances" :key="name" :value="name">{{ name }}</option>
          </select>
        </label>
        <label
          >实例环境
          <select
            class="field"
            :disabled="locked || !instance"
            :value="environment"
            @change="setEnvironment(($event.target as HTMLSelectElement).value)"
          >
            <option value="" disabled>请确认环境</option>
            <option
              v-for="env in ['TEST', 'UAT', 'DEV', 'PROD']"
              :key="env"
              :disabled="production && env !== 'PROD'"
            >
              {{ env }}
            </option>
          </select>
        </label>
      </div>
      <label
        >数据库
        <select
          class="field"
          :disabled="!databases.length"
          :value="database"
          @change="load(instance, ($event.target as HTMLSelectElement).value)"
        >
          <option value="" disabled>选择数据库</option>
          <option v-for="name in databases" :key="name" :value="name">{{ name }}</option>
        </select>
      </label>
      <div class="control-search">
        <Search />
        <input v-model="search" placeholder="搜索当前库的表" aria-label="搜索当前库的表" />
        <button v-if="search" class="icon" title="清空搜索" @click="search = ''"><X /></button>
      </div>
      <div class="tables">
        <div v-if="loading" class="center"><LoaderCircle class="spin" />正在读取目录…</div>
        <div v-else-if="error" class="error" role="alert">{{ error }}</div>
        <div v-else-if="!database || !environment" class="center">请先选择实例、环境和数据库</div>
        <div v-else-if="!matches.length" class="center">没有匹配的表</div>
        <template v-else>
          <label v-for="name in matches" :key="name" class="row">
            <input
              type="checkbox"
              :checked="selected.has(name)"
              :disabled="locked"
              @change="toggle(name)"
            />
            <span class="truncate" :title="name">{{ name }}</span>
          </label>
        </template>
      </div>
    </section>
    <section>
      <strong>已选范围</strong>
      <div class="chosen">
        <div v-if="!scopes.length" class="center">尚未勾选任何表</div>
        <article
          v-for="s in scopes"
          :key="JSON.stringify([s.instance, s.database])"
          :class="{ active: s === current }"
        >
          <div class="row">
            <button class="grow" title="定位到此库" @click="load(s.instance, s.database)">
              <span class="muted">{{ s.environment }} · {{ s.instance }}</span>
              <b class="row"><Database />{{ s.database }} · {{ s.tables.length }} 张表</b>
            </button>
            <button v-if="!locked" class="icon" :title="'移除 ' + s.database" @click="remove(s)">
              <X />
            </button>
          </div>
          <details>
            <summary>查看表名</summary>
            <div>{{ s.tables.join('、') }}</div>
          </details>
        </article>
      </div>
      <label v-if="current"
        >当前库说明 <span class="muted">会发给智能体，请勿填写密钥或个人信息。</span>
        <textarea
          class="field"
          v-model="current.note"
          :disabled="locked"
          rows="3"
          maxlength="500"
          placeholder="可选，说明业务用途、字段或统计口径"
        ></textarea>
      </label>
      <span v-else class="muted">勾选后可为每个库补充业务说明。同一实例下的库共用环境设置。</span>
    </section>
  </div>
</template>

<style scoped>
.heading {
  margin-bottom: 10px;
}
.columns {
  display: grid;
  grid-template-columns: minmax(0, 1.1fr) minmax(0, 1fr);
  gap: 20px;
}
section {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-width: 0;
}
.field {
  margin-top: 4px;
}
.tables,
.chosen {
  border: 1px solid var(--line);
  border-radius: 7px;
  overflow: auto;
  height: clamp(130px, 26vh, 260px);
}
.chosen {
  flex: 1;
  min-height: 160px;
}
.tables label {
  padding: 7px 10px;
  cursor: pointer;
}
.tables label:hover {
  background: var(--light);
}
input[type='checkbox'] {
  accent-color: var(--blue);
  flex-shrink: 0;
}
article {
  padding: 9px 12px;
  overflow-wrap: anywhere;
}
article + article {
  border-top: 1px solid var(--line);
}
article.active {
  background: #f0f5ff;
}
button.grow {
  text-align: left;
  color: var(--blue);
}
details {
  color: var(--muted);
  margin-top: 4px;
  font-size: 12px;
}
summary {
  cursor: pointer;
}
textarea {
  resize: vertical;
}
@media (max-width: 700px) {
  .columns {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
