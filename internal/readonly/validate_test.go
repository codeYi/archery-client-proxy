package readonly

import "testing"

func TestValidate(t *testing.T) {
	for _, s := range []string{"SELECT 1;", "select o.id, count(*), sum(price) from orders o group by o.id limit 20", "/* 报表 */ SELECT 'a;b', now(), date_format(created_at,'%Y') FROM orders", "EXPLAIN SELECT id FROM t", "SHOW CREATE TABLE t", "SELECT 1 UNION SELECT 2", "WITH a AS (SELECT id FROM t) SELECT id FROM a", "SELECT * FROM t WHERE id IN (SELECT id FROM b)"} {
		if err := Validate(s); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	for _, s := range []string{"", "UPDATE t SET v=1", "DELETE FROM t", "CALL f()", "SELECT 1; SELECT 2", "select 1 into outfile 'x'", "SELECT 1 FOR UPDATE", "SELECT @x:=1", "SELECT somefunc(1)", "SELECT (SELECT sleep(1))", "select t.abs(1)", "EXPLAIN DELETE FROM t", "EXPLAIN ANALYZE SELECT 1", "/*! SELECT 1 */", "SHOW GRANTS"} {
		if Validate(s) == nil {
			t.Errorf("未拦截 %s", s)
		}
	}
}
