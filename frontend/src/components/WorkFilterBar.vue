<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Check, LoaderCircle, Plus, Search, SlidersHorizontal, SquarePen, Trash2, X } from '@lucide/vue'
import type { WorkFilterPreset, WorkKind, WorkTabFilters, WorkUserCount } from '../bridge'
import { dedupeUsers, parseManualUsers } from '../stores/workFilters'

const props = defineProps<{
  kind: WorkKind
  kindLabel: string
  tabFilters: WorkTabFilters
  candidates: WorkUserCount[]
  loadingUsers: boolean
  saving: boolean
  demo: boolean
  disabled?: boolean
  error?: string
}>()

const emit = defineEmits<{
  select: [id: string]
  save: [
    draft: { id?: string; name: string; users: string[] },
    done: (res: { ok: boolean; error?: string }) => void,
  ]
  remove: [id: string, done: (ok: boolean) => void]
  openEditor: []
}>()

const shared = computed(() => props.kind !== 'changes')
const scopeLabel = computed(() => (shared.value ? 'SQL 待审与权限待审共用' : '上线工单'))
const editorOpen = ref(false)
const editingId = ref<string>()
const draftName = ref('')
const draftUsers = ref<string[]>([])
const userQuery = ref('')
const localError = ref('')
const confirmingDelete = ref(false)

const activePreset = computed(() => {
  if (!props.tabFilters.activeId) return undefined
  return props.tabFilters.presets.find((p) => p.id === props.tabFilters.activeId)
})

const selectedKeySet = computed(() => new Set(draftUsers.value.map((u) => u.toLowerCase())))

const allCandidateItems = computed<WorkUserCount[]>(() => {
  const map = new Map<string, WorkUserCount>()
  for (const item of props.candidates) {
    map.set(item.user.toLowerCase(), item)
  }
  for (const u of draftUsers.value) {
    const key = u.toLowerCase()
    if (!map.has(key)) map.set(key, { user: u, count: 0 })
  }
  return [...map.values()]
})

const filteredCandidates = computed(() => {
  const q = userQuery.value.trim().toLowerCase()
  if (!q) return allCandidateItems.value
  return allCandidateItems.value.filter((item) => item.user.toLowerCase().includes(q))
})

const manualTokens = computed(() => parseManualUsers(userQuery.value))
const newManualTokens = computed(() =>
  manualTokens.value.filter((name) => !selectedKeySet.value.has(name.toLowerCase())),
)

function hasUser(name: string): boolean {
  return selectedKeySet.value.has(name.toLowerCase())
}

function toggleUser(name: string) {
  localError.value = ''
  const key = name.toLowerCase()
  if (selectedKeySet.value.has(key)) {
    draftUsers.value = draftUsers.value.filter((u) => u.toLowerCase() !== key)
  } else {
    draftUsers.value = [...draftUsers.value, name.trim()]
  }
}

function addManualUsers() {
  const tokens = parseManualUsers(userQuery.value)
  if (!tokens.length) return
  draftUsers.value = dedupeUsers([...draftUsers.value, ...tokens])
  userQuery.value = ''
  localError.value = ''
}

function selectAllMatches() {
  if (!filteredCandidates.value.length) return
  draftUsers.value = dedupeUsers([...draftUsers.value, ...filteredCandidates.value.map((c) => c.user)])
  localError.value = ''
}

function invertMatches() {
  if (!filteredCandidates.value.length) return
  const flipKeys = new Set(filteredCandidates.value.map((c) => c.user.toLowerCase()))
  const kept = draftUsers.value.filter((u) => !flipKeys.has(u.toLowerCase()))
  const added = filteredCandidates.value
    .filter((c) => !selectedKeySet.value.has(c.user.toLowerCase()))
    .map((c) => c.user)
  draftUsers.value = dedupeUsers([...kept, ...added])
  localError.value = ''
}

