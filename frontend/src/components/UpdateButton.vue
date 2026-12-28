<script setup lang="ts">
import { ArrowUpCircle, RefreshCw } from '@lucide/vue'
import { updates } from '../stores/updates'
defineProps<{ disabled: boolean; light?: boolean }>()
const { state, percent } = updates
</script>

<template>
  <button
    type="button"
    class="update-button"
    :class="{ light, available: state.result?.tag }"
    :disabled="disabled"
    aria-haspopup="dialog"
    @click="state.visible = true"
  >
    <ArrowUpCircle v-if="state.result?.tag" />
    <RefreshCw v-else :class="{ spin: state.checking }" />
    <template v-if="state.downloading">正在下载{{ state.progress ? ' ' + percent + '%' : '' }}</template>
    <template v-else-if="state.saved">下载完成</template>
    <template v-else-if="state.result?.tag">发现 {{ state.result.tag }}</template>
    <template v-else>检查更新</template>
  </button>
</template>

<style scoped>
.update-button {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  white-space: nowrap;
  min-height: 24px;
}
.update-button:hover, .available { color: var(--blue); }
.light { color: #c7dbff; }
.light:hover, .light.available { color: #89f6e2; }
.update-button svg { width: 14px; height: 14px; }
</style>
