package desktop

import (
	"cmp"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"

	m "archery-desktop/internal/model"
)

const (
	maxWorkBatchSize        = 50
	workBatchInspectWorkers = 3
)

type WorkBatchTarget struct {
	Key        string `json:"key"`
	SourcePage int    `json:"sourcePage"`
}

type WorkBatchEntry struct {
	Key        string       `json:"key"`
	SourcePage int          `json:"sourcePage"`
	Detail     m.WorkDetail `json:"detail"`
	Error      string       `json:"error,omitempty"`
}

type WorkBatchActionItem struct {
	SourcePage int          `json:"sourcePage"`
	Shown      m.WorkDetail `json:"shown"`
}

type WorkBatchItemOutcome struct {
	Key     string `json:"key"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Owner   string `json:"owner"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

type WorkBatchResult struct {
	Succeeded int                    `json:"succeeded"`
	Failed    int                    `json:"failed"`
	Outcomes  []WorkBatchItemOutcome `json:"outcomes"`
}

func validBatchReviewKind(kind string) bool {
	return kind == "sql" || kind == "access"
}

// locateAndLoadWorkDetail 先在预期原始页读取工单详情；若批量审批过程中前序工单出队导致页码前移，则重扫定位最新页码。
func locateAndLoadWorkDetail(c *connection, kind string, hintPage int, key string) (m.WorkDetail, int, error) {
	if hintPage < 0 || hintPage >= 1000000 {
		hintPage = 0
	}
	d, err := c.api.WorkDetail(c.ctx, kind, hintPage*m.WorkPageSize, key)
	if err == nil {
		enrichWorkDetail(kind, &d)
		return d, hintPage, nil
	}
	if errors.Is(err, m.ErrExpired) || c.ctx.Err() != nil {
		return m.WorkDetail{}, hintPage, err
	}
	items, _, _, scanErr := scanWorkItems(c, kind)
	if scanErr != nil {
		if errors.Is(scanErr, m.ErrExpired) {
			return m.WorkDetail{}, hintPage, scanErr
		}
		return m.WorkDetail{}, hintPage, err
	}
	for _, entry := range items {
		if entry.item.Key == key {
			if entry.rawPage == hintPage {
				break
			}
			relocated, retryErr := c.api.WorkDetail(c.ctx, kind, entry.rawPage*m.WorkPageSize, key)
			if retryErr != nil {
				return m.WorkDetail{}, entry.rawPage, retryErr
			}
			enrichWorkDetail(kind, &relocated)
			return relocated, entry.rawPage, nil
		}
	}
	return m.WorkDetail{}, hintPage, err
}

// InspectWorkBatch 在批量审批确认前并发拉取所选工单的完整详情、权限范围及 SQL 语法/风险评估结果。
func (a *App) InspectWorkBatch(kind string, targets []WorkBatchTarget) ([]WorkBatchEntry, error) {
	if !validBatchReviewKind(kind) {
		return nil, errors.New("仅「SQL 待审」与「权限待审」支持批量审核")
	}
	cleaned := make([]WorkBatchTarget, 0, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		key := strings.TrimSpace(t.Key)
		if key == "" {
			continue
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		page := t.SourcePage
		if page < 0 {
			page = 0
		}
		cleaned = append(cleaned, WorkBatchTarget{Key: key, SourcePage: page})
	}
	if len(cleaned) == 0 {
		return nil, errors.New("请至少选择 1 条待审核工单")
	}
	if len(cleaned) > maxWorkBatchSize {
		return nil, errors.New("单次批量审核最多选择 50 条工单")
	}

	return call(a, func(c *connection) ([]WorkBatchEntry, error) {
		entries := make([]WorkBatchEntry, len(cleaned))
		sem := make(chan struct{}, min(workBatchInspectWorkers, len(cleaned)))
		var wg sync.WaitGroup
		var expiredErr error
		var errMu sync.Mutex

		for i, target := range cleaned {
			wg.Add(1)
			go func(idx int, tgt WorkBatchTarget) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				errMu.Lock()
				aborted := expiredErr != nil
				errMu.Unlock()
				if aborted || c.ctx.Err() != nil {
					return
				}

				detail, resolvedPage, err := locateAndLoadWorkDetail(c, kind, tgt.SourcePage, tgt.Key)
				if err != nil {
					if errors.Is(err, m.ErrExpired) {
						errMu.Lock()
						if expiredErr == nil {
							expiredErr = err
						}
						errMu.Unlock()
						return
					}
					entries[idx] = WorkBatchEntry{
						Key:        tgt.Key,
						SourcePage: tgt.SourcePage,
						Error:      err.Error(),
					}
					return
				}
				entries[idx] = WorkBatchEntry{
					Key:        tgt.Key,
					SourcePage: resolvedPage,
					Detail:     detail,
				}
			}(i, target)
		}
		wg.Wait()
		if expiredErr != nil {
			return nil, expiredErr
		}
		return entries, nil
	})
}

func validateBatchWorkItem(kind, action string, fresh, shown m.WorkDetail) error {
	if !reflect.DeepEqual(normalizeWorkDetail(fresh), normalizeWorkDetail(shown)) {
		return errors.New("工单内容、审批节点或权限已变化，请刷新并重新核对")
	}
	if !fresh.CanReview {
		return errors.New("当前账号不可审批该工单")
	}
	if action == "approve" && kind == "sql" {
		if !fresh.Audit.Valid {
			return errors.New("SQL 语法或范围校验未通过，强门禁已拦截审批")
		}
		if !allRisksAcknowledged(fresh.Audit.Risks, shown.ConfirmedRisks) {
			return errors.New("未确认该工单的全部 SQL 风险提醒")
		}
	}
	return nil
}

// BatchActOnWork 按顺序逐条复核并提交批量通过或批量驳回，兼容审批出队引起的页码位移。
func (a *App) BatchActOnWork(kind string, items []WorkBatchActionItem, action, remark string, confirmed bool) (WorkBatchResult, error) {
	remark = strings.TrimSpace(remark)
	if !confirmed || !validBatchReviewKind(kind) {
		return WorkBatchResult{}, errors.New("请核对所选工单并确认批量审核操作")
	}
	if action != "approve" && action != "reject" {
		return WorkBatchResult{}, errors.New("批量审核仅支持通过或驳回")
	}
	if len([]rune(remark)) > 200 || (action == "reject" && remark == "") {
		return WorkBatchResult{}, errors.New("批量驳回原因不能为空，审批意见最多 200 字")
	}

	type indexedAction struct {
		order int
		item  WorkBatchActionItem
	}
	deduped := make([]indexedAction, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, it := range items {
		key := strings.TrimSpace(it.Shown.Item.Key)
		if key == "" {
			return WorkBatchResult{}, errors.New("存在缺少编号的工单，请刷新后重试")
		}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		deduped = append(deduped, indexedAction{order: len(deduped), item: it})
	}
	if len(deduped) == 0 {
		return WorkBatchResult{}, errors.New("请至少选择 1 条可审核的工单")
	}
	if len(deduped) > maxWorkBatchSize {
		return WorkBatchResult{}, errors.New("单次批量审核最多处理 50 条工单")
	}

	if !a.apply.TryLock() {
		return WorkBatchResult{}, errSubmitting
	}
	defer a.apply.Unlock()

	return call(a, func(c *connection) (WorkBatchResult, error) {
		// 先处理后页工单，减少前页工单审批出队后对后续工单原始页码的挤压位移。
		ordered := slices.Clone(deduped)
		slices.SortStableFunc(ordered, func(x, y indexedAction) int {
			return cmp.Compare(y.item.SourcePage, x.item.SourcePage)
		})

		outcomes := make([]WorkBatchItemOutcome, len(deduped))
		succeeded := 0
		failed := 0

		for _, entry := range ordered {
			shown := entry.item.Shown
			outcome := WorkBatchItemOutcome{
				Key:   shown.Item.Key,
				ID:    shown.ID,
				Title: shown.Item.Title,
				Owner: shown.Item.Owner,
			}
			fresh, _, err := locateAndLoadWorkDetail(c, kind, entry.item.SourcePage, shown.Item.Key)
			if err != nil {
				if errors.Is(err, m.ErrExpired) {
					return WorkBatchResult{}, err
				}
				outcome.Error = err.Error()
				outcomes[entry.order] = outcome
				failed++
				continue
			}
			if outcome.ID == "" {
				outcome.ID = fresh.ID
			}
			if err := validateBatchWorkItem(kind, action, fresh, shown); err != nil {
				outcome.Error = err.Error()
				outcomes[entry.order] = outcome
				failed++
				continue
			}
			if err := c.api.ActOnWork(c.ctx, kind, fresh, action, remark); err != nil {
				if errors.Is(err, m.ErrExpired) {
					return WorkBatchResult{}, err
				}
				outcome.Error = err.Error()
				outcomes[entry.order] = outcome
				failed++
				continue
			}
			outcome.Success = true
			outcomes[entry.order] = outcome
			succeeded++
		}

		return WorkBatchResult{
			Succeeded: succeeded,
			Failed:    failed,
			Outcomes:  outcomes,
		}, nil
	})
}
