import { h, ref } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SQLAudit, WorkDetail, WorkKind } from '../bridge'
import { buildNumberedWarnings, useRiskCountdown, useWorkReviewGate } from '../stores/sqlDeploy'
import ChangeDialog from './ChangeDialog.vue'
import SqlAuditCard from './SqlAuditCard.vue'
import WorkPanel from './WorkPanel.vue'

afterEach(() => {
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

const highRiskAudit: SQLAudit = {
  valid: true,
  statementCount: 1,
  dmlCount: 1,
  ddlCount: 0,
  sqlType: 'DML',
  tables: ['orders'],
  operations: ['UPDATE'],
  highRisk: true,
  risks: [
    {
      id: 's1_update_no_where',
      level: 'high',
      statement: 1,
      title: '无条件全表更新',
      detail: '第 1 条语句：UPDATE 表 orders 缺少 WHERE 条件，执行后将更新全表所有记录',
    },
    {
      id: 'ticket_prod_env',
      level: 'medium',
      statement: 0,
      title: '生产环境变更',
      detail: '目标实例 PROD:AuroraMySQL-8.0-AWS 属于生产环境，请确认执行窗口与应急方案',
    },
  ],
}

describe('SQL 上线申请弹窗、高危红框提醒与审核强门禁', () => {
  it('上线申请使用与查询权限相同的居中弹窗，返回工作台后不显示底栏', async () => {
    const source = {
      sql: "UPDATE orders SET status = 'paid'",
      instance: 'PROD:AuroraMySQL-8.0-AWS',
      database: 'commerce',
    }
    const render = (visible: boolean) =>
      renderToString(
        h(ChangeDialog, {
          source,
          editorContext: { ...source, sql: 'SELECT * FROM orders' },
          visible,
          demo: false,
        }),
      )
    const html = await render(true)
    expect(html).toContain('class="overlay"')
    expect(html).toContain('class="modal change"')
    expect(html).toContain('role="dialog" aria-modal="true" aria-label="SQL 上线申请"')
    expect(html).not.toMatch(/deploy-drawer|向下折叠|向上展开/)
    expect(html).toContain('从编辑器带入 SQL')
    expect(html).toContain('开启备份（推荐）')
    expect(html).toContain('语法校验并预检')
    expect(html).toContain('UPDATE orders SET status =')
    expect(await render(false)).not.toContain('SQL 上线申请')
  })

  it('无条件更新触发高危红色提醒：枚举 1、2、3 风险项并强制 3s 倒计时后才允许提交', () => {
    vi.useFakeTimers()
    const warnings = buildNumberedWarnings(
      {
        group: '生产组',
        instance: 'PROD:AuroraMySQL-8.0-AWS',
        database: 'commerce',
        noBackup: false,
      },
      { affected: 24000, audit: highRiskAudit },
    )
    expect(warnings.length).toBeGreaterThanOrEqual(3)
    expect(warnings[0]).toContain('无条件全表更新')
    expect(warnings[0]).toContain('缺少 WHERE 条件')
    expect(warnings[1]).toContain('生产环境变更')
    expect(warnings[2]).toContain('24000 行')

    const gate = useRiskCountdown(3)
    expect(gate.open.value).toBe(false)
    expect(gate.countdown.value).toBe(0)

    gate.trigger()
    expect(gate.open.value).toBe(true)
    expect(gate.countdown.value).toBe(3)

    vi.advanceTimersByTime(1000)
    expect(gate.countdown.value).toBe(2)

    vi.advanceTimersByTime(1000)
    expect(gate.countdown.value).toBe(1)

    vi.advanceTimersByTime(1000)
    expect(gate.countdown.value).toBe(0)
    expect(gate.open.value).toBe(true)

    gate.dismiss(true) // 提交忙碌中不可误关
    expect(gate.open.value).toBe(true)
    gate.dismiss(false)
    expect(gate.open.value).toBe(false)
  })

  it('审核强门禁：语法报错硬拦截禁止通过与执行；存在风险项时必须逐项勾选全部风险才解锁通过', () => {
    const kind = ref<WorkKind>('sql')
    const detail = ref<WorkDetail>({
      item: {
        key: '901',
        title: '生产订单状态修复',
        group: '生产组',
        owner: '张三',
        created: '2026-12-28 15:50:00',
        status: '待审批',
        stage: 'DBA',
        sqlType: 'DML',
      },
      id: '37',
      instance: 'PROD:AuroraMySQL-8.0-AWS',
      database: 'commerce',
      sql: "UPDATE orders SET status = 'paid'",
      sqlType: 'DML',
      tables: '',
      limit: 0,
      expires: '',
      flow: '研发主管 -> DBA',
      lastOperation: '',
      backup: '是',
      canReview: true,
      canExecute: false,
      audit: {
        valid: false,
        line: 1,
        column: 28,
        error: '请检查此处的 MySQL 语法、引号或括号',
        statementCount: 0,
        dmlCount: 0,
        ddlCount: 0,
        highRisk: false,
      },
    })
    const fallback = ref<SQLAudit>()
    const gate = useWorkReviewGate(kind, detail, fallback)

    // 1. 语法错误 -> 报错禁批
    expect(gate.syntaxValid.value).toBe(false)
    expect(gate.canApprove.value).toBe(false)

    // 2. 语法合法但命中 2 项风险 -> 未勾选及部分勾选均禁止通过，全部勾选才允许通过
    detail.value = { ...detail.value!, audit: highRiskAudit }
    expect(gate.syntaxValid.value).toBe(true)
    expect(gate.requiredRisks.value).toHaveLength(2)
    expect(gate.canApprove.value).toBe(false)

    gate.toggleRisk('s1_update_no_where')
    expect(gate.allRisksConfirmed.value).toBe(false)
    expect(gate.canApprove.value).toBe(false)

    gate.toggleRisk('ticket_prod_env')
    expect(gate.allRisksConfirmed.value).toBe(true)
    expect(gate.canApprove.value).toBe(true)

    // 取消其中一项后重新锁死通过门禁
    gate.toggleRisk('s1_update_no_where')
    expect(gate.canApprove.value).toBe(false)

    // 一键全部确认 / 清空
    gate.toggleAllRisks(true)
    expect(gate.canApprove.value).toBe(true)
    expect(gate.confirmedRisks.value).toEqual(['s1_update_no_where', 'ticket_prod_env'])

    // 3. 执行阶段强门禁：必须处于终审通过「待执行」且语法校验通过才允许执行
    kind.value = 'changes'
    detail.value = {
      ...detail.value!,
      canReview: false,
      canExecute: true,
      item: { ...detail.value!.item, status: '待审批' },
    }
    expect(gate.canExecuteWork.value).toBe(false)

    detail.value = {
      ...detail.value!,
      item: { ...detail.value!.item, status: '待执行' },
    }
    expect(gate.canExecuteWork.value).toBe(true)

    detail.value = {
      ...detail.value!,
      audit: { ...highRiskAudit, valid: false, error: '语法错误' },
    }
    expect(gate.canExecuteWork.value).toBe(false)
  })

  it('SqlAuditCard 与 WorkPanel 精确渲染语法错误门禁、风险勾选清单与工单通知', async () => {
    const validCard = await renderToString(
      h(SqlAuditCard, {
        audit: highRiskAudit,
        backup: '否',
        checkable: true,
        confirmed: ['s1_update_no_where'],
      }),
    )
    expect(validCard).toContain('MySQL 语法校验通过')
    expect(validCard).toContain('1.')
    expect(validCard).toContain('2.')
    expect(validCard).toContain('无条件全表更新')
    expect(validCard).toContain('备份：否')
    expect(validCard).toContain('已核对 1 / 2')
    expect(validCard).toContain('强门禁要求：审核通过前须逐项核实并勾选确认全部风险提醒')

    const invalidCard = await renderToString(
      h(SqlAuditCard, {
        audit: {
          valid: false,
          line: 2,
          column: 14,
          error: '请检查此处的 MySQL 语法、引号或括号',
          statementCount: 0,
          dmlCount: 0,
          ddlCount: 0,
          highRisk: false,
        },
      }),
    )
    expect(invalidCard).toContain('强门禁拦截：SQL 语法或范围校验未通过')
    expect(invalidCard).toContain('第 2 行，第 14 列')

    const panelHtml = await renderToString(
      h(WorkPanel, {
        start: 'changes',
        counts: { sql: 3, access: 1 },
        demo: true,
        submitted: '501',
      }),
    )
    expect(panelHtml).toContain('审批与 SQL 上线')
    expect(panelHtml).toContain('已提交 SQL 上线工单 #501')
    expect(panelHtml).toContain('上线工单')
  })
})
