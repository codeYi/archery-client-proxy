<script setup lang="ts">
import { ref, computed } from 'vue'
import { X, Star, History, Trash2, SquarePen, Search, ArrowUpRight } from '@lucide/vue'
import type { Favorite } from '../bridge'
const props = defineProps<{ items: Favorite[]; history: Favorite[]; demo: boolean; loading: boolean }>()
const emit = defineEmits<{
  close: []
  use: [f: Favorite]
  clear: []
  change: [f: Favorite, index: number]
  remove: [index: number]
}>()
const mode = ref(0),
  search = ref('')
const matches = computed(() =>
  (mode.value === 0 ? props.history : props.items)
    .map((item, index) => ({ item, index }))
    .filter(({ item }) =>
      [item.sql, item.database, item.alias, item.instance]
        .join(' ')
        .toLowerCase()
        .includes(search.value.toLowerCase()),
    ),
)
</script>
<template>
  <div class="overlay" @click.self="emit('close')">
    <section class="modal library">
      <header>
        <div class="row"><History />查询记录</div>
        <button class="icon" title="关闭" @click="emit('close')"><X /></button>
      </header>
      <div class="strip">
        <button :class="{ on: mode === 0 }" @click="mode = 0">本次历史 · {{ history.length }}</button
        ><button :class="{ on: mode === 1 }" @click="mode = 1">我的收藏 · {{ items.length }}</button>
      </div>
      <div class="row bar">
        <Search /><input class="field" v-model="search" placeholder="搜索 SQL、别名、实例或库名" /><button
          class="flat"
          v-if="!mode && history.length"
          @click="emit('clear')"
        >
          <Trash2 />清空历史
        </button>
      </div>
      <div class="body grow">
        <p class="muted">
          {{
            mode
              ? demo
                ? '演示收藏仅在当前会话保留。'
                : '收藏在本机加密保存，并按服务地址和账号隔离。'
              : '保留本次会话最近 100 条成功查询。打开后请确认实例和数据库，再手动运行。'
          }}
        </p>
        <div v-if="!matches.length" class="center">
          暂无{{ search ? '匹配的记录' : mode ? '收藏' : '历史记录' }}
        </div>
        <article v-for="{ item, index } in matches" :key="index">
          <div class="row">
            <b>{{ item.alias }}</b
            ><span class="muted grow">{{ item.instance }} / {{ item.database }}</span>
            <button
              class="icon"
              :disabled="loading"
              :title="mode ? '修改别名' : '收藏语句'"
              @click="emit('change', item, mode ? index : -1)"
            >
              <SquarePen v-if="mode" /><Star v-else />
            </button>
            <button
              v-if="mode"
              class="icon"
              title="移除收藏"
              :disabled="loading"
              @click="emit('remove', index)"
            >
              <Trash2 />
            </button>
            <button class="textbtn" @click="emit('use', item)">打开<ArrowUpRight /></button>
          </div>
          <pre>{{ item.sql }}</pre>
        </article>
      </div>
    </section>
  </div>
</template>
<style scoped>
.library {
  width: min(780px, 84vw);
  height: min(74vh, 700px);
}
.bar {
  padding: 16px 22px 0;
}
.body {
  padding-top: 10px;
}
.bar > svg {
  color: var(--muted);
}
article {
  padding: 12px 0;
  border-top: 1px solid var(--line);
}
article b {
  max-width: 40%;
  overflow-wrap: anywhere;
}
pre {
  margin: 7px 0 0;
  background: var(--light);
  padding: 10px 12px;
  border-radius: 6px;
  color: #274375;
  max-height: 110px;
  overflow: auto;
  font:
    13px/1.65 Consolas,
    monospace;
  white-space: pre-wrap;
  word-wrap: break-word;
}
</style>
