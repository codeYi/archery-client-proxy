<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  RotateCw,
  SlidersHorizontal,
  Server,
  ChevronDown,
  Search,
  X,
  LoaderCircle,
  SearchX,
  ChevronRight,
  Database,
  Table2,
  TableProperties,
  Columns3,
  KeyRound,
  FileUp,
  CircleHelp,
} from '@lucide/vue'
import { quote, type useCatalog } from '../stores/catalog'
import type { Tab } from '../stores/tabs'
const props = defineProps<{
  catalog: ReturnType<typeof useCatalog>
  tab: Tab
}>()
const emit = defineEmits<{
  reload: []
  preferences: []
  count: [db: string]
  instance: [s: string]
  choose: [db: string]
  preview: [db: string, t: string]
  info: [t: string, db: string]
  insert: [text: string]
  apply: []
  deploy: []
}>()
const { instance, instances, tree, list, tablesOnly, open, expand, busy, refreshing, filter } =
  props.catalog
const { allDatabases, preferences, preferencesReady, loadError } = props.catalog
const { accessFilter, accessLoading, accessStatus, readAccess } = props.catalog
const showHelp = ref(false)
const filtered = computed(() => !!filter.value.trim() || accessFilter.value !== 'all')
const countLabel = computed(() => (accessFilter.value !== 'all' || tablesOnly.value ? '匹配' : '显示'))
function countTitle(db: (typeof tree.value)[number]) {
  const value = db.check?.value
  const source = value
    ? '上次核对有 ' + value.tables + ' 张表、' + value.views + ' 个视图'
    : '目录中有 ' + db.listed + ' 个表和视图'
  const matches = filtered.value
    ? (accessFilter.value !== 'all' ? '筛选后显示 ' : tablesOnly.value ? '表名匹配 ' : '搜索后显示 ') +
      db.tables.length +
      ' 项。'
    : ''
  return matches + source + '。点击查看统计或核对表数'
}
</script>
<template>
  <aside>
    <div class="tree-tools">
      <div class="row">
        <strong class="grow">数据库对象</strong>
        <button
          class="icon preference-toggle"
          title="数据库显示偏好"
          aria-label="数据库显示偏好"
          :class="{ active: preferences != null }"
          :disabled="!instance || refreshing || busy()"
          @click="emit('preferences')"
        >
          <SlidersHorizontal />
          <span v-if="preferences == null">偏好</span>
          <span v-if="preferencesReady && preferences !== null">
            {{ list().length }}/{{ allDatabases.length }}
          </span>
        </button>
        <button title="刷新实例与对象" class="icon" @click="emit('reload')" :disabled="refreshing">
          <RotateCw :class="{ spin: refreshing }" />
        </button>
      </div>
      <div class="select-box">
        <Server /><select
          :disabled="refreshing"
          :value="instance"
          @change="emit('instance', ($event.target as HTMLSelectElement).value)"
          aria-label="实例"
        >
          <option v-if="!instances.length" disabled value="">暂无 MySQL 实例</option>
          <option v-for="s in instances" :key="s">{{ s }}</option></select
        ><ChevronDown />
      </div>
      <div class="control-search">
        <Search /><input
          v-model="filter"
          :placeholder="tablesOnly ? '搜索已加载的表名' : '搜索库、表、字段'"
          aria-label="搜索已加载的库、表、字段"
        /><button v-if="filter" class="icon" title="清空" @click="filter = ''">
          <X />
        </button>
        <button
          class="tables-only"
          :aria-pressed="tablesOnly"
          title="只按已加载的表名和视图名搜索，忽略库名及字段名"
          @click="tablesOnly = !tablesOnly"
        >
          仅表名
        </button>
      </div>
      <div class="row access-filter">
        <label for="tree-access-filter">查询权限</label>
        <div class="select-box grow">
          <select id="tree-access-filter" v-model="accessFilter" title="按查询权限筛选库及已加载的表和视图">
            <option value="all">全部</option>
            <option value="granted">已授权</option>
            <option value="denied">未授权</option>
            <option value="missing">未列出</option>
            <option value="unknown">待核实</option>
          </select>
          <ChevronDown />
        </div>
        <button
          class="icon explain"
          title="手动读取查询授权记录"
          aria-label="同步授权"
          :disabled="accessLoading || refreshing"
          @click="readAccess"
        >
          <RotateCw :class="{ spin: accessLoading }" />{{ accessLoading ? '同步中' : '同步' }}
        </button>
        <button
          class="icon explain"
          title="未列出表示未见直接授权记录，角色权限仍可能允许查询。点击查看说明"
          aria-label="查询权限说明"
          :aria-expanded="showHelp"
          aria-controls="tree-access-help"
          @click="showHelp = !showHelp"
        >
          <CircleHelp />说明
        </button>
      </div>
      <div class="sync-result" v-if="accessStatus" role="status">{{ accessStatus }}</div>
      <div id="tree-access-help" class="access-help" v-show="showHelp">
        <div>
          点击<b>同步</b>读取授权记录。筛选会显示权限匹配的库，以及包含匹配表或视图的库。表和视图只筛选已加载的部分。
        </div>
        <div><b>已授权</b> 包括整库授权、按表授权和本次已成功查询的表。</div>
        <div><b>未授权</b> 表示本次单表查询被明确拒绝。</div>
        <div><b>未列出</b> 表示未见直接授权记录，角色权限仍可能允许查询。</div>
        <div>无标记或<b>待核实</b>表示权限未知，仍可查看表结构。</div>
      </div>
    </div>
    <div class="tree grow">
      <div v-if="busy() || refreshing" class="center"><LoaderCircle class="spin" />加载中…</div>
      <div v-else-if="loadError" class="center empty">
        <span :title="loadError">数据库列表加载失败</span>
        <button class="textbtn" @click="emit('reload')"><RotateCw />重试</button>
      </div>
      <div v-else-if="preferencesReady && preferences !== null && !list().length" class="center empty">
        暂无可见数据库
        <button class="textbtn" @click="emit('preferences')"><SlidersHorizontal />调整显示偏好</button>
      </div>
      <div v-else-if="!tree.length && accessFilter !== 'all'" class="center empty" role="status">
        <template v-if="accessLoading"><LoaderCircle class="spin" />正在同步授权…</template>
        <template v-else>
          <SearchX />
          {{ filter.trim() ? '没有同时符合搜索和权限条件的库或表' : '没有符合查询权限的库或表' }}
          <button class="textbtn" @click="accessFilter = 'all'">清除权限筛选</button>
        </template>
      </div>
      <div class="center" v-else-if="!tree.length">
        <SearchX />{{ filter.trim() ? '已加载的对象中未找到匹配项' : '暂无可见数据库' }}
      </div>
      <div v-for="db in tree" :key="db.name">
        <div class="node db" :class="{ chosen: db.name === tab.database }">
          <button class="branch" :aria-label="'展开或折叠 ' + db.name" @click="expand(db.name)">
            <LoaderCircle v-if="busy(db.name)" class="spin" /><ChevronDown
              v-else-if="open(db.name) || filter.trim()"
            /><ChevronRight v-else />
          </button>
          <button class="row grow" @click="emit('choose', db.name)" :title="db.name">
            <Database /><span class="truncate">{{ db.name }}</span>
          </button>
          <button
            v-if="db.listed !== undefined"
            class="db-count"
            :class="{ verified: db.check?.value && !filtered }"
            :title="countTitle(db)"
            :aria-label="db.name + ' 的表数统计，' + countTitle(db)"
            @click="emit('count', db.name)"
          >
            <LoaderCircle v-if="db.check?.busy" class="spin" />
            <template v-else-if="filtered"
              >{{ countLabel }} {{ db.tables.length }} / {{ db.listed }}</template
            >
            <template v-else-if="db.check?.value">{{ db.check.value.tables }} 张表</template>
            <template v-else>表/视图 {{ db.listed }}</template>
          </button>
          <span
            v-if="db.access.label && db.access.kind !== 'loading'"
            class="tree-access"
            role="note"
            :data-kind="db.access.kind"
            :aria-label="db.name + ' 查询权限，' + db.access.label + '。' + db.access.title"
            :title="db.access.title"
            >{{ db.access.label }}</span
          >
        </div>
        <template v-if="open(db.name) || filter.trim()">
          <div v-if="accessFilter !== 'all' && db.listed && !db.tables.length" class="no-match">
            没有符合筛选条件的表或视图
          </div>
          <div
            v-for="t in db.tables"
            :key="t.name"
            v-memo="[
              instance,
              db.name,
              t.access,
              t.matched,
              db.name === tab.database && t.name === tab.table,
              busy(db.name, t.name),
              open(db.name, t.name),
              (open(db.name, t.name) || !t.matched) && t.columns,
            ]"
          >
            <div class="node tbl" :class="{ selected: db.name === tab.database && t.name === tab.table }">
              <button class="branch" :title="'展开字段 · ' + t.name" @click="expand(db.name, t.name)">
                <LoaderCircle v-if="busy(db.name, t.name)" class="spin" /><ChevronDown
                  v-else-if="open(db.name, t.name) || (filter.trim() && !t.matched)"
                /><ChevronRight v-else />
              </button>
              <button
                class="row grow"
                @click="emit('preview', db.name, t.name)"
                :title="'生成查询 · ' + t.name"
              >
                <Table2 /><span class="truncate">{{ t.name }}</span>
              </button>
              <button
                class="infoBtn icon"
                :title="'表结构 · ' + t.name"
                @click="emit('info', t.name, db.name)"
              >
                <TableProperties />
              </button>
              <span
                v-if="t.access.label && t.access.kind !== 'loading'"
                class="tree-access"
                role="note"
                :data-kind="t.access.kind"
                :aria-label="
                  db.name + '.' + t.name + ' 查询权限，' + t.access.label + '。' + t.access.title
                "
                :title="t.access.title"
                >{{ t.access.label }}</span
              >
            </div>
            <template v-if="open(db.name, t.name) || (filter.trim() && !t.matched)">
              <button
                class="node col"
                v-for="c in t.columns"
                :key="c"
                :title="'插入字段 · ' + c"
                @click="emit('insert', quote(c))"
              >
                <Columns3 /><span class="truncate">{{ c }}</span>
              </button>
            </template>
          </div>
        </template>
      </div>
    </div>
    <div class="side-footer">
      <button class="access-link" @click="emit('deploy')"><FileUp />SQL 上线申请<ChevronRight /></button>
      <button class="access-link" @click="emit('apply')"><KeyRound />申请查询权限<ChevronRight /></button>
    </div>
  </aside>
