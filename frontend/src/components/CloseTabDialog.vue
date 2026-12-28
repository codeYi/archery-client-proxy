<script setup lang="ts">
import { computed, ref, onMounted } from 'vue'
import { FileCode2, Star } from '@lucide/vue'
import type { Favorite } from '../bridge'
import type { Tab } from '../stores/tabs'

const props = defineProps<{ tab: Tab; favorite?: Favorite; remaining: number; canSave: boolean }>()
const emit = defineEmits<{ cancel: []; close: [id: string]; save: [] }>()
const unchanged = computed(() => props.favorite?.sql === props.tab.sql)
const cancelButton = ref<HTMLButtonElement>()
onMounted(() => cancelButton.value?.focus())
</script>

<template>
  <div class="overlay">
    <section class="modal close-query" role="dialog" aria-modal="true" aria-labelledby="close-heading">
      <header id="close-heading">
        <span class="row"><FileCode2 />关闭查询标签</span>
        <small v-if="remaining">后面还有 {{ remaining }} 个标签</small>
      </header>
      <div class="body">
        <strong>{{ tab.name }}</strong>
        <span class="muted" v-if="tab.instance"> · {{ tab.instance }} / {{ tab.database }}</span>
        <pre v-if="tab.sql.trim()">{{ tab.sql.slice(0, 400) }}{{ tab.sql.length > 400 ? '…' : '' }}</pre>
        <p v-if="tab.busy">此查询仍在运行，关闭会停止等待，服务端可能仍在执行。</p>
        <p v-if="unchanged">已收藏为「{{ favorite?.alias }}」。关闭标签会保留收藏。</p>
        <p v-else-if="favorite">「{{ favorite.alias }}」有未保存的修改。关闭会丢弃修改，原收藏仍保留。</p>
        <p v-else-if="tab.sql.trim()">关闭会丢弃当前 SQL 和结果。需要保留 SQL 吗？</p>
        <p v-if="!canSave && !unchanged && tab.sql.trim()">
          当前收藏不可用，请取消并先复制需要保留的 SQL。
        </p>
      </div>
      <footer>
        <button ref="cancelButton" class="ghost" @click="emit('cancel')">取消</button>
        <button v-if="canSave && !unchanged && tab.sql.trim()" class="ghost" @click="emit('save')">
          <Star />{{ favorite ? '另存为收藏' : '收藏并保留' }}
        </button>
        <button class="primary" @click="emit('close', tab.id)">
          {{ remaining ? '关闭并继续' : '关闭' }}
        </button>
      </footer>
    </section>
  </div>
</template>

<style scoped>
.close-query {
  width: min(470px, 92vw);
  overflow-wrap: anywhere;
}
.close-query small {
  font-size: 12px;
  color: var(--muted);
  font-weight: 400;
}
.close-query pre {
  max-height: 110px;
  overflow: auto;
  padding: 10px 12px;
  background: #f5f8fc;
  border: 1px solid var(--line);
  border-radius: 6px;
  font:
    12px/1.55 Consolas,
    monospace;
  white-space: pre-wrap;
}
.close-query p {
  margin-top: 10px;
  line-height: 1.6;
}
.close-query .body {
  padding-bottom: 15px;
}
</style>