function openCreate() {
  if (props.disabled) return
  editingId.value = undefined
  draftName.value = ''
  draftUsers.value = []
  userQuery.value = ''
  localError.value = ''
  confirmingDelete.value = false
  editorOpen.value = true
  emit('openEditor')
}

function openEdit(preset: WorkFilterPreset) {
  if (props.disabled) return
  editingId.value = preset.id
  draftName.value = preset.name
  draftUsers.value = [...preset.users]
  userQuery.value = ''
  localError.value = ''
  confirmingDelete.value = false
  editorOpen.value = true
  emit('openEditor')
}

function closeEditor() {
  if (props.saving) return
  editorOpen.value = false
  confirmingDelete.value = false
  localError.value = ''
}

function submitSave() {
  if (props.saving) return
  // 若输入框中仍有未回车确认的姓名且尚未选择任何用户，自动纳入本次保存
  if (!draftUsers.value.length && userQuery.value.trim()) {
    addManualUsers()
  }
  localError.value = ''
  emit(
    'save',
    {
      id: editingId.value,
      name: draftName.value,
      users: draftUsers.value,
    },
    (res) => {
      if (res.ok) {
        editorOpen.value = false
        confirmingDelete.value = false
      } else if (res.error) {
        localError.value = res.error
      }
    },
  )
}

function submitRemove() {
  const id = editingId.value
  if (!id || props.saving) return
  if (!confirmingDelete.value) {
    confirmingDelete.value = true
    return
  }
  emit('remove', id, (ok) => {
    if (ok) {
      editorOpen.value = false
      confirmingDelete.value = false
    }
  })
}

function handleEscape(e: KeyboardEvent) {
  if (e.key === 'Escape' && editorOpen.value) {
    e.stopImmediatePropagation()
    e.preventDefault()
    closeEditor()
  }
}

watch(editorOpen, (open) => {
  if (open) window.addEventListener('keydown', handleEscape, true)
  else window.removeEventListener('keydown', handleEscape, true)
})

// 两类待审之间切换时保留草稿，按新列表刷新候选人数。
watch(
  () => props.kind,
  (next, previous) => {
    if (next !== 'changes' && previous !== 'changes') {
      if (editorOpen.value) emit('openEditor')
      return
    }
    editorOpen.value = false
    confirmingDelete.value = false
    localError.value = ''
  },
)

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleEscape, true)
})
</script>

