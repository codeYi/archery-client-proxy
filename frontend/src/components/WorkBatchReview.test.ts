import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { describe, expect, it } from 'vitest'
import type { WorkBatchEntry } from '../bridge'
import {
  buildBatchActionPayload,
  classifyBatchEntries,
  collectBatchRiskItems,
  makeBatchRiskKey,
  summarizeBatchResult,
} from '../stores/workBatch'
import WorkBatchReview from './WorkBatchReview.vue'

const sampleEntries: WorkBatchEntry[] = [
  {
    key: '901',
    sourcePage: 0,
    detail: {
      item: {
        key: '901',
        title: '常规订单修正',
        group: 'PROD',
        owner: '黎明强',
        created: '2026-12-28 10:00:00',
        status: '待审批',
        stage: 'DBA',
        sqlType: 'DML',
      },
      id: '31',
      instance: 'PROD-mysql',
      database: 'commerce',
      sql: "UPDATE orders SET status = 'paid' WHERE id = 10;",
      sqlType: 'DML',
      tables: '',
      limit: 0,
      expires: '',
      flow: '主管 -> DBA',
      lastOperation: '',
      backup: '是',
      canReview: true,
      canExecute: false,
      audit: {
        valid: true,
        statementCount: 1,
        dmlCount: 1,
        ddlCount: 0,
        sqlType: 'DML',
        highRisk: false,
        risks: [],
      },
    },
  },
  {
    key: '902',
    sourcePage: 2,
    detail: {
      item: {
        key: '902',
        title: '批量状态订正',
        group: 'PROD',
        owner: '杨辰卓',
        created: '2026-12-28 10:05:00',
        status: '待审批',
        stage: 'DBA',
        sqlType: 'DML',
      },
      id: '32',
      instance: 'PROD-mysql',
      database: 'commerce',
      sql: "UPDATE orders SET status = 'paid';",
      sqlType: 'DML',
      tables: '',
      limit: 0,
      expires: '',
      flow: '主管 -> DBA',
      lastOperation: '',
      backup: '否',
      canReview: true,
      canExecute: false,
      audit: {
        valid: true,
        statementCount: 1,
        dmlCount: 1,
        ddlCount: 0,
        sqlType: 'DML',
        highRisk: true,
        risks: [
          {
            id: 's1_update_no_where',
            level: 'high',
            statement: 1,
            title: '无条件全表更新',
            detail: 'UPDATE 缺少 WHERE 条件',
          },
        ],
      },
    },
  },
  {
    key: '903',
    sourcePage: 1,
    detail: {
      item: {
        key: '903',
        title: '错误语法变更',
        group: 'PROD',
        owner: '杨腾飞',
        created: '2026-12-28 10:10:00',
        status: '待审批',
        stage: 'DBA',
      },
      id: '33',
      instance: 'PROD-mysql',
      database: 'commerce',
      sql: 'UPDATE orders SET WHERE;',
      tables: '',
      limit: 0,
      expires: '',
      flow: '主管 -> DBA',
      lastOperation: '',
      backup: '是',
      canReview: true,
      canExecute: false,
      audit: {
        valid: false,
        line: 1,
        column: 19,
        error: '语法错误',
        statementCount: 0,
        dmlCount: 0,
        ddlCount: 0,
        highRisk: false,
      },
    },
  },
]

describe('批量审核分类、风险强门禁与结果汇总', () => {
  it('批量通过时自动拦截 SQL 语法错误工单，汇总可执行工单风险项并构造 confirmedRisks', () => {
    const approveClass = classifyBatchEntries('sql', 'approve', sampleEntries)
    expect(approveClass.eligible.map((e) => e.key)).toEqual(['901', '902'])
    expect(approveClass.blocked).toHaveLength(1)
    expect(approveClass.blocked[0].key).toBe('903')
    expect(approveClass.blocked[0].reason).toContain('强门禁拦截')

    // 批量驳回时，语法错误但可审批的工单允许一并驳回
    const rejectClass = classifyBatchEntries('sql', 'reject', sampleEntries)
    expect(rejectClass.eligible.map((e) => e.key)).toEqual(['901', '902', '903'])
    expect(rejectClass.blocked).toHaveLength(0)

    const risks = collectBatchRiskItems('sql', 'approve', approveClass.eligible)
    expect(risks).toHaveLength(1)
    expect(risks[0].ticketId).toBe('32')
    expect(risks[0].risk.title).toBe('无条件全表更新')

    const payload = buildBatchActionPayload(
      'sql',
      'approve',
      approveClass.eligible,
      new Set([makeBatchRiskKey('902', 's1_update_no_where')]),
    )
    expect(payload[0].shown.confirmedRisks).toEqual([])
    expect(payload[1].sourcePage).toBe(2)
    expect(payload[1].shown.confirmedRisks).toEqual(['s1_update_no_where'])
  })

  it('准确汇总全部成功与部分失败的批量审核反馈', () => {
    expect(
      summarizeBatchResult('approve', {
        succeeded: 3,
        failed: 0,
        outcomes: [],
      }),
    ).toEqual({
      notice: '已批量通过 3 条工单',
      error: '',
    })

    const partial = summarizeBatchResult('reject', {
      succeeded: 2,
      failed: 1,
      outcomes: [
        { key: '1', id: '11', title: '申请A', owner: '张三', success: true },
        { key: '2', id: '12', title: '申请B', owner: '李四', success: true },
        { key: '3', id: '13', title: '申请C', owner: '王五', success: false, error: '工单已不在当前列表' },
      ],
    })
    expect(partial.notice).toBe('已批量驳回 2 条工单')
    expect(partial.error).toContain('#13「申请C」：工单已不在当前列表')
  })

  it('WorkBatchReview 清晰渲染门禁拦截清单、风险确认项及默认禁用的确认按钮', async () => {
    const html = await renderToString(
      h(WorkBatchReview, {
        kind: 'sql',
        action: 'approve',
        entries: sampleEntries,
        inspecting: false,
        busy: false,
        demo: false,
        fallbackItems: {},
      }),
    )

    expect(html).toContain('批量审批通过 · SQL 待审')
    expect(html).toContain('可执行 2 条')
    expect(html).toContain('已自动拦截/跳过 1 条不可批量通过的工单')
    expect(html).toContain('#33 错误语法变更')
    expect(html).toContain('SQL 风险强门禁汇总')
    expect(html).toContain('无条件全表更新')
    expect(html).toContain('请先确认全部 1 项 SQL 风险提醒')
    expect(html).toMatch(/<button[^>]*class="primary"[^>]*disabled[^>]*>/)
  })
})
