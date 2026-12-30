<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  BookOpen,
  Cable,
  ClipboardList,
  Copy,
  Database,
  LoaderCircle,
  Plug,
  Power,
  SlidersHorizontal,
  Unplug,
  X,
} from '@lucide/vue'
import { api, copyText, type MCPAction, type MCPSettings } from '../bridge'
import type { mcpStatus } from '../stores/mcp'
import MCPScopeEditor from './MCPScopeEditor.vue'
import ScreenWatermark from './ScreenWatermark.vue'

const props = defineProps<{
  service: ReturnType<typeof mcpStatus>
  instance: string
  database: string
  demo: boolean
  watermarkUser?: string
}>()
const emit = defineEmits<{ close: [] }>()
const { state, enabled, pending, busy, error, refreshError, refresh, update } = props.service
const tabs = [
  { label: '连接与配对', icon: Cable },
  { label: '访问范围', icon: Database },
  { label: '查询策略', icon: SlidersHorizontal },
  { label: '智能体规范', icon: BookOpen },
  { label: '调用记录', icon: ClipboardList },
]
const page = ref(0)
const scopeVisited = ref(false)
const dialog = ref<HTMLDialogElement>()
const body = ref<HTMLElement>()
const draft = ref<MCPSettings>()
const saved = ref('')
const dirty = computed(() => !!draft.value && JSON.stringify(draft.value) !== saved.value)
const locked = computed(() => busy.value || enabled.value)
const count = computed(() => draft.value?.scopes.reduce((n, scope) => n + scope.tables.length, 0) ?? 0)
const warning = computed(() => {
  const s = draft.value
  if (!s) return ''
  if (s.scopes.length > 64 || count.value > 2000) return '最多选择 64 个库，共 2000 张表。'
  if (!Number.isInteger(s.maxRows) || s.maxRows < 1 || s.maxRows > 500)
    return '查询行数须为 1 至 500 的整数。'
  return ''
})
const keyCommand = computed(() =>
  state.value?.config.includes('--mcp-stdio')
    ? '.\\ArcheryDesktop.exe --mcp-stdio --new-client | Out-String'
    : './archery-mcp --new-client',
)
const discard = ref(false)
const notice = ref('')
let noticeTimer: number
function inform(text: string) {
  notice.value = text
  window.clearTimeout(noticeTimer)
  noticeTimer = window.setTimeout(() => (notice.value = ''), 3000)
}
function reset() {
  if (!state.value) return
  saved.value = JSON.stringify(state.value.settings)
  draft.value = JSON.parse(saved.value)
  discard.value = false
  error.value = ''
}
watch(
  state,
  () => {
    if (!draft.value || (!dirty.value && saved.value !== JSON.stringify(state.value?.settings))) reset()
  },
  { immediate: true },
)
watch(page, (value) => {
  if (value === 1) scopeVisited.value = true
  if (body.value) body.value.scrollTop = 0
})
onMounted(() => {
  if (dialog.value?.showModal) dialog.value.showModal()
  else dialog.value?.setAttribute('open', '')
})
onBeforeUnmount(() => {
  window.clearTimeout(noticeTimer)
  dialog.value?.close?.()
})
function close() {
  if (busy.value) return
  if (dirty.value) discard.value = true
  else emit('close')
}
async function save() {
  const settings = draft.value
  if (!settings || !dirty.value || locked.value || warning.value) return
  if (await update(() => api().SaveMCPSettings(settings))) {
    reset()
    inform('设置已保存')
  }
}
async function toggle() {
  const start = !enabled.value
  if (start && (dirty.value || !count.value || warning.value)) return
  if (await update(() => api().SetMCPEnabled(start))) {
    page.value = 0
    inform(start ? '服务已启用，等待客户端配对' : '服务已停用，已清除连接和信任')
  }
}
function decide(id: string, action: MCPAction) {
  void update(() => api().DecideMCPClient(id, action))
}
async function copyConfig() {
  const config = state.value?.config
  if (!config) return
  const ok = await copyText(config, () => !!dialog.value && state.value?.config === config)
  if (dialog.value) inform(ok ? '已复制配置' : '复制失败，请手动选择配置文本')
}
</script>

