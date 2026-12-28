<script setup lang="ts">
import { defineAsyncComponent, onMounted, onBeforeUnmount, ref } from 'vue'
import SignIn from './components/SignIn.vue'
import UpdateDialog from './components/UpdateDialog.vue'
import { api, resetBridge, type Connection } from './bridge'
const Workspace = defineAsyncComponent(() => import('./components/Workspace.vue'))
const session = ref<Connection>()
const address = ref(''),
  username = ref(''),
  notice = ref('')
function start(c: Connection) {
  if (!c.demo) {
    address.value = c.server
    username.value = c.user
  }
  resetBridge()
  session.value = c
  notice.value = ''
  last = Date.now()
}
function end(reason = '') {
  resetBridge()
  session.value = undefined
  notice.value = reason
}
function expired() {
  end('会话已过期，请重新登录')
}
let last = 0
let timer: number
function active() {
  last = Date.now()
}
async function refresh() {
  const c = session.value
  if (!c || c.demo || document.hidden || Date.now() - last > 300000) return
  // 过期事件统一由桥接层处理，短暂网络错误等下次保活。
  await api().Refresh().catch(() => {})
}
onMounted(() => {
  window.addEventListener('session-expired', expired)
  window.addEventListener('keydown', active)
  window.addEventListener('pointerdown', active)
  timer = window.setInterval(refresh, 240000)
})
onBeforeUnmount(() => {
  window.clearInterval(timer)
  window.removeEventListener('session-expired', expired)
  window.removeEventListener('keydown', active)
  window.removeEventListener('pointerdown', active)
})
</script>
<template>
  <Workspace v-if="session" :connection="session" @leave="end" />
  <SignIn
    v-else
    :key="notice"
    :address="address"
    :username="username"
    :notice="notice"
    @connected="start"
  />
  <UpdateDialog />
</template>
