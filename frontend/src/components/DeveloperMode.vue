<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { SlidersHorizontal, X } from '@lucide/vue'
import ScreenWatermark from './ScreenWatermark.vue'

const props = defineProps<{
  enabled: boolean
  user: string
  version: string
  busy: boolean
  error: string
  demo: boolean
  blocked: boolean
}>()
const emit = defineEmits<{ change: [value: boolean]; open: []; dismiss: [] }>()
const versionText = computed(() => 'v' + props.version.replace(/^v/i, ''))
const trigger = ref<HTMLButtonElement>()
const entry = ref<HTMLButtonElement>()
const closeButton = ref<HTMLButtonElement>()
const toggle = ref<HTMLButtonElement>()
const visible = ref(false)
const unlocked = ref(false)
let taps = 0
let last = 0

function reset() {
  taps = 0
}
function outside(e: Event) {
  if (taps && !trigger.value?.contains(e.target as Node)) reset()
}
function tap() {
  if (props.blocked || unlocked.value) return
  const now = performance.now()
  if (now - last > 1500) reset()
  last = now
  if (++taps < 20) return
  reset()
  unlocked.value = true
}
async function open() {
  if (props.blocked || !unlocked.value || visible.value) return
  visible.value = true
  emit('open')
  await nextTick()
  closeButton.value?.focus({ preventScroll: true })
}
async function dismiss() {
  if (!visible.value) return
  visible.value = false
  emit('dismiss')
  await nextTick()
  entry.value?.focus({ preventScroll: true })
}
function key(e: KeyboardEvent) {
  if (!visible.value || (e.key !== 'Escape' && e.key !== 'Tab')) return
  e.stopPropagation()
  e.preventDefault()
  if (e.key === 'Escape') return dismiss()
  const next = !props.busy && document.activeElement === closeButton.value ? toggle : closeButton
  next.value?.focus()
}
watch(() => props.blocked, reset)
watch(
  () => props.user,
  () => {
    reset()
    unlocked.value = false
    dismiss()
  },
)
onMounted(() => {
  document.addEventListener('pointerdown', outside, true)
  document.addEventListener('click', outside, true)
  document.addEventListener('visibilitychange', reset)
  window.addEventListener('blur', reset)
  window.addEventListener('keydown', key, true)
})
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', outside, true)
  document.removeEventListener('click', outside, true)
  document.removeEventListener('visibilitychange', reset)
  window.removeEventListener('blur', reset)
  window.removeEventListener('keydown', key, true)
})
</script>

<template>
  <button
    v-if="unlocked"
    ref="entry"
    class="version-button developer-entry"
    type="button"
    :disabled="visible || blocked"
    @click="open"
  >
    开发者模式
  </button>
  <button
    ref="trigger"
    class="version-button"
    type="button"
    :disabled="visible || blocked"
    @click="tap"
    @blur="reset"
  >
    {{ versionText }}
  </button>
  <Teleport to="body">
    <ScreenWatermark v-if="enabled" :user="user" />
    <div v-if="visible" class="overlay" @click.self="dismiss">
      <section class="modal developer-mode" role="dialog" aria-modal="true" aria-label="开发者模式">
        <header>
          <span class="row"><SlidersHorizontal />开发者模式</span>
          <button ref="closeButton" type="button" class="icon" title="关闭" @click="dismiss">
            <X />
          </button>
        </header>
        <div class="body">
          <div class="row">
            <b class="grow">水印</b>
            <span class="muted" role="status">{{
              busy ? '处理中…' : enabled ? '已开启' : '已关闭'
            }}</span>
            <button
              ref="toggle"
              class="switch"
              type="button"
              role="switch"
              aria-label="水印"
              :aria-checked="enabled"
              :disabled="busy"
              @click="emit('change', !enabled)"
            />
          </div>
          <div class="description">
            工作台和新建的导出任务共用此设置。已创建的任务保留原设置。
            <span v-if="demo">仅在本次离线演示中生效。</span>
          </div>
          <div v-if="error" role="alert" class="error">{{ error }}</div>
        </div>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.version-button {
  flex: none;
  white-space: nowrap;
  font-variant-numeric: tabular-nums;
  height: 24px;
  padding: 0 5px;
  margin: 0 -5px;
  border-radius: 4px;
  user-select: none;
}
.developer-entry {
  color: var(--blue);
}
.version-button:enabled:hover {
  color: var(--blue);
  background: var(--tint);
}
.developer-mode {
  width: min(420px, 90vw);
}
.switch {
  padding: 3px;
  width: 40px;
  height: 22px;
  border-radius: 12px;
  background: #8593a8;
}
.switch::before {
  content: '';
  display: block;
  width: 16px;
  height: 16px;
  background: white;
  border-radius: 50%;
  box-shadow: 0 1px 3px #13315d35;
}
.switch[aria-checked='true'] {
  background: var(--blue);
}
.switch[aria-checked='true']::before {
  transform: translateX(18px);
}
.description {
  margin-top: 10px;
  line-height: 1.65;
  color: var(--muted);
}
.error {
  margin-top: 12px;
}
</style>
