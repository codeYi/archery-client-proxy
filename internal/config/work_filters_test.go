package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestWorkFiltersSharedReviewsAndIndependentChanges(t *testing.T) {
	s := preferenceStore(t)
	initial, err := s.LoadWorkFilters()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"sql", "access", "changes"} {
		if initial[kind].ActiveID != "" || len(initial[kind].Presets) != 0 {
			t.Fatalf("默认配置应为空: %s => %#v", kind, initial[kind])
		}
	}
	if err := s.SaveWorkFilters("sql", WorkTabFilters{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.workFiltersFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("未配置任何条件时不应创建本地文件")
	}

	sqlFilters := WorkTabFilters{
		ActiveID: "erp",
		Presets: []WorkFilterPreset{
			{ID: "erp", Name: " ERP组 ", Users: []string{" 杨辰卓 ", "黎明强", "杨辰卓"}},
			{ID: "java", Name: "Java后端", Users: []string{"甯明洁"}},
		},
	}
	changesFilters := WorkTabFilters{
		ActiveID: "",
		Presets: []WorkFilterPreset{
			{ID: "bi", Name: "数据分析", Users: []string{"杨腾飞", "赖伟祥"}},
		},
	}
	if err := s.SaveWorkFilters("sql", sqlFilters); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveWorkFilters("changes", changesFilters); err != nil {
		t.Fatal(err)
	}

	raw := readLocal(t, s.workFiltersFile())
	if bytes.Contains(raw, []byte("ERP组")) || bytes.Contains(raw, []byte("杨辰卓")) {
		t.Fatal("筛选条件密文不应暴露名称或用户明文")
	}

	reopened := New("https://test.invalid", "user")
	reopened.dir = s.dir
	loaded, err := reopened.LoadWorkFilters()
	if err != nil {
		t.Fatal(err)
	}
	wantSQL := WorkTabFilters{
		ActiveID: "erp",
		Presets: []WorkFilterPreset{
			{ID: "erp", Name: "ERP组", Users: []string{"杨辰卓", "黎明强"}},
			{ID: "java", Name: "Java后端", Users: []string{"甯明洁"}},
		},
	}
	if !reflect.DeepEqual(loaded["sql"], wantSQL) {
		t.Fatalf("sql 筛选不匹配: got %#v, want %#v", loaded["sql"], wantSQL)
	}
	if !reflect.DeepEqual(loaded["access"], wantSQL) || !reflect.DeepEqual(loaded["changes"], changesFilters) {
		t.Fatalf("两类待审应共享条件，上线工单独立: %#v", loaded)
	}
	loaded["access"].Presets[0].Users[0] = "替换人员"
	if loaded["sql"].Presets[0].Users[0] != "杨辰卓" {
		t.Fatal("返回的两个快照不应共享可变数组")
	}
	if err := reopened.SaveWorkFilters("access", loaded["access"]); err != nil {
		t.Fatal(err)
	}
	updated, err := s.LoadWorkFilters()
	if err != nil || !reflect.DeepEqual(updated["sql"], loaded["access"]) {
		t.Fatalf("权限待审修改后 SQL 待审未同步: %#v, %v", updated, err)
	}

	if err := reopened.SaveWorkFilters("access", WorkTabFilters{}); err != nil {
		t.Fatal(err)
	}
	loaded, err = s.LoadWorkFilters()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded["sql"].Presets) != 0 || len(loaded["access"].Presets) != 0 || !reflect.DeepEqual(loaded["changes"], changesFilters) {
		t.Fatalf("清空共享条件时未同步或影响了上线工单: %#v", loaded)
	}

	// 其他账号或站点完全隔离
	other := New("https://test.invalid", "other-user")
	other.dir = s.dir
	otherLoaded, err := other.LoadWorkFilters()
	if err != nil || len(otherLoaded["changes"].Presets) != 0 {
		t.Fatalf("跨账号未隔离: %#v, %v", otherLoaded, err)
	}
}

