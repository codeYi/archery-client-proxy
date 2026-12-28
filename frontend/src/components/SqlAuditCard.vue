<script setup lang="ts">
import { computed } from 'vue'
import { AlertTriangle, CheckCircle2, ShieldAlert, ShieldCheck } from '@lucide/vue'
import type { SQLAudit } from '../bridge'

const props = defineProps<{
  audit: SQLAudit
  checkable?: boolean
  confirmed?: string[]
  backup?: string
}>()
const emit = defineEmits<{
  toggle: [id: string]
  toggleAll: [all: boolean]
}>()

const risks = computed(() => props.audit.risks ?? [])
const confirmedSet = computed(() => new Set(props.confirmed ?? []))
const confirmedCount = computed(() => risks.value.filter((r) => confirmedSet.value.has(r.id)).length)
const allConfirmed = computed(() => risks.value.length > 0 && confirmedCount.value === risks.value.length)
</script>

<template>
  <section class="audit-card" :class="{ invalid: !audit.valid, danger: audit.valid && audit.highRisk }">
    <div class="audit-status row" role="status">
      <template v-if="!audit.valid">
        <ShieldAlert />
        <div class="grow">
          <b>强门禁拦截：SQL 语法或范围校验未通过</b>
          <div>
            <span v-if="audit.line">第 {{ audit.line }} 行，第 {{ audit.column || 1 }} 列 · </span>
            {{ audit.error || '请检查 MySQL 语法与目标库范围' }}
          </div>
        </div>
      </template>
      <template v-else>
        <AlertTriangle v-if="audit.highRisk" />
        <CheckCircle2 v-else />
        <div class="grow">
          <b>
            MySQL 语法校验通过 · 共 {{ audit.statementCount }} 条语句
            <span v-if="audit.sqlType">（{{ audit.sqlType }}）</span>
          </b>
          <div class="audit-tags">
            <span v-if="audit.operations?.length" class="tag">
              操作：{{ audit.operations.join(' / ') }}
            </span>
            <span v-if="audit.tables?.length" class="tag">
              涉及表：{{ audit.tables.join('、') }}
            </span>
            <span v-if="backup" class="tag" :class="{ 'tag-warn': backup === '否' && audit.dmlCount > 0 }">
              备份：{{ backup }}
            </span>
            <span class="tag" :class="audit.highRisk ? 'tag-high' : risks.length ? 'tag-med' : 'tag-ok'">
              {{ audit.highRisk ? '高危变更' : risks.length ? '存在关注项' : '常规风险' }}
            </span>
          </div>
        </div>
      </template>
    </div>

    <div v-if="audit.valid && risks.length" class="risk-box">
      <div class="risk-header row">
        <b>精准风险评估提醒（{{ risks.length }} 项）</b>
        <span class="grow"></span>
        <template v-if="checkable">
          <span class="gate-progress" :class="{ done: allConfirmed }">
            已核对 {{ confirmedCount }} / {{ risks.length }}
          </span>
          <button
            type="button"
            class="textbtn small-btn"
            @click="emit('toggleAll', !allConfirmed)"
          >
            {{ allConfirmed ? '清空勾选' : '全部确认' }}
          </button>
        </template>
      </div>
      <ol class="risk-list">
        <li
          v-for="(risk, idx) in risks"
          :key="risk.id"
          class="risk-item"
          :class="[risk.level, { checked: checkable && confirmedSet.has(risk.id) }]"
        >
          <label v-if="checkable" class="risk-check">
            <input
              type="checkbox"
              :checked="confirmedSet.has(risk.id)"
              @change="emit('toggle', risk.id)"
            />
            <span class="risk-content">
              <span class="risk-headline">
                <span class="risk-num">{{ idx + 1 }}.</span>
                <span class="risk-badge" :class="risk.level">
                  {{ risk.level === 'high' ? '高危' : '提醒' }}
                </span>
                <strong>{{ risk.title }}</strong>
              </span>
              <span class="risk-detail">{{ risk.detail }}</span>
            </span>
          </label>
          <div v-else class="risk-content">
            <span class="risk-headline">
              <span class="risk-num">{{ idx + 1 }}.</span>
              <span class="risk-badge" :class="risk.level">
                {{ risk.level === 'high' ? '高危' : '提醒' }}
              </span>
              <strong>{{ risk.title }}</strong>
            </span>
            <span class="risk-detail">{{ risk.detail }}</span>
          </div>
        </li>
      </ol>
      <div v-if="checkable && !allConfirmed" class="gate-tip">
        强门禁要求：审核通过前须逐项核实并勾选确认全部风险提醒。
      </div>
    </div>

    <div v-else-if="audit.valid" class="safe-tip row">
      <ShieldCheck />未检出无条件更新/删除、删表删列或跨库风险，请结合业务索引与影响行数做常规复核。
    </div>
  </section>
