<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { ArrowLeft, RotateCw } from '@lucide/vue'
import { api, message, type ApplicationProgress, type Grant } from '../bridge'
import ApplicationLink from './ApplicationLink.vue'

const props = defineProps<{ row: Grant }>()
const emit = defineEmits<{ back: []; status: [status: string] }>()
const reading = ref(false)
const progress = ref<ApplicationProgress>()
const error = ref('')
let disposed = false

async function refresh() {
  if (!props.row.applyID || reading.value) return
  error.value = ''
  progress.value = undefined
  reading.value = true
  try {
    const result = await api().ApplicationProgress(props.row.applyID)
    if (disposed) return
    progress.value = result
    emit('status', result.status)
  } catch (e) {
    if (!disposed) error.value = message(e)
  } finally {
    reading.value = false
  }
}

onMounted(refresh)
onBeforeUnmount(() => { disposed = true })
</script>

<template>
  <div class="body detail">
    <div class="row">
      <button class="textbtn" @click="emit('back')"><ArrowLeft />返回申请记录</button>
      <span class="grow"></span>
      <button v-if="row.applyID" class="textbtn" :disabled="reading" @click="refresh">
        <RotateCw :class="{ spin: reading }" />{{ reading ? '正在读取' : '刷新进度' }}
      </button>
    </div>
    <h3>{{ row.title || '查询权限申请' }}</h3>
    <dl>
      <dt>申请编号</dt><dd>{{ row.applyID || '—' }}</dd>
      <dt>状态</dt><dd>{{ progress?.status || row.status }}</dd>
      <dt>申请人</dt><dd>{{ row.owner || '—' }}</dd>
      <dt>资源组</dt><dd>{{ row.group || '—' }}</dd>
      <dt>实例</dt><dd>{{ row.instance || '—' }}</dd>
      <dt>数据库</dt><dd>{{ row.database || '—' }}</dd>
      <dt>数据表</dt><dd>{{ row.table || '全库' }}</dd>
      <dt>行数上限</dt><dd>{{ row.limit }}</dd>
      <dt>有效期至</dt><dd>{{ row.expires || '—' }}</dd>
      <template v-if="progress?.flow">
        <dt>审批流</dt><dd>{{ progress.flow }}</dd>
      </template>
      <template v-if="progress?.lastOperation">
        <dt>最近操作</dt><dd>{{ progress.lastOperation }}</dd>
      </template>
    </dl>
    <p v-if="error" class="error" role="status">审批进度读取失败，当前显示列表中的信息。{{ error }}</p>
    <p v-if="!row.applyID" class="muted">记录缺少申请编号，仅显示列表中的信息。</p>
    <ApplicationLink v-if="row.detailURL" :url="row.detailURL" kind="detail" />
  </div>
</template>

<style scoped>
.detail h3 {
  margin-top: 12px;
  overflow-wrap: anywhere;
}
dl {
  display: grid;
  grid-template-columns: 88px minmax(0, 1fr);
  gap: 10px 16px;
  padding: 16px;
  background: var(--light);
  border-radius: 8px;
}
dt {
  color: var(--muted);
}
dd {
  margin: 0;
  overflow-wrap: anywhere;
  user-select: text;
  -webkit-user-select: text;
}
</style>
