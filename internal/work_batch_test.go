package desktop

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"archery-desktop/internal/demo"
	m "archery-desktop/internal/model"
)

type dynamicQueueWorkService struct {
	*demo.Client
	sqlQueue    []m.WorkDetail
	accessQueue []m.WorkDetail
}

func (s *dynamicQueueWorkService) queue(kind string) *[]m.WorkDetail {
	if kind == "sql" {
		return &s.sqlQueue
	}
	return &s.accessQueue
}

func (s *dynamicQueueWorkService) WorkPage(_ context.Context, kind string, offset, limit int) (m.WorkPage, error) {
	q := *s.queue(kind)
	out := m.WorkPage{Total: len(q), Rows: []m.WorkItem{}}
	for i := offset; i < len(q) && i < offset+limit; i++ {
		out.Rows = append(out.Rows, q[i].Item)
	}
	return out, nil
}

func (s *dynamicQueueWorkService) WorkDetail(_ context.Context, kind string, offset int, key string) (m.WorkDetail, error) {
	q := *s.queue(kind)
	for i := offset; i < len(q) && i < offset+m.WorkPageSize; i++ {
		if q[i].Item.Key == key {
			return q[i], nil
		}
	}
	return m.WorkDetail{}, fmt.Errorf("工单已不在当前列表")
}

func (s *dynamicQueueWorkService) ActOnWork(_ context.Context, kind string, d m.WorkDetail, action, _ string) error {
	q := s.queue(kind)
	idx := slices.IndexFunc(*q, func(entry m.WorkDetail) bool {
		return entry.ID == d.ID && entry.CanReview
	})
	if idx < 0 {
		return fmt.Errorf("工单状态已变更")
	}
	if action != "approve" && action != "reject" {
		return fmt.Errorf("不支持的操作")
	}
	// 模拟真实待审列表：审批完成后立即从待审队列移除，后续工单索引整体前移
	*q = slices.Delete(*q, idx, idx+1)
	return nil
}

