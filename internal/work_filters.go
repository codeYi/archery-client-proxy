package desktop

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"archery-desktop/internal/config"
	m "archery-desktop/internal/model"
)

const (
	workScanBatch        = 100
	maxPendingWorkScan   = 1000
	maxHistoryWorkScan   = 600
	maxFilterQueryOwners = 200
)

type WorkUserCount struct {
	User  string `json:"user"`
	Count int    `json:"count"`
}

type WorkFilteredPage struct {
	Total       int             `json:"total"`
	RawTotal    int             `json:"rawTotal"`
	Scanned     int             `json:"scanned"`
	Truncated   bool            `json:"truncated"`
	Rows        []m.WorkItem    `json:"rows"`
	SourcePages []int           `json:"sourcePages"`
	Users       []WorkUserCount `json:"users"`
}

type indexedWorkItem struct {
	item    m.WorkItem
	rawPage int
}

// WorkFilters 读取当前站点、账号的待审共享条件和独立的上线工单条件。
func (a *App) WorkFilters() (map[string]config.WorkTabFilters, error) {
	return call(a, func(c *connection) (map[string]config.WorkTabFilters, error) {
		a.files.Lock()
		defer a.files.Unlock()
		if c.demo {
			return config.WorkFilterTabs(c.workFilters), nil
		}
		return c.store.LoadWorkFilters()
	})
}

// SaveWorkFilters 同步两类待审的条件和选中项，上线工单单独保存。
func (a *App) SaveWorkFilters(kind string, tab config.WorkTabFilters) error {
	normalized, err := config.NormalizeWorkTabFilters(kind, tab)
	if err != nil {
		return err
	}
	_, e := call(a, func(c *connection) (bool, error) {
		a.files.Lock()
		defer a.files.Unlock()
		if c.ctx.Err() != nil {
			return false, m.ErrExpired
		}
		if c.demo {
			if c.workFilters == nil {
				c.workFilters = make(map[string]config.WorkTabFilters, 2)
			}
			c.workFilters[config.WorkFilterScope(kind)] = normalized
			return true, nil
		}
		return true, c.store.SaveWorkFilters(kind, normalized)
	})
	return e
}

func workScanLimit(kind string) int {
	if kind == "changes" {
		return maxHistoryWorkScan
	}
	return maxPendingWorkScan
}

func collectWorkUsers(items []indexedWorkItem) []WorkUserCount {
	type bucket struct {
		display string
		count   int
	}
	counts := make(map[string]*bucket)
	for _, entry := range items {
		owner := strings.TrimSpace(entry.item.Owner)
		if owner == "" {
			continue
		}
		key := strings.ToLower(owner)
		if b, ok := counts[key]; ok {
			b.count++
		} else {
			counts[key] = &bucket{display: owner, count: 1}
		}
	}
	out := make([]WorkUserCount, 0, len(counts))
	for _, b := range counts {
		out = append(out, WorkUserCount{User: b.display, Count: b.count})
	}
	slices.SortFunc(out, func(a, b WorkUserCount) int {
		if c := cmp.Compare(b.Count, a.Count); c != 0 {
			return c
		}
		if c := cmp.Compare(strings.ToLower(a.User), strings.ToLower(b.User)); c != 0 {
			return c
		}
		return cmp.Compare(a.User, b.User)
	})
	return out
}

func scanWorkItems(c *connection, kind string) ([]indexedWorkItem, int, bool, error) {
	limit := workScanLimit(kind)
	var all []indexedWorkItem
	rawTotal := 0
	for offset := 0; offset < limit; offset += workScanBatch {
		batchSize := min(workScanBatch, limit-offset)
		batch, err := c.api.WorkPage(c.ctx, kind, offset, batchSize)
		if err != nil {
			return nil, 0, false, err
		}
		rawTotal = batch.Total
		if all == nil && rawTotal > 0 {
			all = make([]indexedWorkItem, 0, min(rawTotal, limit))
		}
		for i, item := range batch.Rows {
			all = append(all, indexedWorkItem{
				item:    item,
				rawPage: (offset + i) / m.WorkPageSize,
			})
		}
		if len(batch.Rows) < batchSize || offset+len(batch.Rows) >= batch.Total {
			break
		}
	}
	truncated := len(all) < rawTotal
	return all, rawTotal, truncated, nil
}