<template>
  <dialog
    ref="dialog"
    class="modal mcp"
    aria-labelledby="mcp-title"
    @cancel.prevent="close"
    @keydown.esc.stop.prevent="close"
  >
    <ScreenWatermark v-if="watermarkUser" :user="watermarkUser" />
    <header>
      <div class="row grow" id="mcp-title">
        <Plug />MCP 服务
        <span v-if="state" class="badge" :class="{ off: !enabled }">{{
          enabled ? '● 运行中' : '● 未启用'
        }}</span>
        <span v-if="demo" class="muted">仅限演示数据</span>
      </div>
      <button
        :class="enabled ? 'ghost stop' : 'primary'"
        :disabled="!state || busy || (!enabled && (dirty || !count || !!warning))"
        @click="toggle"
      >
        <Power />{{ enabled ? '停用服务' : '启用服务' }}
      </button>
      <button class="icon" aria-label="关闭" :disabled="busy" @click="close"><X /></button>
    </header>
    <div class="strip">
      <button
        v-for="(tab, i) in tabs"
        :key="tab.label"
        class="row"
        :class="{ on: page === i }"
        :aria-pressed="page === i"
        @click="page = i"
      >
        <component :is="tab.icon" />{{ tab.label }}
        <span v-if="!i && pending" class="badge">{{ pending }}</span>
      </button>
    </div>
    <div v-if="refreshError" class="row error" role="alert">
      <span class="grow">读取服务状态失败。{{ refreshError }}</span>
      <button class="ghost" @click="refresh">重试</button>
    </div>
    <div v-if="!state || !draft" class="center grow">
      <template v-if="!refreshError"><LoaderCircle class="spin" />正在读取服务设置…</template>
    </div>
    <div v-else ref="body" class="body grow">
      <template v-if="page === 0">
        <div class="row">
          <strong>客户端配对</strong>
          <span class="muted grow"
            >{{ state.clients.length }} / {{ state.settings.maxClients }} 个连接</span
          >
          <span class="muted">请核对配对码，只允许自己发起的请求。</span>
        </div>
        <div class="clients">
          <div v-if="!state.clients.length" class="center">
            <Unplug />{{ enabled ? '等待客户端调用 agent_readme' : '启用后可在这里确认连接' }}
          </div>
          <div v-for="c in state.clients" :key="c.id" class="row client">
            <div class="grow">
              <span v-if="c.paired" class="badge">已连接</span>
              <template v-else
                >配对码 <b class="code">{{ c.code }}</b></template
              >
              <span class="muted" v-if="c.expires">　有效至 {{ c.expires }}</span>
              <div class="muted fingerprint">
                {{ c.fingerprint ? '公钥指纹 ' + c.fingerprint : '临时连接' }}
              </div>
            </div>
            <button v-if="c.paired" class="ghost" :disabled="busy" @click="decide(c.id, 'disconnect')">
              断开连接
            </button>
            <template v-else>
              <button class="ghost" :disabled="busy" @click="decide(c.id, 'deny')">拒绝</button>
              <button v-if="c.fingerprint" class="ghost" :disabled="busy" @click="decide(c.id, 'trust')">
                信任至退出
              </button>
              <button class="primary" :disabled="busy" @click="decide(c.id, 'allow')">允许本次</button>
            </template>
          </div>
        </div>
        <div class="row">
          <strong>连接策略</strong>
          <span class="muted">停用服务或退出登录后，所有连接和临时信任都会清除。</span>
        </div>
        <fieldset :disabled="locked" class="limits">
          <label class="row"
            >配对码有效期
            <select class="field grow" v-model.number="draft.pairMinutes">
              <option v-for="n in 10" :key="n" :value="n">{{ n }} 分钟</option>
            </select>
          </label>
          <label class="row"
            >空闲断开时间
            <select class="field grow" v-model.number="draft.idleMinutes">
              <option v-for="n in 48" :key="n" :value="n * 5">{{ n * 5 }} 分钟</option>
            </select>
          </label>
          <label class="row"
            >最大连接数量
            <select class="field grow" v-model.number="draft.maxClients">
              <option v-for="n in 16" :key="n" :value="n">{{ n }} 个</option>
            </select>
          </label>
        </fieldset>
        <div class="row config-heading">
          <strong>Codex 本机连接</strong><span class="muted grow">stdio</span>
          <button class="ghost" :disabled="!state.config" @click="copyConfig"><Copy />复制配置</button>
        </div>
        <div class="instructions">
          <pre>{{ state.config }}</pre>
          <ol>
            <li>将配置写入 Codex 的 <code>config.toml</code>，重新加载 MCP。</li>
            <li>在<button class="textbtn" @click="page = 1">访问范围</button>中选表，保存并启用服务。</li>
            <li>
              让客户端调用 <code>agent_readme</code>，核对配对码并批准。查询生产环境前须确认完整实例名。
            </li>
          </ol>
        </div>
        <div class="tip">
          <b>可选 · 复用信任</b>
          <div>
            在上述程序所在目录{{ state.config.includes('--mcp-stdio') ? '用 PowerShell' : '' }}运行
            <code>{{ keyCommand }}</code
            >，为每个客户端单独生成密钥。仅在该客户端配置
            <code>ARCHERY_MCP_CLIENT_KEY</code>，请勿交给模型、提交到仓库或设为全局环境变量。
          </div>
          <div>
            首次配对时核对公钥指纹，再选择“信任至退出”。每个新连接仍需读取 <code>agent_readme</code>。
          </div>
        </div>
      </template>
      <div v-if="scopeVisited" v-show="page === 1">
        <MCPScopeEditor
          v-model="draft.scopes"
          :initial-instance="instance"
          :initial-database="database"
          :demo="demo"
          :locked="locked"
        />
      </div>
      <fieldset v-if="page === 2" :disabled="locked">
        <h3>只读查询</h3>
        <p class="muted">智能体只能查询已开放并通过授权核实的表。禁止写入、导出和跨库查询。</p>
        <label class="row"
          >每次最多返回
          <input
            class="field rows"
            type="number"
            v-model.number="draft.maxRows"
            min="1"
            max="500"
            required
          />
          行 <span class="muted">可设 1 至 500 行，同时受 Archery 授权上限约束。</span>
        </label>
        <label class="row details">
          <input type="checkbox" v-model="draft.allowDetails" />
          允许查重工具 <code>find_duplicates</code> 返回指定字段的重复明细
        </label>
        <div class="tip">
          <b>查询前先核对目标</b>
          <div>
            仅当用户明确指定 TEST 且实例唯一时，智能体可自动选择测试实例。生产环境需要用户确认完整实例名。
          </div>
          <div>
            单表查询应列出所需字段并指定 WHERE 条件。可先用 validate_sql 核对语句，再调用 query_sql。
          </div>
        </div>
      </fieldset>
      <fieldset v-if="page === 3" :disabled="locked">
        <label>
          <strong>补充业务规范</strong>
          <p class="muted">
            内容会通过 agent_readme 发给已配对的客户端。请勿填写个人信息或密钥。业务说明无法扩大访问范围。
          </p>
          <textarea
            v-model="draft.rules"
            class="field"
            maxlength="4000"
            rows="12"
            placeholder="例如，统计订单金额时排除已取消订单，并向用户确认时间范围。"
          ></textarea>
        </label>
        <div class="muted length">{{ draft.rules?.length ?? 0 }} / 4000</div>
      </fieldset>
      <template v-if="page === 4">
        <strong>最近的工具调用</strong>
        <p class="muted">仅显示调用时间、工具、目标与状态，省略 SQL 和返回内容。</p>
        <div class="center" v-if="!state.logs.length"><ClipboardList />暂无调用记录</div>
        <table v-else>
          <thead>
            <tr>
              <th>时间</th>
              <th>工具</th>
              <th>实例 / 库</th>
              <th>状态</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(log, i) in state.logs" :key="i">
              <td>{{ log.time }}</td>
              <td>{{ log.tool }}</td>
              <td>{{ [log.instance, log.database].filter(Boolean).join(' / ') || '—' }}</td>
              <td>{{ log.status }}</td>
            </tr>
          </tbody>
        </table>
      </template>
    </div>
    <div v-if="error || warning" class="error" role="alert">{{ warning || error }}</div>
    <footer v-if="discard && dirty">
      <strong class="grow">还有未保存的更改，确定放弃吗？</strong>
      <button class="ghost" @click="discard = false">继续编辑</button>
      <button class="primary" @click="emit('close')">放弃并关闭</button>
    </footer>
    <footer v-else-if="draft">
      <span class="grow muted" role="status">
        <template v-if="notice">{{ notice }}</template>
        <template v-else>
          已选 {{ draft.scopes.length }} 个库，{{ count }} 张表
          <template v-if="enabled"> · 停用服务后可修改设置</template>
          <template v-else-if="!count">
            · <button class="textbtn" @click="page = 1">前往选择库表</button></template
          >
          <template v-else-if="dirty"> · 保存设置后可启用服务</template>
        </template>
      </span>
      <button class="ghost" :disabled="locked || !dirty" @click="reset">撤销更改</button>
      <button class="primary" :disabled="locked || !dirty || !!warning" @click="save">保存设置</button>
    </footer>
  </dialog>
