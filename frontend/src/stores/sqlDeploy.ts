import { computed, ref, type Ref } from 'vue'
import type { Change, ChangeReview, SQLAudit, WorkDetail, WorkKind } from '../bridge'

// 生成高危弹框红色提醒的 1、2、3 编号风险条目，确保高危项置顶且至少覆盖风险语句、变更范围与备份门禁三要素。
export function buildNumberedWarnings(
  req: Pick<Change, 'group' | 'instance' | 'database' | 'noBackup'>,
  review?: Pick<ChangeReview, 'affected' | 'audit'>,
  fallbackAudit?: SQLAudit,
): string[] {
  const items: string[] = []
  const risks = review?.audit?.risks ?? fallbackAudit?.risks ?? []
  const sorted = [...risks].sort((a, b) => (a.level === b.level ? 0 : a.level === 'high' ? -1 : 1))
  for (const r of sorted) {
    items.push(`【${r.title}】${r.detail}`)
  }
  const targetDesc = `变更目标为「${req.group} → ${req.instance} / ${req.database}」${
    review?.affected ? `，服务端预检预计影响 ${review.affected} 行数据` : ''
  }，请确认无误操作风险。`
  if (items.length < 3) items.push(targetDesc)
  const backupDesc = req.noBackup
    ? '当前已关闭执行备份（备份：否），执行后将无法自动生成回滚语句，请确保已备好手工回滚方案。'
    : '已开启执行备份请求，提交后仍需审核人完成语法校验与风险强门禁复核方可执行。'
  if (items.length < 3) items.push(backupDesc)
  return items
}

// 管理高危 SQL 提交红色警示弹框与强制 3 秒倒计时。
export function useRiskCountdown(seconds = 3) {
  const open = ref(false)
  const countdown = ref(0)
  let timer: ReturnType<typeof setInterval> | undefined

  function stop() {
    if (timer !== undefined) {
      clearInterval(timer)
      timer = undefined
    }
  }

  function trigger() {
    stop()
    countdown.value = seconds
    open.value = true
    timer = setInterval(() => {
      if (countdown.value > 1) {
        countdown.value -= 1
      } else {
        countdown.value = 0
        stop()
      }
    }, 1000)
  }

  function dismiss(busy = false) {
    if (busy) return
    stop()
    open.value = false
    countdown.value = 0
  }

  return { open, countdown, trigger, dismiss, stop }
}

// 管理审核与执行阶段的语法门禁及风险逐项勾选门禁。
export function useWorkReviewGate(
  kind: Ref<WorkKind>,
  detail: Ref<WorkDetail | undefined>,
  fallbackAudit: Ref<SQLAudit | undefined>,
) {
  const confirmedRisks = ref<string[]>([])
  const effectiveAudit = computed(() => detail.value?.audit ?? fallbackAudit.value)
  const syntaxValid = computed(() => {
    if (kind.value === 'access') return true
    return Boolean(effectiveAudit.value?.valid)
  })
  const requiredRisks = computed(() => {
    if (kind.value !== 'sql' || !effectiveAudit.value?.valid) return []
    return effectiveAudit.value.risks ?? []
  })
  const allRisksConfirmed = computed(() =>
    requiredRisks.value.every((r) => confirmedRisks.value.includes(r.id)),
  )
  const canApprove = computed(() =>
    Boolean(detail.value?.canReview && syntaxValid.value && allRisksConfirmed.value),
  )
  const canExecuteWork = computed(() =>
    Boolean(
      kind.value === 'changes' &&
        detail.value?.canExecute &&
        detail.value.item.status === '待执行' &&
        syntaxValid.value,
    ),
  )

  function toggleRisk(id: string) {
    if (confirmedRisks.value.includes(id)) {
      confirmedRisks.value = confirmedRisks.value.filter((item) => item !== id)
    } else {
      confirmedRisks.value = [...confirmedRisks.value, id]
    }
  }

  function toggleAllRisks(all: boolean) {
    confirmedRisks.value = all ? requiredRisks.value.map((r) => r.id) : []
  }

  function resetGate() {
    confirmedRisks.value = []
  }

  return {
    confirmedRisks,
    effectiveAudit,
    syntaxValid,
    requiredRisks,
    allRisksConfirmed,
    canApprove,
    canExecuteWork,
    toggleRisk,
    toggleAllRisks,
    resetGate,
  }
}
