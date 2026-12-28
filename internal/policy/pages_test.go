package policy_test

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"archery-desktop/internal/policy"
	"archery-desktop/internal/readonly"
)

const ordered = "SELECT id FROM orders WHERE id > 2 ORDER BY id"

func TestPagePlan(t *testing.T) {
	for _, tc := range []struct {
		suffix        string
		offset, limit int
	}{
		{"", 0, -1}, {"; -- LIMIT 5", 0, -1}, {" # LIMIT 20 ;", 0, -1},
		{" LIMIT 13", 0, 13}, {" LIMIT 7, 13; # LIMIT 99", 7, 13},
		{" LiMiT 13 oFfSeT 7", 7, 13},
		{" FETCH FIRST 13 ROWS ONLY", 0, 13},
		{" LIMIT /* LIMIT 3 */ 13 OFFSET\n7 /* LIMIT 4 */;", 7, 13},
		{" LIMIT 7, -- 注释 LIMIT 5\n13 # LIMIT 3;", 7, 13},
	} {
		plan, err := policy.PlanPages(ordered + tc.suffix)
		if err != nil || plan.Offset != tc.offset || plan.Limit != tc.limit {
			t.Fatalf("外层范围错误 %q：%+v，%v", tc.suffix, plan, err)
		}
		for _, pos := range [][2]int{{0, 6}, {6, 6}, {12, 1}} {
			done, take := pos[0], pos[1]
			sql, err := plan.SQL(done, take)
			if err != nil || sql != fmt.Sprintf("%s\nLIMIT %d, %d", ordered, plan.Offset+done, take) {
				t.Fatalf("分页错误 %q：%q，%v", tc.suffix, sql, err)
			}
			if err = readonly.Validate(sql); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestPagePreservesSQL(t *testing.T) {
	for _, base := range []string{
		"SELECT id AS `LIMIT ``;`, 'a\\'b; LIMIT 8', \"#;LIMIT\" FROM orders WHERE name = 'x''y' ORDER BY id",
		"SELECT id FROM (SELECT id FROM orders ORDER BY id LIMIT 3) t WHERE id > 1 ORDER BY id",
		"WITH t AS (SELECT id FROM orders WHERE id > 1 ORDER BY id LIMIT 3 OFFSET 1) SELECT * FROM t WHERE id > 2 ORDER BY 1",
		"SELECT id FROM orders WHERE id>3 UNION ALL SELECT id FROM archived WHERE id>7 ORDER BY id",
		"SELECT a.id, b.id FROM orders a JOIN order_lines b ON b.order_id=a.id WHERE a.id>1 ORDER BY a.id DESC, b.id",
		"SELECT id, 'C:\\\\work\\\\x' AS 路径 FROM orders /* ; LIMIT 4 */ WHERE id>3 ORDER BY id",
		"SELECT id FROM orders WHERE id>1 -- LIMIT 19 ;\nORDER BY id",
		"SELECT item_limit AS shown_limit FROM orders WHERE id>1 ORDER BY shown_limit",
	} {
		plan, err := policy.PlanPages(base + " LIMIT 4 OFFSET 7; -- 结束")
		if err != nil {
			t.Fatalf("无法解析 %q，%v", base, err)
		}
		got, err := plan.SQL(2, 2)
		if err != nil || got != base+"\nLIMIT 9, 2" {
			t.Fatalf("错误改动了查询正文，得到 %q，%v", got, err)
		}
	}
}

func TestPageRejectUnsafe(t *testing.T) {
	for _, sql := range []string{
		"SHOW TABLES", "EXPLAIN " + ordered, "UPDATE orders SET total=0",
		"SELECT * FROM orders ORDER BY id", "SELECT id FROM orders WHERE 1=1 ORDER BY id",
		"SELECT id FROM orders WHERE id > 1", "SELECT id FROM orders WHERE id > 1 ORDER BY NULL",
		"SELECT id FROM orders WHERE id>1 ORDER BY 0",
		"SELECT id FROM orders TABLESAMPLE SYSTEM (10 PERCENT) WHERE id>1 ORDER BY id",
		"SELECT id FROM (SELECT id FROM orders ORDER BY id) t WHERE id>1",
		"SELECT id FROM orders WHERE id>1 AND RAND()>0.1 ORDER BY id",
		"SELECT id FROM orders WHERE id>1 ORDER BY RAND(), id",
		"SELECT id, RAND() AS roll FROM orders WHERE id>1 ORDER BY roll",
		"SELECT id FROM orders WHERE id>1 UNION SELECT id FROM order_lines ORDER BY id",
		ordered + " LIMIT ?", ordered + " LIMIT 1 OFFSET ?", ordered + " FOR UPDATE",
		ordered + "; SELECT 1", ordered + " LIMIT 9223372036854775808",
		ordered + " LIMIT 9223372036854775807, 3",
	} {
		if _, err := policy.PlanPages(sql); err == nil {
			t.Errorf("未拦截 %q", sql)
		}
	}
}

func TestPageBoundaries(t *testing.T) {
	plan, err := policy.PlanPages(ordered + " LIMIT 2 OFFSET 6")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][2]int{{0, 0}, {-1, 2}, {0, -1}, {2, 1}, {1, 2}, {math.MaxInt, 1}, {1, math.MaxInt}} {
		if _, err = plan.SQL(tc[0], tc[1]); err == nil {
			t.Errorf("未拦截超范围分页 %v", tc)
		}
	}
	zero, err := policy.PlanPages(ordered + " LIMIT 0 OFFSET 3")
	if err != nil {
		t.Fatal(err)
	}
	if sql, err := zero.SQL(0, 0); err != nil || !strings.HasSuffix(sql, "LIMIT 3, 0") {
		t.Fatalf("零行查询应保留字段，得到 %q，%v", sql, err)
	}
	if _, err := zero.SQL(0, 1); err == nil {
		t.Fatal("不允许超过零行限制")
	}
}
