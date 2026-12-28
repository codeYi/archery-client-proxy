import { expect, it } from 'vitest'
import { referencedTables } from './sqlCompletion'

const tables = ['orders', 'customers', '中文表']
function refs(sql: string, alias?: string) {
  return referencedTables(sql, sql.length, 'shop', tables, alias)
}

it('根据当前语句和别名补全，不混入其他库或字符串里的表', () => {
  expect(
    refs(
      "select * from customers; SELECT 'FROM customers' FROM shop.orders AS o /* JOIN customers */ WHERE o.",
      'O',
    ),
  ).toEqual(['orders'])
  expect(refs('SELECT * FROM other.orders o WHERE o.', 'o')).toEqual([])
  expect(refs('SELECT * FROM unknown')).toEqual([])
  expect(refs('SELECT * FROM `中文表` AS t WHERE t.', 't')).toEqual(['中文表'])
})
it('联表字段跟随限定名和写入目标', () => {
  const join = 'SELECT * FROM orders o JOIN customers c ON c.id=o.customer_id'
  expect(refs(join)).toEqual(['orders', 'customers'])
  expect(refs(join, 'c')).toEqual(['customers'])
  expect(refs('UPDATE orders SET ')).toEqual(['orders'])
  expect(refs('INSERT INTO customers (')).toEqual(['customers'])
  expect(refs('DELETE FROM orders WHERE ')).toEqual(['orders'])
  expect(refs('ALTER TABLE orders DROP COLUMN ')).toEqual(['orders'])
})
