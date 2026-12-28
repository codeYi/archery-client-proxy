import { describe, expect, it } from 'vitest'
import { sqlChangeBatch, sqlStatement } from './sqlStatement'

describe('查询编辑器的单句提取', () => {
  it('优先使用选区，拒绝多条，跳过空语句和末尾的注释', () => {
    expect(sqlStatement('SELECT 0', 1, ' ; SELECT 2;; # 备注')).toBe('SELECT 2')
    expect(() => sqlStatement('', 0, 'SELECT 1; SELECT 2')).toThrow('一次')
    expect(() => sqlStatement('SELECT 0', 0, ' \n')).toThrow('输入 SQL')
  })

  it('按光标提取当前语句，末尾空行仍选中最后一条', () => {
    const text = 'SELECT 1;\nSELECT 2;\n'
    expect(sqlStatement(text, 8)).toBe('SELECT 1')
    expect(sqlStatement(text, 12)).toBe('SELECT 2')
    expect(sqlStatement(text, text.length)).toBe('SELECT 2')
  })

  it('跳过字符串、标识符和注释中的分号，保留原始文本', () => {
    const query = "/* ; */ SELECT ';', 'x'';y', 'x\\';y', \"a;b\", `c;d` -- ;\r\nFROM t # ;\nWHERE n=1"
    expect(sqlStatement(query + '; SELECT 2', 12)).toBe(query)
    expect(sqlStatement(query + '; SELECT 2', query.length + 3)).toBe('SELECT 2')
    expect(sqlStatement('SELECT 2--1; SELECT 3', 17)).toBe('SELECT 3')
  })

  it('拒绝纯注释或未完成的语句，不影响其他语句', () => {
    expect(() => sqlStatement('-- 测试\n/*空*/', 2)).toThrow('输入 SQL')
    expect(() => sqlStatement("SELECT 'abc;", 0)).toThrow('引号')
    expect(() => sqlStatement('SELECT 1 /*', 0)).toThrow('注释')
    expect(sqlStatement("SELECT 1; SELECT 'abc", 0)).toBe('SELECT 1')
  })

  it('SQL 上线脚本提取支持多条分号分隔语句选区与全量提取', () => {
    const multi = "UPDATE orders SET status='paid' WHERE id=1;\nDELETE FROM orders_tmp WHERE id=1;"
    expect(sqlChangeBatch(multi)).toBe(multi)
    expect(sqlChangeBatch('SELECT 1;\n' + multi, multi + ';')).toBe(multi)
    expect(() => sqlChangeBatch("UPDATE orders SET note='unclosed")).toThrow('引号')
  })
})