</template>

<style scoped>
.mcp {
  position: fixed;
  inset: 0;
  margin: auto;
  padding: 0;
  width: min(920px, 94vw);
  height: min(690px, 90vh);
  max-height: 90vh;
  color: var(--ink);
  outline-color: #82aafa;
}
.mcp:not([open]) {
  display: none;
}
.mcp::backdrop {
  background: #0d1f4055;
}
.mcp > :not(.body) {
  flex-shrink: 0;
}
.mcp > .error {
  margin: 6px 22px;
  max-height: 14vh;
  overflow: auto;
}
.body {
  min-height: 0;
  padding-block: 15px;
}
.strip {
  gap: 26px;
  overflow: auto;
}
.strip button {
  white-space: nowrap;
  gap: 6px;
}
header .grow svg,
.code {
  color: var(--blue);
}
.off {
  background: #f2f4f8;
  color: var(--muted);
}
.stop {
  color: #b32835;
}
strong {
  font-size: 14px;
}
.clients,
pre {
  margin: 10px 0 18px;
  border: 1px solid var(--line);
  border-radius: 8px;
}
.clients .center {
  padding: 15px;
}
.client {
  padding: 12px 14px;
}
.client + .client {
  border-top: 1px solid var(--line);
}
.fingerprint {
  overflow-wrap: anywhere;
  margin-top: 4px;
}
.code {
  letter-spacing: 2px;
  font-size: 16px;
}
.limits {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 24px;
  margin: 10px 0 14px;
}
.limits select {
  min-height: 28px;
  padding: 2px 5px;
}
.config-heading {
  padding-top: 12px;
  border-top: 1px solid var(--line);
}
.instructions {
  display: grid;
  grid-template-columns: 46% 1fr;
  gap: 16px;
  margin: 10px 0;
}
pre,
code,
.code {
  font-family: 'SFMono-Regular', Consolas, monospace;
  user-select: text;
  -webkit-user-select: text;
}
pre {
  background: var(--light);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  margin: 0;
  padding: 12px;
  line-height: 1.6;
}
ol {
  margin: auto 0;
  padding-left: 20px;
  line-height: 1.9;
  color: #536684;
}
li::marker {
  color: var(--blue);
}
.tip {
  background: #f4f8ff;
  color: #425f87;
  padding: 12px 16px;
  font-size: 12px;
  line-height: 1.7;
  border-radius: 7px;
}
.tip b {
  font-size: 13px;
}
.rows {
  width: 86px;
}
.details {
  margin: 20px 0;
}
textarea {
  resize: vertical;
}
.length {
  text-align: right;
}
table {
  width: 100%;
  border-collapse: collapse;
  table-layout: fixed;
  font-size: 12px;
}
th,
td {
  text-align: left;
  border-bottom: 1px solid var(--line);
  padding: 10px 8px;
  overflow-wrap: anywhere;
}
th {
  background: var(--light);
}
@media (max-width: 740px) {
  .instructions,
  .limits {
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
  }
}
</style>