<template>
  <div class="custom-filter-zone">
    <div v-show="!editorOpen" class="preset-strip" role="toolbar" :aria-label="kindLabel + '快捷筛选'">
      <span class="preset-label" :title="scopeLabel">
        <SlidersHorizontal />快捷查询<span v-if="shared" class="shared-label">待审共用</span>
      </span>
      <button
        type="button"
        class="preset-chip"
        :class="{ active: !tabFilters.activeId }"
        :disabled="disabled || saving"
        @click="emit('select', '')"
      >
        全部
      </button>
      <button
        v-for="preset in tabFilters.presets"
        :key="preset.id"
        type="button"
        class="preset-chip"
        :class="{ active: tabFilters.activeId === preset.id }"
        :disabled="disabled || saving"
        :title="preset.name + '（' + preset.users.join('、') + '）'"
        @click="emit('select', preset.id)"
      >
        <span class="chip-name truncate">{{ preset.name }}</span>
        <span class="chip-count">{{ preset.users.length }}</span>
      </button>
      <button
        type="button"
        class="preset-add"
        :disabled="disabled || saving"
        :title="'新建自定义条件 · ' + scopeLabel"
        @click="openCreate"
      >
        <Plus />自定义条件
      </button>
      <button
        v-if="activePreset"
        type="button"
        class="preset-edit-trigger"
        :disabled="disabled || saving"
        title="编辑当前选中的自定义条件"
        @click="openEdit(activePreset)"
      >
        <SquarePen />编辑
      </button>
      <button
        v-else-if="tabFilters.presets.length"
        type="button"
        class="preset-edit-trigger"
        :disabled="disabled || saving"
        title="管理已保存的自定义条件"
        @click="openEdit(tabFilters.presets[0])"
      >
        <SquarePen />管理
      </button>
    </div>

    <div v-if="activePreset && !editorOpen" class="active-summary row">
      <span class="muted truncate" :title="activePreset.users.join('、')">
        申请人（{{ activePreset.users.length }}）：{{ activePreset.users.join('、') }}
      </span>
      <span class="grow"></span>
      <button
        type="button"
        class="textbtn tiny-link"
        :disabled="disabled || saving"
        @click="openEdit(activePreset)"
      >
        修改人员
      </button>
      <button
        type="button"
        class="textbtn tiny-link"
        :disabled="disabled || saving"
        @click="emit('select', '')"
      >
        查看全部
      </button>
    </div>

    <div v-if="error && !editorOpen" class="error editor-error" role="alert">{{ error }}</div>
    <section v-if="editorOpen" class="editor-card" aria-label="自定义筛选条件设置">
      <div class="editor-head row">
        <strong>{{ editingId ? '编辑自定义条件' : '新建自定义条件' }} · {{ scopeLabel }}</strong>
        <span class="grow"></span>
        <button type="button" class="icon" title="收起" :disabled="saving" @click="closeEditor">
          <X />
        </button>
      </div>

      <div v-if="tabFilters.presets.length" class="editor-presets row">
        <span class="muted">已存条件</span>
        <button
          v-for="p in tabFilters.presets"
          :key="p.id"
          type="button"
          class="mini-tab"
          :class="{ on: editingId === p.id }"
          @click="openEdit(p)"
        >
          {{ p.name }}
        </button>
        <button type="button" class="mini-tab" :class="{ on: !editingId }" @click="openCreate">
          + 新建
        </button>
      </div>

      <label class="editor-field">
        <span>条件名称</span>
        <input
          v-model="draftName"
          class="field"
          maxlength="40"
          placeholder="如：ERP组、供应链后端、我负责的同事"
          aria-label="自定义条件名称"
        />
      </label>

      <div class="editor-field">
        <div class="row field-head">
          <span
            >多选用户（已选 <b>{{ draftUsers.length }}</b> 人）</span
          >
          <span class="grow"></span>
          <button
            v-if="draftUsers.length"
            type="button"
            class="textbtn tiny-link"
            @click="draftUsers = []"
          >
            清空已选
          </button>
        </div>

        <div v-if="draftUsers.length" class="selected-tags">
          <span v-for="u in draftUsers" :key="u" class="user-tag">
            {{ u }}
            <button type="button" :title="'移除 ' + u" @click="toggleUser(u)"><X /></button>
          </span>
        </div>

        <div class="user-search-row row">
          <div class="control-search grow">
            <Search />
            <input
              v-model="userQuery"
              placeholder="搜索候选用户，或输入姓名（顿号/逗号分隔）回车添加"
              aria-label="搜索或手动输入申请人"
              @keydown.enter.prevent="addManualUsers"
            />
            <button v-if="userQuery" type="button" class="icon" title="清空输入" @click="userQuery = ''">
              <X />
            </button>
          </div>
          <button
            v-if="newManualTokens.length"
            type="button"
            class="ghost manual-add-btn"
            @click="addManualUsers"
          >
            <Plus />添加
            {{ newManualTokens.length > 1 ? newManualTokens.length + ' 人' : newManualTokens[0] }}
          </button>
        </div>

        <div class="candidate-toolbar row">
          <span class="muted row candidate-status">
            <template v-if="loadingUsers">
              <LoaderCircle class="spin" />正在汇总{{ kindLabel }}申请人…
            </template>
            <template v-else>{{ kindLabel }}候选申请人 {{ filteredCandidates.length }} 位</template>
          </span>
          <span class="grow"></span>
          <button
            type="button"
            class="textbtn tiny-link"
            :disabled="!filteredCandidates.length"
            @click="selectAllMatches"
          >
            全选匹配
          </button>
          <button
            type="button"
            class="textbtn tiny-link"
            :disabled="!filteredCandidates.length"
            @click="invertMatches"
          >
            反选匹配
          </button>
        </div>

        <div class="candidate-list">
          <label v-for="item in filteredCandidates" :key="item.user" class="candidate-row row">
            <input type="checkbox" :checked="hasUser(item.user)" @change="toggleUser(item.user)" />
            <span class="truncate" :title="item.user">{{ item.user }}</span>
            <span class="grow"></span>
            <span class="candidate-count" :class="{ zero: item.count === 0 }">
              {{ item.count > 0 ? item.count + ' 条' : '当前 0 条' }}
            </span>
          </label>
          <div v-if="!filteredCandidates.length" class="candidate-empty muted">
            {{
              userQuery.trim()
                ? '未在当前工单中找到该用户，可点击右侧「添加」或按回车直接加入条件'
                : '当前列表暂无工单申请人，可直接输入同事姓名回车添加'
            }}
          </div>
        </div>
      </div>

      <div v-if="localError || error" class="error editor-error" role="alert">
        {{ localError || error }}
      </div>

      <div class="editor-foot row">
        <template v-if="editingId">
          <button type="button" class="textbtn delete-btn" :disabled="saving" @click="submitRemove">
            <Trash2 />{{ confirmingDelete ? '确认删除该条件？' : '删除条件' }}
          </button>
        </template>
        <span class="muted save-scope">
          {{ demo ? '演示会话内有效' : '按站点和账号加密保存' }}
        </span>
        <span class="grow"></span>
        <button type="button" class="ghost" :disabled="saving" @click="closeEditor">取消</button>
        <button type="button" class="primary" :disabled="saving" @click="submitSave">
          <LoaderCircle v-if="saving" class="spin" />
          <Check v-else />保存并筛选
        </button>
      </div>
    </section>
  </div>
