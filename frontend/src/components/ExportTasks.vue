<script setup lang="ts">
import { FolderOpen, X, ListChecks, FileSpreadsheet, FileText } from '@lucide/vue'
import type { ExportTask } from '../bridge'
import { completionText } from '../stores/exports'
defineProps<{ tasks: ExportTask[] }>()
const emit = defineEmits<{ close: []; cancel: [id: string]; open: [id: string] }>()
const labels = {
  running: '正在导出',
  queued: '排队中',
  canceled: '已取消',
  canceling: '正在取消',
  completed: '已完成',
  failed: '失败',
  denied: '查询被拒绝',
}
function speed(t: ExportTask) {
  const ms = (t.ended || Date.now()) - t.started
  return t.started > 0 && ms >= 1000 && t.done > 0
    ? ' · ' + Math.round((t.done * 1000) / ms).toLocaleString() + ' 行/秒'
    : ''
}
</script>
<template>
  <div class="overlay">
    <section class="modal tasklist" role="dialog" aria-modal="true" aria-label="导出任务">
      <header>
        <span class="row"><ListChecks />导出任务</span
        ><button class="icon" title="关闭" @click="emit('close')"><X /></button>
      </header>
      <div class="body">
        <div v-if="!tasks.length" class="empty">
          <FileSpreadsheet /><b>本次登录还没有导出任务</b>在编辑器点击“后台导出
          CSV”，或在查询结果中点击“导出”
        </div>
        <article v-for="task of tasks" :key="task.id">
          <div class="row">
            <FileSpreadsheet v-if="task.format === 'xlsx'" /><FileText v-else />
            <strong class="grow truncate" :title="task.path">{{
              task.path.split(/[\\/]/).at(-1)
            }}</strong>
            <span v-if="task.masked" class="badge">已脱敏</span>
            <span v-if="task.watermarked" class="badge">水印开启</span>
            <span
              class="state"
              :class="task.status === 'completed' && task.capped ? 'capped' : task.status"
            >
              {{ task.status === 'completed' && task.capped ? '已达上限' : labels[task.status] }}
            </span>
            <button class="textbtn" v-if="task.status === 'completed'" @click="emit('open', task.id)">
              <FolderOpen />打开文件夹
            </button>
            <button
              v-else-if="!task.ended"
              class="textbtn"
              :disabled="task.status === 'canceling'"
              @click="emit('cancel', task.id)"
            >
              取消
            </button>
          </div>
          <div class="muted path">{{ task.path }}</div>
          <div class="row muted progress">
            <span v-if="task.direct">后台 CSV · {{ task.batches.toLocaleString() }} 批</span>
            <span v-else>{{ task.format.toUpperCase() }} · {{ task.parts }} 个文件</span>
            <progress
              v-if="!task.ended && task.total > 0"
              :value="task.done"
              :max="task.total"
              aria-label="导出进度"
            />
            <progress v-else-if="!task.ended && task.status === 'running'" aria-label="正在分批查询" />
            <div v-else class="grow"></div>
            <span v-if="task.direct && task.status === 'completed'" :class="{ capped: task.capped }">
              {{ completionText(task) }}{{ speed(task) }}
            </span>
            <span v-else-if="task.direct"
              >已处理 {{ task.done.toLocaleString() }} 行{{ speed(task) }}</span
            >
            <span v-else
              >{{ task.done.toLocaleString() }} / {{ task.total.toLocaleString() }} 行{{
                speed(task)
              }}</span
            >
          </div>
          <div class="muted" v-if="task.watermarkNote">{{ task.watermarkNote }}</div>
          <div class="error" v-if="task.error">{{ task.error }}</div>
        </article>
      </div>
      <footer>
        <span class="grow muted">关闭此窗口后任务继续运行。退出登录或关闭客户端会取消未完成的任务。</span
        ><button class="ghost" @click="emit('close')">关闭</button>
      </footer>
    </section>
  </div>
</template>
<style scoped>
.tasklist {
  width: min(700px, 90vw);
}
.tasklist .body {
  padding: 0 22px;
  max-height: 60vh;
}
article {
  padding: 17px 0;
}
article + article {
  border-top: 1px solid var(--line);
}
.path {
  user-select: text;
  overflow-wrap: anywhere;
  margin: 4px 0 9px;
}
.empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 60px 0;
  color: var(--muted);
}
.empty b {
  color: var(--ink);
  font-size: 15px;
}
.empty svg {
  height: 36px;
  width: 36px;
  color: var(--blue);
  margin-bottom: 8px;
}
.progress {
  flex-wrap: wrap;
}
progress {
  min-width: 40px;
  flex: 1;
  accent-color: var(--blue);
  height: 8px;
}
.state {
  font-size: 12px;
  color: var(--muted);
}
.completed {
  color: #167766;
}
.running {
  color: var(--blue);
}
.capped {
  color: #9b530c;
  font-weight: 600;
}
.failed,
.denied {
  color: #b23535;
}
.error {
  margin-top: 7px;
  user-select: text;
}
</style>
