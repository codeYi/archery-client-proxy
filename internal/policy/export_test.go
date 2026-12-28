package policy_test

import (
	"strings"
	"testing"

	"archery-desktop/internal/policy"
	"archery-desktop/internal/readonly"
)

func checkExport(q string) error {
	stmt, _, e := readonly.Parse(q)
	if e != nil {
		return e
	}
	return policy.CheckExport(stmt)
}

func TestExportFiltered(t *testing.T) {
	for _, q := range []string{
		"SELECT id FROM orders WHERE id=123",
		"SELECT * FROM orders WHERE (1=1 AND (id = 1)) OR (3 < id AND id <= 10);",
		"SELECT id FROM orders WHERE status IN ('待处理', '完成') ORDER BY id LIMIT 50",
		"SELECT * FROM orders WHERE region LIKE '华%' AND created_at IS NOT NULL",
		"SELECT * FROM orders WHERE code LIKE 'S%'",
		"SELECT * FROM orders WHERE created_at BETWEEN '2025-01-01' AND '2025-02-01'",
		"SELECT * FROM orders WHERE DATE(created_at) = CURDATE()",
		"SELECT * FROM orders WHERE created_at >= DATE_SUB(NOW(),INTERVAL 1 DAY)",
		"SELECT * FROM orders WHERE updated_at IS NULL",
		"SELECT * FROM orders WHERE closed IS FALSE",
		"SELECT * FROM orders WHERE NOT (id=3 OR id=5)",
		"SELECT * FROM orders WHERE id IN (SELECT id FROM archived)",
		"SELECT * FROM orders WHERE NOT (1=0) AND abs(total) > 1+2",
		"SELECT * FROM orders WHERE CAST(id AS CHAR)='0001'",
		"SELECT * FROM orders WHERE active AND status<>-1",
		"SELECT a.id FROM orders a JOIN accounts b ON a.uid=b.id WHERE b.name='张三'",
		"WITH a AS (SELECT id FROM orders) SELECT id FROM a WHERE id > 20",
		"SELECT * FROM (SELECT * FROM orders) t WHERE t.id=3",
		"SELECT id FROM orders WHERE id=2 UNION ALL (SELECT id FROM archived WHERE id=3 UNION SELECT id FROM t WHERE id=4)",
	} {
		if err := checkExport(q); err != nil {
			t.Errorf("未通过 %q，%v", q, err)
		}
	}
}

func TestExportRejectUnfiltered(t *testing.T) {
	for _, q := range []string{
		"", "SELECT * FROM orders WHERE", "SELECT * FROM orders WHERE id=1; SELECT 1",
		"SHOW TABLES", "EXPLAIN SELECT * FROM orders WHERE id=1",
		"SELECT * FROM orders WHERE id=1 FOR UPDATE",
		"SELECT * FROM orders WHERE id=1 AND sleep(1)",
		"SELECT * FROM orders LIMIT 1", "SELECT 'where id=1' FROM orders",
		"SELECT * FROM orders /* WHERE id=1 */", "SELECT * FROM orders -- WHERE id=1\n",
		"SELECT * FROM orders GROUP BY id HAVING id=1",
		"SELECT * FROM (SELECT * FROM orders WHERE id=1) t",
		"SELECT (SELECT COUNT(*) FROM orders WHERE id=1) FROM orders",
		"WITH a AS (SELECT id FROM orders WHERE id=1) SELECT id FROM a",
		"SELECT * FROM orders WHERE EXISTS (SELECT id FROM orders WHERE id=1)",
		"SELECT * FROM orders WHERE 1 IN (SELECT id FROM orders WHERE id=1)",
		"SELECT * FROM orders WHERE id=1 UNION ALL SELECT * FROM archived",
		"SELECT * FROM archived UNION SELECT * FROM orders WHERE id=1",
		"SELECT * FROM orders WHERE id=1 UNION ALL (SELECT * FROM archived WHERE id=1 UNION SELECT * FROM t LIMIT 1)",
	} {
		if checkExport(q) == nil {
			t.Errorf("未拦截 %q", q)
		}
	}
}

func TestExportRejectIneffectiveFilter(t *testing.T) {
	for _, condition := range []string{
		"1", "1=1", "TRUE", "'id = 4'", "(2+3)>1", "NOW() IS NOT NULL",
		"id=id", "a.id=(ID)", "id <=> id", "id=(id+0)", "id IN (id)",
		"id IS NULL OR id IS NOT NULL", "id IS TRUE OR id IS NOT TRUE",
		"id OR NOT id", "id IS FALSE OR id IS TRUE", "id<5 OR id>=5",
		"id=3 OR (id<>3)", "(id = 1 OR id < 1) OR 1 < ID",
		"id IN (1) OR id <> 1", "id IN (1,2) OR id NOT IN (1,2)",
		"id BETWEEN 1 AND 2 OR id NOT BETWEEN 1 AND 2",
		"status LIKE 'A%' OR status NOT LIKE 'A%'",
		"status LIKE '%%'", "status LIKE '%'", "id BETWEEN id AND id",
		"id>10 OR TRUE", "1=1 OR (id=3 AND id=4)", "NOT (id=1 AND 1=0)",
		"id=3 OR (id=id AND TRUE)", "id=3 OR id=4 OR 'a'='a'",
		"id=3 OR (id=4 OR EXISTS (SELECT id FROM t WHERE id=1))",
		"id=?", "id=NULL", "IF(id,1,1)=1",
	} {
		if checkExport("SELECT * FROM orders a WHERE "+condition) == nil {
			t.Errorf("未拦截 %q", condition)
		}
	}
}

func TestExportErrorOmitsSQL(t *testing.T) {
	err := checkExport("SELECT * FROM orders WHERE id='customer-secret")
	if err == nil || strings.Contains(err.Error(), "customer-secret") {
		t.Errorf("错误信息应避免包含 SQL，得到 %v", err)
	}
}