</template>

<style scoped>
.access-filter {
  color: #4a5f7a;
  font-size: 12px;
}
.access-filter .select-box {
  height: 28px;
  font-weight: 400;
  color: var(--ink);
}
.access-filter select {
  padding-left: 9px;
}
.access-filter .explain {
  gap: 4px;
  padding: 0 4px;
  font-size: 12px;
}
.explain svg {
  width: 14px;
  height: 14px;
}
.explain[aria-expanded='true'] {
  background: var(--tint);
  color: var(--blue);
}
.sync-result {
  font-size: 12px;
  color: #52647d;
  padding: 0 2px 2px;
}
.access-help {
  color: #485c77;
  font-size: 12px;
  line-height: 1.55;
  background: white;
  border: 1px solid var(--line);
  border-radius: 6px;
  padding: 8px 10px;
}
.access-help div + div {
  margin-top: 4px;
}
.access-help b {
  color: var(--ink);
}
.tree-access {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 43px;
  height: 19px;
  border-radius: 4px;
  color: #52647d;
  background: #eaf0f6;
  font:
    500 11px/1 'Segoe UI',
    'PingFang SC',
    'Microsoft YaHei',
    sans-serif;
  white-space: nowrap;
  cursor: help;
}
.tree-access:is([data-kind='full'], [data-kind='granted'], [data-kind='verified']) {
  color: #116552;
  background: #def4eb;
}
.tree-access[data-kind='partial'] {
  color: #275aa5;
  background: #e2edff;
}
.tree-access[data-kind='denied'] {
  color: #ac303b;
  background: #fde7ea;
}
.tree-access[data-kind='unknown'] {
  color: #855309;
  background: #fff0cf;
}
.no-match {
  margin: 3px 6px 7px 26px;
  font-size: 12px;
  color: var(--muted);
}
.tables-only,
.db-count {
  white-space: nowrap;
  flex-shrink: 0;
  font-size: 11.5px;
  height: 22px;
  border-radius: 4px;
  color: #536b90;
  padding: 0 5px;
}
.tables-only {
  margin-right: 4px;
  border: 1px solid var(--line);
}
.tables-only[aria-pressed='true'] {
  border-color: #97b5ed;
  color: var(--blue);
  background: var(--tint);
}
.db-count {
  padding: 0 3px;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  font-weight: 400;
}
.db-count.verified {
  color: #187667;
}
.db-count:hover,
.tables-only:hover {
  color: var(--blue);
  background: #e4edff;
}
.db-count svg {
  width: 13px;
  height: 13px;
}

.preference-toggle {
  gap: 4px;
  padding: 0 5px;
  font-size: 12px;
}
.preference-toggle.active {
  gap: 5px;
  padding: 0 7px;
  color: var(--blue);
  background: var(--tint);
  font-variant-numeric: tabular-nums;
  font-size: 12px;
  max-width: 47%;
}
.preference-toggle span {
  overflow: hidden;
  text-overflow: ellipsis;
}
.empty {
  flex-direction: column;
}
.side-footer {
  display: flex;
  flex-direction: column;
}
.side-footer .access-link {
  height: 40px;
}
</style>
