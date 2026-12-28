<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { CheckCircle2, Download, FolderOpen, LoaderCircle, RefreshCw, X } from '@lucide/vue'
import { updates } from '../stores/updates'

const { state, percent } = updates
const dialog = ref<HTMLDialogElement>()
const draft = ref('')
const busy = computed(() => state.checking || state.downloading)
const file = computed(() => state.result?.file || '')
const isMac = computed(() => file.value.endsWith('.dmg'))
const changed = computed(() => draft.value.trim() !== state.repository)
const phase = computed(() => {
  if (state.canceling) return '正在取消…'
  switch (state.progress?.phase) {
    case 'checksum': return '正在获取校验清单…'
    case 'downloading': return '正在下载 ' + state.result?.tag
    case 'retrying': return '网络中断，正在重试…'
    case 'verifying': return '正在校验 SHA-256…'
    default: return '请选择保存位置…'
  }
})
const mb = (bytes: number) => (bytes / 1048576).toFixed(1)
const speed = computed(() => {
  const bytes = state.progress?.speed || 0
  return bytes >= 1048576 ? mb(bytes) + ' MB/s' : Math.ceil(bytes / 1024) + ' KB/s'
})
watch(() => state.visible, (visible) => {
  if (visible) {
    draft.value = state.repository
    dialog.value?.showModal()
  } else dialog.value?.close()
})
watch(() => state.repository, (repository) => { draft.value = repository })
onMounted(updates.start)
onBeforeUnmount(updates.stop)
</script>

<template>
  <dialog ref="dialog" aria-labelledby="update-title" @close="state.visible = false" @keydown.stop>
    <section class="modal">
      <header>
        <span id="update-title">软件更新</span>
        <button class="icon" aria-label="关闭" @click="state.visible = false"><X /></button>
      </header>
      <div class="body">
        <div class="identity">
          <img src="/mark.svg" alt="" />
          <div>
            <strong>Archery Desktop</strong>
            <div class="muted" v-if="state.build">当前版本 v{{ state.build.version }}</div>
          </div>
        </div>
        <div v-if="state.build?.repository" class="muted">更新来源　GitHub / {{ state.repository }}</div>
        <label v-else-if="state.build">
          GitHub 公开仓库
          <input v-model="draft" class="field" :disabled="busy" placeholder="owner/repo"
            @keydown.enter.prevent="updates.check(draft)" />
        </label>
        <div class="response" role="status">
          <div v-if="state.checking" class="line"><LoaderCircle class="spin" />正在检查版本…</div>
          <template v-else-if="state.downloading">
            <div class="line"><LoaderCircle class="spin" />{{ phase }}</div>
            <template v-if="state.progress && state.result && state.progress.phase !== 'checksum'">
              <progress aria-label="更新包下载进度" :value="state.progress.downloaded" :max="state.result.size" />
              <div class="muted stats">
                <span>{{ percent }}% · {{ mb(state.progress.downloaded) }} / {{ mb(state.result.size) }} MB</span>
                <span v-if="state.progress.phase === 'downloading' && state.progress.speed">{{ speed }}</span>
              </div>
            </template>
          </template>
          <template v-else-if="state.saved && !changed">
            <div class="line success"><CheckCircle2 />下载完成，SHA-256 校验通过</div>
            <div class="muted path">{{ state.saved }}</div>
            <div v-if="isMac">退出客户端后打开磁盘镜像，将应用拖到“应用程序”文件夹。</div>
            <div v-else>退出客户端后，运行下载的新版便携程序。</div>
          </template>
          <template v-else-if="state.result && !changed">
            <div v-if="!state.result.tag" class="line success"><CheckCircle2 />当前已是最新版本</div>
            <template v-else-if="state.result.ready">
              <strong>新版本 {{ state.result.tag }} 可用</strong>
              <div class="muted">
                {{ isMac ? 'macOS 通用版' : 'Windows x64 便携版' }} ·
                {{ mb(state.result.size) }} MB
              </div>
              <div class="muted">{{ isMac ? '下载后请退出客户端，打开镜像并替换应用。' : '下载后请退出客户端，运行新版便携程序。' }}</div>
            </template>
            <div v-else>已发现 {{ state.result.tag }}，当前系统的更新包尚未就绪。</div>
          </template>
          <div v-if="state.error" class="error" role="alert">{{ state.error }}</div>
        </div>
      </div>
      <footer>
        <button v-if="!state.build?.repository && state.repository" class="textbtn clear"
          :disabled="busy" @click="updates.clearRepository">清除设置</button>
        <button v-if="state.downloading" class="ghost" :disabled="state.canceling" @click="updates.cancel">
          取消下载
        </button>
        <button v-else class="ghost" :disabled="busy || !draft.trim()" @click="updates.check(draft)">
          <RefreshCw />检查更新
        </button>
        <button v-if="state.saved && !changed" class="primary" @click="updates.showFolder">
          <FolderOpen />打开文件夹
        </button>
        <button v-else-if="state.result?.ready && !changed && !state.downloading" class="primary"
          @click="updates.download"><Download />下载 {{ state.result.tag }}</button>
        <button v-else class="primary" @click="state.visible = false">
          {{ state.downloading ? '后台下载' : '关闭' }}
        </button>
      </footer>
    </section>
  </dialog>
</template>

<style scoped>
dialog {
  border: 0;
  padding: 0;
  border-radius: 12px;
  box-shadow: 0 24px 80px #12233e32;
  color: var(--ink);
}
dialog::backdrop { background: #0d1f4055; }
.modal { width: min(450px, 90vw); }
.identity, .line { display: flex; align-items: center; gap: 8px; }
.identity { gap: 12px; margin-bottom: 18px; }
.identity img { width: 42px; }
.identity strong { font-size: 17px; }
.field { margin-top: 6px; }
.response:not(:empty) { display: grid; gap: 6px; margin-top: 18px; }
progress { width: 100%; height: 8px; margin: 4px 0; accent-color: var(--blue); }
.stats { display: flex; justify-content: space-between; font-variant-numeric: tabular-nums; }
.success { color: #14735b; }
.path { overflow-wrap: anywhere; user-select: text; }
.clear { margin-right: auto; }
</style>
