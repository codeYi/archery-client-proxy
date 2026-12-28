import type {
  SQLRisk,
  WorkBatchActionItem,
  WorkBatchEntry,
  WorkBatchResult,
  WorkItem,
  WorkKind,
} from '../bridge'

export type BatchReviewAction = 'approve' | 'reject'

export type BlockedBatchEntry = {
  key: string
  id: string
  title: string
  owner: string
  reason: string
}

export type BatchRiskItem = {
  compositeId: string
  entryKey: string
  ticketId: string
  ticketTitle: string
  owner: string
  risk: SQLRisk
}

export function makeBatchRiskKey(entryKey: string, riskId: string): string {
  return entryKey + '::' + riskId
}

export function classifyBatchEntries(
  kind: WorkKind,
  action: BatchReviewAction,
  entries: WorkBatchEntry[],
  fallbackItems: Record<string, WorkItem> = {},
  excludedKeys: Set<string> = new Set(),
): {
  eligible: WorkBatchEntry[]
  blocked: BlockedBatchEntry[]
} {
  const eligible: WorkBatchEntry[] = []
  const blocked: BlockedBatchEntry[] = []

  for (const entry of entries) {
    if (excludedKeys.has(entry.key)) continue
    const fallback = fallbackItems[entry.key]
    const id = entry.detail?.id || entry.key
    const title = entry.detail?.item?.title || fallback?.title || '工单 #' + id
    const owner = entry.detail?.item?.owner || fallback?.owner || ''

    if (entry.error) {
      blocked.push({ key: entry.key, id, title, owner, reason: entry.error })
      continue
    }
    if (!entry.detail?.canReview) {
      blocked.push({
        key: entry.key,
        id,
        title,
        owner,
        reason: '当前账号不可审批该工单或审批节点已变化',
      })
      continue
    }
    if (action === 'approve' && kind === 'sql' && !entry.detail.audit?.valid) {
      const lineInfo = entry.detail.audit?.line
        ? `（第 ${entry.detail.audit.line} 行）`
        : ''
      blocked.push({
        key: entry.key,
        id,
        title,
        owner,
        reason:
          '强门禁拦截' +
          lineInfo +
          '：' +
          (entry.detail.audit?.error || 'SQL 语法或范围校验未通过，请驳回修改'),
      })
      continue
    }
    eligible.push(entry)
  }

  return { eligible, blocked }
}

export function collectBatchRiskItems(
  kind: WorkKind,
  action: BatchReviewAction,
  eligible: WorkBatchEntry[],
): BatchRiskItem[] {
  if (kind !== 'sql' || action !== 'approve') return []
  const items: BatchRiskItem[] = []
  for (const entry of eligible) {
    const risks = entry.detail.audit?.risks ?? []
    for (const risk of risks) {
      items.push({
        compositeId: makeBatchRiskKey(entry.key, risk.id),
        entryKey: entry.key,
        ticketId: entry.detail.id || entry.key,
        ticketTitle: entry.detail.item.title,
        owner: entry.detail.item.owner,
        risk,
      })
    }
  }
  return items
}

export function buildBatchActionPayload(
  kind: WorkKind,
  action: BatchReviewAction,
  eligible: WorkBatchEntry[],
  confirmedCompositeIds: Set<string>,
): WorkBatchActionItem[] {
  return eligible.map((entry) => {
    if (kind !== 'sql' || action !== 'approve') {
      return { sourcePage: entry.sourcePage, shown: entry.detail }
    }
    const risks = entry.detail.audit?.risks ?? []
    const confirmedRisks = risks
      .filter((r) => confirmedCompositeIds.has(makeBatchRiskKey(entry.key, r.id)))
      .map((r) => r.id)
    return {
      sourcePage: entry.sourcePage,
      shown: {
        ...entry.detail,
        confirmedRisks,
      },
    }
  })
}

export function summarizeBatchResult(
  action: BatchReviewAction,
  result: WorkBatchResult,
): { notice: string; error: string } {
  const verb = action === 'approve' ? '通过' : '驳回'
  const notice =
    result.succeeded > 0 ? `已批量${verb} ${result.succeeded} 条工单` : ''
  if (result.failed <= 0) {
    return { notice, error: '' }
  }
  const details = result.outcomes
    .filter((o) => !o.success)
    .slice(0, 5)
    .map((o) => `#${o.id || o.key}${o.title ? '「' + o.title + '」' : ''}：${o.error || '处理失败'}`)
  const more = result.failed > 5 ? ` 等共 ${result.failed} 条` : ''
  return {
    notice,
    error: `有 ${result.failed} 条工单未能${verb}（${details.join('；')}${more}）`,
  }
}
