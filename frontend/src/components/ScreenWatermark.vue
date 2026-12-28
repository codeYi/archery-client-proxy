<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useId } from 'vue'

const props = defineProps<{ user: string }>()
// 工作台和原生模态框可能同时显示，分别引用自己的图案。
const pattern = 'watermark-' + useId()
const pad = (n: number) => String(n).padStart(2, '0')
function localTime(d: Date) {
  return {
    date: [d.getFullYear(), pad(d.getMonth() + 1), pad(d.getDate())].join('-'),
    clock: [d.getHours(), d.getMinutes(), d.getSeconds()].map(pad).join(':'),
  }
}
const stamp = ref(localTime(new Date()))
const firstLine = computed(() => props.user + ' ' + stamp.value.date)
// 较长账号压缩到单个图案内，避免两端被裁掉。
const textLength = computed(() => {
  const width = Array.from(firstLine.value).reduce((n, c) => n + (c.charCodeAt(0) > 255 ? 14 : 8), 0)
  return width > 310 ? 310 : undefined
})
let timer: number
function tick() {
  const now = new Date()
  stamp.value = localTime(now)
  timer = window.setTimeout(tick, 1000 - now.getMilliseconds())
}
onMounted(tick)
onBeforeUnmount(() => window.clearTimeout(timer))
</script>

<template>
  <svg class="screen-watermark" aria-hidden="true" focusable="false" xmlns="http://www.w3.org/2000/svg">
    <defs>
      <pattern :id="pattern" width="350" height="210" patternUnits="userSpaceOnUse">
        <g transform="translate(175 105) rotate(-20)" text-anchor="middle">
          <text y="-3" :textLength="textLength" lengthAdjust="spacingAndGlyphs">{{ firstLine }}</text>
          <text y="17">{{ stamp.clock }}</text>
        </g>
      </pattern>
    </defs>
    <rect width="100%" height="100%" :fill="'url(#' + pattern + ')'" />
  </svg>
</template>

<style scoped>
.screen-watermark {
  position: fixed;
  inset: 0;
  width: 100%;
  height: 100%;
  z-index: 2147483646;
  pointer-events: none;
  user-select: none;
  -webkit-user-select: none;
  overflow: hidden;
  fill: #5d6169;
  opacity: 0.18;
  font:
    14px 'Segoe UI',
    'PingFang SC',
    'Microsoft YaHei',
    sans-serif;
  font-variant-numeric: tabular-nums;
}
dialog .screen-watermark {
  position: absolute;
}
</style>
