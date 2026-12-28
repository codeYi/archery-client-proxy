<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref } from 'vue'
import { Check, Copy } from '@lucide/vue'
import { copyText } from '../bridge'

const props = defineProps<{ url: string; kind: 'detail' | 'list' | 'record' }>()
const address = ref<HTMLElement>()
const state = ref<'idle' | 'copying' | 'copied' | 'manual'>('idle')
const label = computed(() => (props.kind === 'list' ? '复制申请列表链接' : '复制链接'))
let disposed = false
let timer: number

onBeforeUnmount(() => {
  disposed = true
  window.clearTimeout(timer)
})

async function copy() {
  if (state.value === 'copying') return
  const url = props.url
  const current = () => !disposed && props.url === url
  window.clearTimeout(timer)
  state.value = 'copying'
  const ok = await copyText(url, current)
  if (!current()) return
  if (ok) {
    state.value = 'copied'
    timer = window.setTimeout(() => (state.value = 'idle'), 2500)
    return
  }
  state.value = 'manual'
  await nextTick()
  if (!current() || !address.value) return
  address.value.focus()
  window.getSelection()?.selectAllChildren(address.value)
}
</script>

<template>
  <div v-if="url" class="application-link" :class="{ compact: kind === 'record' }">
    <span v-if="kind !== 'record' || state === 'manual'" class="address" ref="address" tabindex="0">{{
      url
    }}</span>
    <button
      type="button"
      :class="kind === 'record' ? 'textbtn' : 'ghost'"
      :title="url"
      :disabled="state === 'copying'"
      aria-live="polite"
      @click="copy"
    >
      <Check v-if="state === 'copied'" /><Copy v-else />
      {{ state === 'copied' ? '已复制' : label }}
    </button>
    <span v-if="state === 'manual'" class="manual" role="status">请手动复制链接</span>
  </div>
</template>

<style scoped>
.application-link {
  display: flex;
  align-items: center;
  gap: 4px 10px;
  flex-wrap: wrap;
}
.address {
  flex: 1;
  min-width: 0;
  font:
    13px/1.5 Consolas,
    Menlo,
    monospace;
  white-space: normal;
  overflow-wrap: anywhere;
  user-select: text;
  -webkit-user-select: text;
}
.manual {
  width: 100%;
  display: block;
  color: #8b560c;
  font-size: 12px;
}
.compact {
  display: block;
}
.compact .address {
  display: block;
  max-width: 118px;
  font-size: 12px;
}
.compact button {
  font-size: 12px;
  gap: 4px;
}
</style>