</template>

<style scoped>
.custom-filter-zone {
  max-height: calc(100% - 154px);
  overflow-y: auto;
  flex: none;
  padding: 10px 22px 8px;
  border-bottom: 1px solid #eef1f6;
  background: #fafcff;
}
.preset-strip {
  max-height: 92px;
  overflow-y: auto;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
}
.preset-label {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 12px;
  color: #5c6f8a;
  margin-right: 2px;
  flex-shrink: 0;
}
.shared-label {
  padding: 1px 5px;
  border-radius: 4px;
  background: #e7efff;
  color: #315eaf;
  font-size: 11px;
}
.preset-label svg {
  width: 13px;
  height: 13px;
}
.preset-chip,
.preset-add,
.preset-edit-trigger {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  height: 26px;
  padding: 0 10px;
  border-radius: 13px;
  font-size: 12px;
  border: 1px solid #dce4f0;
  background: white;
  color: #3d506b;
  max-width: 170px;
}
.preset-chip:hover:not(:disabled),
.preset-add:hover:not(:disabled),
.preset-edit-trigger:hover:not(:disabled) {
  border-color: #9ab9f3;
  color: var(--blue);
  background: #f3f7ff;
}
.preset-chip.active {
  background: var(--blue);
  border-color: var(--blue);
  color: white;
  font-weight: 550;
}
.chip-name {
  min-width: 0;
}
.chip-count {
  font-size: 10.5px;
  line-height: 15px;
  padding: 0 5px;
  border-radius: 8px;
  background: #edf2fa;
  color: #4f6483;
  font-variant-numeric: tabular-nums;
  flex-shrink: 0;
}
.preset-chip.active .chip-count {
  background: #ffffff30;
  color: white;
}
.preset-add {
  border-style: dashed;
  color: var(--blue);
  background: #f5f9ff;
}
.preset-add svg,
.preset-edit-trigger svg {
  width: 12.5px;
  height: 12.5px;
}
.preset-edit-trigger {
  border-color: transparent;
  background: transparent;
  padding: 0 6px;
  color: #5b6e88;
}
.active-summary {
  margin-top: 7px;
  padding-top: 6px;
  border-top: 1px dashed #e5ecf6;
  font-size: 12px;
  gap: 10px;
}
.tiny-link {
  font-size: 12px;
  min-height: 20px;
  flex-shrink: 0;
}
.editor-card {
  margin-top: 10px;
  padding: 12px 14px;
  background: white;
  border: 1px solid #d5e1f2;
  border-radius: 8px;
  box-shadow: 0 4px 14px #0d22470d;
  display: grid;
  gap: 10px;
}
.editor-head strong {
  font-size: 13.5px;
  color: #213654;
}
.editor-presets {
  max-height: 78px;
  overflow-y: auto;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 12px;
}
.mini-tab {
  font-size: 11.5px;
  padding: 2px 8px;
  border-radius: 5px;
  background: #f2f5fb;
  color: #4c607d;
  border: 1px solid transparent;
}
.mini-tab.on {
  background: #e7f0ff;
  border-color: #9ec0f8;
  color: var(--blue);
  font-weight: 550;
}
.editor-field {
  display: grid;
  gap: 6px;
  font-size: 12.5px;
}
.field-head b {
  color: var(--blue);
}
.selected-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
  max-height: 66px;
  overflow-y: auto;
}
.user-tag {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 2px 6px 2px 8px;
  border-radius: 12px;
  background: #eaf2ff;
  color: #2052a6;
  font-size: 12px;
}
.user-tag button {
  display: inline-grid;
  place-items: center;
  width: 15px;
  height: 15px;
  border-radius: 50%;
  color: #3f6ab4;
  padding: 0;
}
.user-tag button:hover {
  background: #cfe0ff;
}
.user-tag svg {
  width: 11px;
  height: 11px;
}
.user-search-row {
  gap: 7px;
}
.manual-add-btn {
  height: 32px;
  padding: 0 10px;
  font-size: 12px;
  white-space: nowrap;
  max-width: 165px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.manual-add-btn svg {
  width: 13px;
  height: 13px;
}
.candidate-toolbar {
  font-size: 12px;
  gap: 10px;
}
.candidate-status {
  gap: 5px;
}
.candidate-status svg {
  width: 13px;
  height: 13px;
}
.candidate-list {
  border: 1px solid var(--line);
  border-radius: 6px;
  max-height: 156px;
  overflow-y: auto;
  padding: 3px;
  background: #fcfdff;
}
.candidate-row {
  padding: 5px 8px;
  border-radius: 4px;
  cursor: pointer;
  gap: 7px;
  font-size: 12.5px;
}
.candidate-row:hover {
  background: var(--light);
}
.candidate-row input {
  accent-color: var(--blue);
  width: 14px;
  height: 14px;
  margin: 0;
  flex-shrink: 0;
}
.candidate-count {
  font-size: 11.5px;
  color: #536b8d;
  background: #eef3fb;
  padding: 1px 6px;
  border-radius: 8px;
  font-variant-numeric: tabular-nums;
  flex-shrink: 0;
}
.candidate-count.zero {
  background: #f3f5f8;
  color: #8b9ab0;
}
.candidate-empty {
  padding: 18px 10px;
  text-align: center;
  font-size: 12px;
}
.editor-error {
  margin: 0;
  padding: 8px 10px;
  font-size: 12px;
}
.editor-foot {
  gap: 8px;
  flex-wrap: wrap;
  padding-top: 2px;
}
.editor-foot .ghost,
.editor-foot .primary {
  height: 30px;
  padding: 0 12px;
  font-size: 12.5px;
}
.delete-btn {
  color: #c03636;
  font-size: 12px;
  gap: 4px;
}
.delete-btn svg {
  width: 13px;
  height: 13px;
}
.save-scope {
  font-size: 11.5px;
}
</style>