// WorkUsers 汇总当前审批标签页可见工单中的申请人及对应工单数，供多选用户筛选勾选。
func (a *App) WorkUsers(kind string) ([]WorkUserCount, error) {
	return call(a, func(c *connection) ([]WorkUserCount, error) {
		if !validWorkPage(kind, 0) {
			return nil, errors.New("工单列表参数错误")
		}
		items, _, _, err := scanWorkItems(c, kind)
		if err != nil {
			return nil, err
		}
		return collectWorkUsers(items), nil
	})
}

func normalizeFilterUsers(users []string) ([]string, error) {
	var clean []string
	for _, raw := range users {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		if !slices.ContainsFunc(clean, func(existing string) bool {
			return strings.EqualFold(existing, u)
		}) {
			clean = append(clean, u)
		}
	}
	if len(clean) > maxFilterQueryOwners {
		return nil, errors.New("单次最多按 200 位用户筛选")
	}
	return clean, nil
}

func matchesWorkOwner(owner string, selected []string) bool {
	trimmed := strings.TrimSpace(owner)
	if trimmed == "" {
		return false
	}
	for _, target := range selected {
		if strings.EqualFold(trimmed, target) {
			return true
		}
	}
	return false
}

// FilteredWorkPage 按多选申请人跨页筛选指定标签页的工单，并保留每条工单所在的原始页码用于详情核验。
func (a *App) FilteredWorkPage(kind string, page int, users []string) (WorkFilteredPage, error) {
	cleanUsers, err := normalizeFilterUsers(users)
	if err != nil {
		return WorkFilteredPage{}, err
	}
	return call(a, func(c *connection) (WorkFilteredPage, error) {
		if !validWorkPage(kind, page) {
			return WorkFilteredPage{}, errors.New("工单列表参数错误")
		}
		if len(cleanUsers) == 0 {
			res, err := c.api.WorkPage(c.ctx, kind, page*m.WorkPageSize, m.WorkPageSize)
			if err != nil {
				return WorkFilteredPage{}, err
			}
			indexed := make([]indexedWorkItem, len(res.Rows))
			pages := make([]int, len(res.Rows))
			for i, row := range res.Rows {
				indexed[i] = indexedWorkItem{item: row, rawPage: page}
				pages[i] = page
			}
			return WorkFilteredPage{
				Total:       res.Total,
				RawTotal:    res.Total,
				Scanned:     len(res.Rows),
				Rows:        res.Rows,
				SourcePages: pages,
				Users:       collectWorkUsers(indexed),
			}, nil
		}

		items, rawTotal, truncated, err := scanWorkItems(c, kind)
		if err != nil {
			return WorkFilteredPage{}, err
		}
		matched := make([]indexedWorkItem, 0, len(items))
		for _, entry := range items {
			if matchesWorkOwner(entry.item.Owner, cleanUsers) {
				matched = append(matched, entry)
			}
		}
		start := min(page*m.WorkPageSize, len(matched))
		end := min(start+m.WorkPageSize, len(matched))
		slice := matched[start:end]
		rows := make([]m.WorkItem, len(slice))
		pages := make([]int, len(slice))
		for i, entry := range slice {
			rows[i] = entry.item
			pages[i] = entry.rawPage
		}
		return WorkFilteredPage{
			Total:       len(matched),
			RawTotal:    rawTotal,
			Scanned:     len(items),
			Truncated:   truncated,
			Rows:        rows,
			SourcePages: pages,
			Users:       collectWorkUsers(items),
		}, nil
	})
}
