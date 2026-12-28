<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { FileCode2 } from '@lucide/vue'

type Action = 'current' | 'others' | 'left' | 'right' | 'all'
const props = defineProps<{ x: number; y: number; index: number; total: number; name: string }>()
const emit = defineEmits<{ select: [action: Action]; dismiss: [] }>()
const menu = ref<HTMLElement>()
const items = computed(() => {
  const { index, total } = props
  const valid = index >= 0 && index < total
  return [
    { action: 'current', label: '关闭当前', count: valid ? 1 : 0 },
    { action: 'others', label: '关闭其他', count: valid ? total - 1 : 0 },
    { action: 'left', label: '关闭左侧', count: valid ? index : 0 },
    { action: 'right', label: '关闭右侧', count: valid ? total - index - 1 : 0 },
    { action: 'all', label: '全部关闭', count: valid ? total : 0 },
  ] as const
})
let trigger: HTMLElement | null = null

// 贴近指针显示。靠近右缘或底部时翻到另一侧，再将菜单限制在可视区内。
function position() {
  const el = menu.value
  if (!el) return
  const place = (anchor: number, size: number, limit: number) => {
    const edge = limit - size - 6
    return Math.max(6, Math.min(edge, anchor <= edge ? anchor : anchor - size))
  }
  el.style.left = place(props.x, el.offsetWidth, window.innerWidth) + 'px'
  el.style.top = place(props.y, el.offsetHeight, window.innerHeight) + 'px'
}
function open() {
  position()
  menu.value?.querySelector<HTMLButtonElement>('button:enabled')?.focus({ preventScroll: true })
}
function dismiss() {
  emit('dismiss')
}
function outside(e: Event) {
  if (!menu.value?.contains(e.target as Node)) dismiss()
}
function key(e: KeyboardEvent) {
  if (e.key === 'Escape' || e.key === 'Tab') {
    e.stopPropagation()
    if (e.key === 'Escape') e.preventDefault()
    dismiss()
    trigger?.focus({ preventScroll: true })
    return
  }
  const buttons = Array.from(menu.value!.querySelectorAll<HTMLButtonElement>('button:enabled'))
  const count = buttons.length
  if (!count) return
  const current = buttons.indexOf(document.activeElement as HTMLButtonElement)
  let next: number
  switch (e.key) {
    case 'ArrowDown':
      next = (current + 1) % count
      break
    case 'ArrowUp':
      next = (current + count - 1) % count
      break
    case 'Home':
      next = 0
      break
    case 'End':
      next = count - 1
      break
    default:
      return
  }
  e.preventDefault()
  buttons[next].focus()
}

watch(props, open, { flush: 'post' })
onMounted(() => {
  trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null
  open()
  document.addEventListener('pointerdown', outside, true)
  document.addEventListener('keydown', key, true)
  window.addEventListener('blur', dismiss)
  window.addEventListener('resize', position)
})
onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', outside, true)
  document.removeEventListener('keydown', key, true)
  window.removeEventListener('blur', dismiss)
  window.removeEventListener('resize', position)
})
</script>

<template>
  <Teleport to="body">
    <div
      ref="menu"
      class="tab-context-menu"
      role="menu"
      :aria-label="name + ' 的标签菜单'"
      @mousedown.prevent
      @contextmenu.prevent.stop
    >
      <div class="heading" :title="name">
        <FileCode2 /><span class="truncate">{{ name }}</span>
      </div>
      <template v-for="item in items" :key="item.action">
        <div v-if="item.action === 'all'" class="separator" role="separator"></div>
        <button
          type="button"
          role="menuitem"
          tabindex="-1"
          :disabled="!item.count"
          :aria-label="item.label"
          :title="item.label + ' · ' + item.count + ' 个标签'"
          @click="emit('select', item.action)"
        >
          {{ item.label }}<span aria-hidden="true">{{ item.count }}</span>
        </button>
      </template>
    </div>
  </Teleport>
</template>

<style scoped>
.tab-context-menu {
  position: fixed;
  z-index: 100;
  width: min(184px, 100vw - 12px);
  max-height: calc(100vh - 12px);
  overflow: auto;
  padding: 5px;
  border: 1px solid var(--line);
  border-radius: 9px;
  background: white;
  box-shadow:
    0 6px 24px #15295324,
    0 1px 4px #15295310;
  user-select: none;
}
.heading,
button {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 0 10px;
  height: 32px;
}
.heading {
  font-size: 12px;
  color: var(--muted);
  margin-bottom: 4px;
  border-bottom: 1px solid var(--line);
}
button {
  width: 100%;
  justify-content: space-between;
  border-radius: 5px;
}
button span {
  color: var(--muted);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}
button:enabled:hover,
button:focus-visible {
  background: var(--tint);
  color: var(--blue);
  outline-offset: -2px;
}
.separator {
  height: 1px;
  background: var(--line);
  margin: 4px 5px;
}
</style>