func TestBatchReviewHandlesQueueShiftAndSQLRiskGate(t *testing.T) {
	a := New()
	svc := &dynamicQueueWorkService{Client: demo.New()}

	// 构造 25 条权限待审工单（跨越第 0 页和第 1 页），验证批量审批出队位移不丢失跨页工单
	for i := range 25 {
		key := fmt.Sprintf("%d", i+1)
		svc.accessQueue = append(svc.accessQueue, m.WorkDetail{
			Item:      m.WorkItem{Key: key, Title: "权限-" + key, Group: "PROD", Owner: "杨辰卓", Status: "待审批"},
			ID:        key,
			Instance:  "analytics-mysql",
			Database:  "commerce",
			Tables:    "orders",
			Limit:     200,
			Expires:   "2027-02-01",
			CanReview: true,
		})
	}

	// 构造 3 条 SQL 待审工单：1 条常规、1 条高危无 WHERE、1 条语法错误
	svc.sqlQueue = []m.WorkDetail{
		{
			Item:      m.WorkItem{Key: "101", Title: "常规按主键更新", Group: "研发组", Owner: "黎明强", Status: "待审批"},
			ID:        "101",
			Instance:  "dev-mysql",
			Database:  "commerce",
			SQL:       "UPDATE orders SET status = 'paid' WHERE id = 1;",
			Backup:    "是",
			CanReview: true,
		},
		{
			Item:      m.WorkItem{Key: "102", Title: "全表高危更新", Group: "研发组", Owner: "甯明洁", Status: "待审批"},
			ID:        "102",
			Instance:  "PROD-mysql",
			Database:  "commerce",
			SQL:       "UPDATE orders SET status = 'paid';",
			Backup:    "是",
			CanReview: true,
		},
		{
			Item:      m.WorkItem{Key: "103", Title: "坏语法工单", Group: "研发组", Owner: "杨腾飞", Status: "待审批"},
			ID:        "103",
			Instance:  "dev-mysql",
			Database:  "commerce",
			SQL:       "UPDATE orders SET WHERE;",
			Backup:    "是",
			CanReview: true,
		},
	}

	if _, err := a.connect(svc, "", "demo", "", true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Shutdown(a) })

	// 1. 跨页批量通过权限工单（#1、#20 在第 0 页，#21、#25 在第 1 页）
	accessEntries, err := a.InspectWorkBatch("access", []WorkBatchTarget{
		{Key: "1", SourcePage: 0},
		{Key: "20", SourcePage: 0},
		{Key: "21", SourcePage: 1},
		{Key: "25", SourcePage: 1},
	})
	if err != nil || len(accessEntries) != 4 {
		t.Fatalf("预检权限批量工单失败: %#v, %v", accessEntries, err)
	}
	var accessActions []WorkBatchActionItem
	for _, e := range accessEntries {
		accessActions = append(accessActions, WorkBatchActionItem{SourcePage: e.SourcePage, Shown: e.Detail})
	}
	accessRes, err := a.BatchActOnWork("access", accessActions, "approve", "批量核准", true)
	if err != nil || accessRes.Succeeded != 4 || accessRes.Failed != 0 || len(svc.accessQueue) != 21 {
		t.Fatalf("跨页批量通过失败: %#v, %v, 剩余 %d", accessRes, err, len(svc.accessQueue))
	}

	// 2. SQL 批量审核门禁：未确认高危风险和语法错误工单均被强门禁拦截，仅常规工单通过
	sqlEntries, err := a.InspectWorkBatch("sql", []WorkBatchTarget{
		{Key: "101", SourcePage: 0},
		{Key: "102", SourcePage: 0},
		{Key: "103", SourcePage: 0},
	})
	if err != nil || len(sqlEntries) != 3 {
		t.Fatalf("预检 SQL 批量工单失败: %#v, %v", sqlEntries, err)
	}
	if !sqlEntries[0].Detail.Audit.Valid || !sqlEntries[1].Detail.Audit.HighRisk || sqlEntries[2].Detail.Audit.Valid {
		t.Fatalf("SQL 批量预检风险识别异常: %#v", sqlEntries)
	}

	sqlResUnconfirmed, err := a.BatchActOnWork("sql", []WorkBatchActionItem{
		{SourcePage: 0, Shown: sqlEntries[0].Detail},
		{SourcePage: 0, Shown: sqlEntries[1].Detail}, // 未传 ConfirmedRisks
		{SourcePage: 0, Shown: sqlEntries[2].Detail}, // 语法错误
	}, "approve", "", true)
	if err != nil || sqlResUnconfirmed.Succeeded != 1 || sqlResUnconfirmed.Failed != 2 {
		t.Fatalf("强门禁应仅放行 #101 并拦截 #102/#103: %#v, %v", sqlResUnconfirmed, err)
	}

	// 3. 确认全部风险后 #102 可批量通过；#103 语法错误工单可批量驳回
	withRisks := sqlEntries[1].Detail
	for _, r := range withRisks.Audit.Risks {
		withRisks.ConfirmedRisks = append(withRisks.ConfirmedRisks, r.ID)
	}
	sqlResConfirmed, err := a.BatchActOnWork("sql", []WorkBatchActionItem{
		{SourcePage: 0, Shown: withRisks},
	}, "approve", "已核实风险", true)
	if err != nil || sqlResConfirmed.Succeeded != 1 {
		t.Fatalf("确认风险后应通过 #102: %#v, %v", sqlResConfirmed, err)
	}

	if _, err := a.BatchActOnWork("sql", []WorkBatchActionItem{
		{SourcePage: 0, Shown: sqlEntries[2].Detail},
	}, "reject", "   ", true); err == nil {
		t.Fatal("批量驳回缺少原因应当拒绝")
	}
	rejectRes, err := a.BatchActOnWork("sql", []WorkBatchActionItem{
		{SourcePage: 0, Shown: sqlEntries[2].Detail},
	}, "reject", "请修复 SQL 语法后重提", true)
	if err != nil || rejectRes.Succeeded != 1 || len(svc.sqlQueue) != 0 {
		t.Fatalf("语法错误工单批量驳回失败: %#v, %v", rejectRes, err)
	}
}
