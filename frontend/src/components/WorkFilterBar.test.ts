import { h } from 'vue'
import { renderToString } from 'vue/server-renderer'
import { expect, it } from 'vitest'
import WorkFilterBar from './WorkFilterBar.vue'

it('展示两类待审共用的自定义条件标签、用户数量以及激活的多选申请人摘要，并安全转义文本', async () => {
  const html = await renderToString(
    h(WorkFilterBar, {
      kind: 'access',
      kindLabel: '权限待审',
      tabFilters: {
        activeId: 'erp',
        presets: [
          { id: 'erp', name: 'ERP组<core>', users: ['黎明强', '杨辰卓', '甯明洁'] },
          { id: 'bi', name: '数据分析', users: ['杨腾飞'] },
        ],
      },
      candidates: [
        { user: '杨辰卓', count: 8 },
        { user: '黎明强', count: 3 },
      ],
      loadingUsers: false,
      saving: false,
      demo: false,
    }),
  )

  expect(html).toContain('快捷查询')
  expect(html).toContain('SQL 待审与权限待审共用')
  expect(html).toContain('全部')
  expect(html).toContain('ERP组&lt;core&gt;')
  expect(html).not.toContain('ERP组<core>')
  expect(html).toContain('数据分析')
  expect(html).toContain('自定义条件')
  expect(html).toContain('申请人（3）：黎明强、杨辰卓、甯明洁')
  expect(html).toContain('修改人员')
  expect(html).toContain('查看全部')
})

it('未选中自定义条件时默认高亮「全部」，不展示条件摘要栏', async () => {
  const html = await renderToString(
    h(WorkFilterBar, {
      kind: 'sql',
      kindLabel: 'SQL 待审',
      tabFilters: {
        activeId: '',
        presets: [{ id: 'dba', name: '核心交易线', users: ['赖伟祥'] }],
      },
      candidates: [],
      loadingUsers: false,
      saving: false,
      demo: true,
    }),
  )

  expect(html).toContain('核心交易线')
  expect(html).toContain('管理')
  expect(html).not.toContain('申请人（')
})
