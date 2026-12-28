package desktop

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"archery-desktop/internal/config"
	"archery-desktop/internal/demo"
	m "archery-desktop/internal/model"
)

type multiUserWorkService struct {
	*demo.Client
	accessItems []m.WorkDetail
}

func (s *multiUserWorkService) WorkPage(ctx context.Context, kind string, offset, limit int) (m.WorkPage, error) {
	if kind != "access" {
		return s.Client.WorkPage(ctx, kind, offset, limit)
	}
	out := m.WorkPage{Total: len(s.accessItems), Rows: []m.WorkItem{}}
	for i := offset; i < len(s.accessItems) && i < offset+limit; i++ {
		out.Rows = append(out.Rows, s.accessItems[i].Item)
	}
	return out, nil
}

func (s *multiUserWorkService) WorkDetail(ctx context.Context, kind string, offset int, key string) (m.WorkDetail, error) {
	if kind != "access" {
		return s.Client.WorkDetail(ctx, kind, offset, key)
	}
	for i := offset; i < len(s.accessItems) && i < offset+m.WorkPageSize; i++ {
		if s.accessItems[i].Item.Key == key {
			return s.accessItems[i], nil
		}
	}
	return m.WorkDetail{}, fmt.Errorf("工单已不在当前列表")
}

func TestWorkFiltersAndCrossPageFiltering(t *testing.T) {
	a := New()
	svc := &multiUserWorkService{Client: demo.New()}
	owners := []string{"黎明强", "杨辰卓", "甯明洁", "杨腾飞", "赖伟祥"}
	for i := range 65 {
		key := fmt.Sprintf("%d", i+1)
		owner := owners[i%len(owners)]
		if i == 55 {
			owner = "专属审批对象"
		}
		svc.accessItems = append(svc.accessItems, m.WorkDetail{
			Item: m.WorkItem{
				Key:     key,
				Title:   "权限申请-" + key,
				Group:   "PROD",
				Owner:   owner,
				Created: "2026-12-28 10:00:00",
				Status:  "待审批",
			},
			ID:        key,
			Instance:  "analytics-mysql",
			Database:  "commerce",
			Tables:    "orders",
			Limit:     100,
			Expires:   "2027-01-28",
			CanReview: true,
		})
	}
	if _, err := a.connect(svc, "", "demo", "", true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown(a) })

	// 演示会话也应共用两类待审的快捷条件
	err := a.SaveWorkFilters("access", config.WorkTabFilters{
		ActiveID: "team-a",
		Presets: []config.WorkFilterPreset{
			{ID: "team-a", Name: "专项小组", Users: []string{"专属审批对象", "赖伟祥"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := a.WorkFilters()
	if err != nil {
		t.Fatal(err)
	}
	if saved["access"].ActiveID != "team-a" || !reflect.DeepEqual(saved["sql"], saved["access"]) || len(saved["changes"].Presets) != 0 {
		t.Fatalf("保存的 Tab 条件异常: %#v", saved)
	}

	// 汇总跨页候选用户
	users, err := a.WorkUsers("access")
	if err != nil || len(users) != 6 {
		t.Fatalf("候选用户汇总异常: %#v, %v", users, err)
	}

	// 跨页多选用户筛选，定位位于第 3 页（索引 55 -> rawPage 2）的工单并验证详情读取
	filtered, err := a.FilteredWorkPage("access", 0, []string{"专属审批对象"})
	if err != nil {
		t.Fatal(err)
	}
	if filtered.RawTotal != 65 || filtered.Total != 1 || len(filtered.Rows) != 1 || !reflect.DeepEqual(filtered.SourcePages, []int{2}) {
		t.Fatalf("跨页筛选结果不符合预期: %#v", filtered)
	}
	detail, err := a.WorkDetail("access", filtered.SourcePages[0], filtered.Rows[0].Key)
	if err != nil || detail.Item.Owner != "专属审批对象" {
		t.Fatalf("通过原始页码读取详情失败: %#v, %v", detail, err)
	}
}