func TestMergeLegacyReviewFilters(t *testing.T) {
	s := preferenceStore(t)
	original := map[string]WorkTabFilters{
		"sql": {Presets: []WorkFilterPreset{
			{ID: "team", Name: "ERP", Users: []string{"Alice", "Bob"}},
			{ID: "a", Name: "研发", Users: []string{"张三"}},
		}},
		"access": {ActiveID: "a", Presets: []WorkFilterPreset{
			{ID: "same", Name: "erp", Users: []string{"bob", "Alice"}},
			{ID: "a", Name: "研发", Users: []string{"李四"}},
			{ID: "b", Name: "测试", Users: []string{"王五"}},
		}},
	}
	if err := s.save(s.workFiltersFile(), s.workFiltersScope(), original); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.LoadWorkFilters()
	if err != nil {
		t.Fatal(err)
	}
	pending := loaded["sql"]
	if !reflect.DeepEqual(loaded["access"], pending) || len(pending.Presets) != 4 {
		t.Fatalf("相同条件应去重，不同人员应各自保留: %#v", loaded)
	}
	distinct := pending.Presets[2]
	if distinct.Name == "研发" || distinct.ID == "a" || pending.ActiveID != distinct.ID ||
		!reflect.DeepEqual(distinct.Users, []string{"李四"}) || len(pending.Presets[1].Users) != 1 {
		t.Fatalf("旧条件冲突时选中项或申请人错误: %#v", pending)
	}
	pending.Presets = pending.Presets[:3]
	if err := s.SaveWorkFilters("access", pending); err != nil {
		t.Fatal(err)
	}
	again, err := s.LoadWorkFilters()
	if err != nil || !reflect.DeepEqual(again["sql"], pending) || !reflect.DeepEqual(again["access"], pending) {
		t.Fatalf("已删除的旧条件不应重新出现: %#v, %v", again, err)
	}
}

func TestWorkFiltersValidation(t *testing.T) {
	s := preferenceStore(t)
	invalidCases := []struct {
		kind string
		tab  WorkTabFilters
	}{
		{"unknown", WorkTabFilters{}},
		{"sql", WorkTabFilters{ActiveID: "missing"}},
		{"sql", WorkTabFilters{Presets: []WorkFilterPreset{{ID: "", Name: "组A", Users: []string{"张三"}}}}},
		{"sql", WorkTabFilters{Presets: []WorkFilterPreset{{ID: "a", Name: "   ", Users: []string{"张三"}}}}},
		{"sql", WorkTabFilters{Presets: []WorkFilterPreset{{ID: "a", Name: strings.Repeat("字", 41), Users: []string{"张三"}}}}},
		{"sql", WorkTabFilters{Presets: []WorkFilterPreset{{ID: "a", Name: "组A", Users: nil}}}},
		{"sql", WorkTabFilters{Presets: []WorkFilterPreset{{ID: "a", Name: "组A", Users: []string{"  "}}}}},
		{"sql", WorkTabFilters{Presets: []WorkFilterPreset{
			{ID: "a", Name: "ERP组", Users: []string{"张三"}},
			{ID: "b", Name: "erp组", Users: []string{"李四"}},
		}}},
		{"sql", WorkTabFilters{Presets: []WorkFilterPreset{
			{ID: "dup", Name: "组A", Users: []string{"张三"}},
			{ID: "dup", Name: "组B", Users: []string{"李四"}},
		}}},
	}
	for i, tc := range invalidCases {
		if err := s.SaveWorkFilters(tc.kind, tc.tab); err == nil {
			t.Fatalf("case %d (%s) 应当校验失败: %#v", i, tc.kind, tc.tab)
		}
	}
}

func TestSharedReviewsPreserveFullLegacyLists(t *testing.T) {
	s := preferenceStore(t)
	var sql, access WorkTabFilters
	for i := range 50 {
		id := fmt.Sprintf("team-%d", i)
		name := fmt.Sprintf("%02d", i) + strings.Repeat("甲", 38)
		sql.Presets = append(sql.Presets, WorkFilterPreset{ID: id, Name: name, Users: []string{"张三"}})
		access.Presets = append(access.Presets, WorkFilterPreset{ID: id, Name: name, Users: []string{"李四"}})
	}
	sql.ActiveID = "team-42"
	access.ActiveID = "team-20"
	views := WorkFilterTabs(map[string]WorkTabFilters{"sql": sql, "access": access})
	merged := views["access"]
	if len(merged.Presets) != 100 || merged.ActiveID != "team-42" {
		t.Fatalf("未保留全部旧条件或未沿用 SQL 待审选中项: %d, %q", len(merged.Presets), merged.ActiveID)
	}
	if err := s.SaveWorkFilters("access", merged); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveWorkFilters("changes", merged); err == nil {
		t.Fatal("上线工单仍只能保存 50 个条件")
	}
}

func TestLegacyConflictsPreserveOtherPresetNames(t *testing.T) {
	views := WorkFilterTabs(map[string]WorkTabFilters{
		"sql": {Presets: []WorkFilterPreset{{ID: "group", Name: "研发", Users: []string{"张三"}}}},
		"access": {ActiveID: "access-1", Presets: []WorkFilterPreset{
			{ID: "group", Name: "研发", Users: []string{"李四"}},
			{ID: "access-1", Name: "研发（权限）", Users: []string{"李四"}},
		}},
	})
	got := views["sql"]
	if len(got.Presets) != 3 || got.Presets[2].Name != "研发（权限）" || got.ActiveID != "access-1" {
		t.Fatalf("解决重名时不应覆盖原有的其他条件: %#v", got)
	}
}