</template>

<style scoped>
.audit-card {
  border: 1px solid #d7e4df;
  background: #f5fbf8;
  border-radius: 8px;
  padding: 12px 14px;
  display: grid;
  gap: 10px;
}
.audit-card.danger {
  border-color: #f3c4c2;
  background: #fff8f7;
}
.audit-card.invalid {
  border-color: #e5a5a3;
  background: #fff2f1;
}
.audit-status {
  align-items: flex-start;
  color: #146954;
}
.audit-card.danger .audit-status {
  color: #a92d2d;
}
.audit-card.invalid .audit-status {
  color: #ad2626;
}
.audit-status > svg {
  margin-top: 2px;
  width: 18px;
  height: 18px;
}
.audit-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 6px;
}
.tag {
  font-size: 11.5px;
  padding: 2px 8px;
  border-radius: 4px;
  background: #ffffffd9;
  border: 1px solid #d5e0ec;
  color: #364b68;
}
.tag-high,
.tag-warn {
  background: #ffe9e8;
  border-color: #f3b7b5;
  color: #a82525;
  font-weight: 550;
}
.tag-med {
  background: #fff3dc;
  border-color: #efd29c;
  color: #8f580a;
  font-weight: 550;
}
.tag-ok {
  background: #e3f7ee;
  border-color: #b7e4d0;
  color: #136b54;
}
.risk-box {
  background: #fff;
  border: 1px solid #e5ebf3;
  border-radius: 7px;
  padding: 10px 12px;
}
.risk-header {
  font-size: 12.5px;
  color: #263a57;
  margin-bottom: 8px;
}
.gate-progress {
  font-size: 11.5px;
  padding: 1px 7px;
  border-radius: 10px;
  background: #fff1dc;
  color: #93590b;
  font-variant-numeric: tabular-nums;
}
.gate-progress.done {
  background: #e3f6ee;
  color: #156d56;
}
.small-btn {
  font-size: 12px;
  min-height: 22px;
}
.risk-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 7px;
}
.risk-item {
  border-radius: 6px;
  padding: 8px 10px;
  border: 1px solid #f2d9aa;
  background: #fffaf0;
}
.risk-item.high {
  border-color: #f5c0be;
  background: #fff3f2;
}
.risk-item.checked {
  border-color: #bfd9cf;
  background: #f6fcf9;
}
.risk-check {
  display: flex;
  align-items: flex-start;
  gap: 9px;
  cursor: pointer;
}
.risk-check input {
  margin-top: 3px;
  cursor: pointer;
}
.risk-content {
  display: grid;
  gap: 3px;
  min-width: 0;
}
.risk-headline {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 12.5px;
  color: #233650;
}
.risk-num {
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}
.risk-item.high .risk-num {
  color: #b82626;
}
.risk-badge {
  font-size: 11px;
  padding: 1px 6px;
  border-radius: 4px;
  background: #ffe9be;
  color: #8b5407;
  font-weight: 600;
}
.risk-badge.high {
  background: #ffd8d6;
  color: #ad2121;
}
.risk-detail {
  font-size: 12.5px;
  color: #42546e;
  line-height: 1.5;
  overflow-wrap: anywhere;
}
.risk-item.high .risk-detail {
  color: #7e2323;
}
.gate-tip {
  margin-top: 8px;
  font-size: 12px;
  color: #a83232;
  font-weight: 500;
}
.safe-tip {
  font-size: 12px;
  color: #1c6b57;
}
</style>
