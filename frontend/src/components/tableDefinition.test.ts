import { describe, expect, it } from 'vitest'
import { tableDefinition } from './tableDefinition'

describe('表结构展示', () => {
  it('保留字段精度、引号、默认值、注释和复合索引', () => {
    const result = tableDefinition(
      'CREATE TABLE `orders` (\n' +
        "  `order_id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '订单编号',\n" +
        "  `owner` varchar(20) DEFAULT NULL COMMENT 'O''Brien, 名字含()及空格',\n" +
        "  `amount` decimal(12,2) NOT NULL DEFAULT '0.00',\n" +
        "  `state` enum('待支付','待, 发货') DEFAULT '待支付',\n" +
        '  PRIMARY KEY (`order_id`),\n' +
        "  UNIQUE KEY `idx_name` (`owner`(8),`state` DESC) USING BTREE COMMENT '复合索引'\n" +
        ') ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;',
    )
    expect(result?.fields).toHaveLength(4)
    expect(result?.fields[0]).toMatchObject({
      type: 'bigint unsigned',
      nullable: false,
      primary: true,
      auto: true,
    })
    expect(result?.fields[1]).toMatchObject({
      comment: "O'Brien, 名字含()及空格",
      nullable: true,
      defaultValue: 'NULL',
    })
    expect(result?.fields[2]).toMatchObject({ type: 'decimal(12,2)', defaultValue: "'0.00'" })
    expect(result?.fields[3].type).toBe("enum('待支付','待, 发货')")
    expect(result?.indexes[1]).toEqual({
      name: 'idx_name',
      kind: '唯一索引',
      columns: '`owner`(8),`state` DESC',
      method: 'BTREE',
      comment: '复合索引',
    })
  })

  it('处理生成列、转义表名、复合主键，排除外键约束', () => {
    const result = tableDefinition(
      'CREATE TABLE `foo()` (' +
        '`a` int NOT NULL, `b``b` decimal(10, 4), `c` int GENERATED ALWAYS AS ((`a` + 1)) STORED,' +
        'PRIMARY KEY (`a`,`b``b`),' +
        'CONSTRAINT `fk` FOREIGN KEY (`a`) REFERENCES `parent` (`id`))',
    )
    expect(result?.fields.filter((f) => f.primary).map((f) => f.name)).toEqual(['a', 'b`b'])
    expect(result?.fields[2].type).toBe('int')
    expect(result?.fields[2].generated).toBe(true)
    expect(result?.indexes).toHaveLength(1)
  })

  it('主键前缀仍定位原字段，联合主键有未识别的字段时不能只使用剩余部分', () => {
    const ddl = 'CREATE TABLE t (tenant int, sku varchar(40), PRIMARY KEY (tenant, `sku`(8)))'
    expect(tableDefinition(ddl)?.fields.map((f) => f.primary)).toEqual([true, true])
    expect(tableDefinition(ddl.replace('`sku`(8)', '`other`'))).toBeNull()
  })

  it('视图、空结果或不完整 DDL 回退至原始文本', () => {
    expect(tableDefinition('CREATE VIEW v AS SELECT 1')).toBeNull()
    expect(tableDefinition('')).toBeNull()
    expect(tableDefinition("CREATE TABLE `t` (`x` varchar(10) COMMENT 'test)")).toBeNull()
  })
})
