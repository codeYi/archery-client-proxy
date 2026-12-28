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
