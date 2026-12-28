package readonly

import "testing"

func TestApplicationTarget(t *testing.T) {
	cases := []struct {
		sql  string
		want Target
	}{
		{"select id from sales.orders", Target{"sales", "orders"}},
		{"SELECT * FROM foo JOIN bar ON foo.id=bar.id", Target{}},
		{"WITH a AS (SELECT id FROM foo) SELECT id FROM a", Target{}},
		{"SELECT account FROM x WHERE id IN (SELECT id FROM y)", Target{}},
		{"SELECT 1", Target{}},
	}
	for _, tc := range cases {
		got, e := Inspect(tc.sql)
		if e != nil || got != tc.want {
			t.Errorf("错误的申请提示 %v，%v", got, e)
		}
	}
}

func TestSourceColumnsDoNotInferFromHeaders(t *testing.T) {
	for _, sql := range []string{
		"SELECT id+1 AS id FROM t",
		"SELECT * FROM (SELECT 1 AS id FROM t) AS derived",
		"SELECT id FROM t GROUP BY id",
		"SELECT id FROM t UNION ALL SELECT 1",
		"SELECT id AS other FROM t",
		"SELECT id, city FROM t",
		"SELECT t.id FROM t JOIN u ON t.id = u.id",
	} {
		stmt, _, err := Parse(sql)
		if err != nil {
			t.Fatal(err)
		}
		if columns := SourceColumns(stmt, []string{"id"}); columns != nil {
			t.Errorf("不应从表头推断源列 %q %v", sql, columns)
		}
	}
}
