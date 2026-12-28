import { describe, expect, it } from 'vitest'
import type { Reply } from '../bridge'
import {
  clearSelection,
  createSelection,
  exportView,
  selectRows,
  setVisibility,
} from '../stores/selection'
import { selectedSql } from './rowSql'

const ddl =
  'CREATE TABLE `inv``stock` (' +
  '`id` bigint unsigned NOT NULL, `sku` varchar(20), `name` varchar(90), ' +
  '`amount` decimal(20,6), `total` decimal(20,6) GENERATED ALWAYS AS ((`amount` * 2)) STORED, ' +
  'PRIMARY KEY (`id`,`sku`))'

function result(): Reply {
  return {
    id: 'snapshot',
    exportReason: '',
    queried: {
      instance: 'a',
      database: 'db',
      table: 'inv`stock',
      columns: ['ID', 'sku', 'name', 'amount', 'total'],
    },
    data: {
      columns: ['编号', 'sku', 'name', 'amount', 'total'],
      rows: [
        ['9007199254740993123', '0007', "O'Brien\\A\n\t\r\0\x1a", '-0.123400', '-0.246800'],
        ['20', '甲', 'NULL', '1.00', '2.00'],
        ['10', '', null, null, null],
      ],
      duration: '0.1',
      delay: '',
      masked: false,
      ruleHit: false,
    },
  }
}
function select(reply: Reply, ids = [0]) {
  const selection = createSelection()
  selectRows(selection, reply.data.rows.length, 'check', ids)
  return exportView(selection, reply.data.rows)
}

describe('复制勾选结果为 SQL', () => {
  it('INSERT 使用原字段名，保留大整数、小数、前导零和转义，跳过生成列', () => {
    const reply = result()
    expect(selectedSql('INSERT', reply, select(reply, [0, 2]), ddl)).toBe(
      "INSERT INTO `db`.`inv``stock` (`id`, `sku`, `name`, `amount`) VALUES (9007199254740993123, '0007', 'O''Brien\\\\A\\n\\t\\r\\0\\Z', -0.123400);\n" +
        "INSERT INTO `db`.`inv``stock` (`id`, `sku`, `name`, `amount`) VALUES (10, '', NULL, NULL);",
    )
  })

  it('UPDATE 仅设置非主键字段，区分 NULL 和字符串，使用全部主键', () => {
    const reply = result()
    expect(selectedSql('UPDATE', reply, select(reply, [1, 2]), ddl)).toBe(
      "UPDATE `db`.`inv``stock` SET `name` = 'NULL', `amount` = 1.00 WHERE `id` = 20 AND `sku` = '甲';\n" +
        "UPDATE `db`.`inv``stock` SET `name` = NULL, `amount` = NULL WHERE `id` = 10 AND `sku` = '';",
    )
  })

  it('DELETE 按当前排序包含筛选隐藏的勾选，等待表结构期间修改勾选不改变范围', () => {
    const reply = result()
    const selection = createSelection()
    selectRows(selection, 3, 'check')
    selectRows(selection, 3, 'uncheck', [1])
    selection.sort = [{ column: 0, direction: 'asc' }]
    setVisibility(selection, new Int32Array([0]))
    const view = exportView(selection, reply.data.rows)
    clearSelection(selection)
    expect(selectedSql('DELETE', reply, view, ddl)).toBe(
      "DELETE FROM `db`.`inv``stock` WHERE `id` = 10 AND `sku` = '';\n" +
        "DELETE FROM `db`.`inv``stock` WHERE `id` = 9007199254740993123 AND `sku` = '0007';",
    )
  })

  it.each(['UPDATE', 'DELETE'] as const)('%s 在没有完整、有效的主键时拒绝整批生成', (kind) => {
    const reply = result()
    const build = (schema = ddl) => selectedSql(kind, reply, select(reply, [0, 1]), schema)
    expect(() => build(ddl.replace(/, PRIMARY KEY.*/, ')'))).toThrow('主键')
    const partial = ddl.replace('PRIMARY KEY (`id`,`sku`)', 'group_id int, PRIMARY KEY (id,group_id)')
    expect(() => build(partial)).toThrow('全部主键字段（id、group_id）')
    reply.data.rows[1][0] = null
    expect(() => build()).toThrow('主键')
    reply.data.rows[1][0] = '1 OR 1=1'
    expect(() => build()).toThrow('数值')
    reply.data.masked = true
    expect(() => build()).toThrow('脱敏')
  })

  it('没有勾选、结果列不明确、字段重复或表结构不可识别时不生成 SQL', () => {
    const reply = result()
    const build = () => selectedSql('INSERT', reply, select(reply), ddl)
    expect(() => selectedSql('INSERT', reply, select(reply, []), ddl)).toThrow('勾选')
    expect(() => selectedSql('INSERT', reply, select(reply), 'CREATE VIEW v AS SELECT 1')).toThrow(
      '表结构',
    )
    reply.queried!.columns![1] = 'Id'
    expect(build).toThrow('重复')
    reply.queried!.columns![1] = 'other'
    expect(build).toThrow('字段')
    delete reply.queried
    expect(build).toThrow('单表')
  })

  it('仅选择主键时仍能生成 DELETE，不能生成空 SET', () => {
    const reply = result()
    const schema = 'CREATE TABLE t (id bigint PRIMARY KEY)'
    reply.queried = { instance: 'a', database: 'db', table: 't', columns: ['id'] }
    reply.data.columns = ['id']
    reply.data.rows = [['99']]
    expect(selectedSql('DELETE', reply, select(reply), schema)).toBe(
      'DELETE FROM `db`.`t` WHERE `id` = 99;',
    )
    expect(() => selectedSql('UPDATE', reply, select(reply), schema)).toThrow('非主键')
  })
})
