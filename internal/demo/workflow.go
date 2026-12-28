package demo

import (
	"context"
	"strconv"
	"strings"
	"time"

	m "archery-desktop/internal/model"
)

func (c *Client) ChangeGroups(ctx context.Context) ([]string, error) { return c.Groups(ctx) }
func (c *Client) ChangeInstances(ctx context.Context, group string) ([]string, error) {
	return c.GroupInstances(ctx, group)
}
func (c *Client) ChangeDatabases(ctx context.Context, group, instance string) ([]string, error) {
	if group != groupName {
		return nil, errObject
	}
	return c.Resources(ctx, instance, "", "")
}
func (c *Client) ReviewChange(ctx context.Context, req m.Change) (m.ChangeReview, error) {
	if err := c.check(ctx); err != nil {
		return m.ChangeReview{}, err
	}
	if req.Group != groupName || req.Instance != instanceName || (req.Database != "commerce" && req.Database != "reports") {
		return m.ChangeReview{}, errObject
	}
	return m.ChangeReview{Flow: "数据分析组（演示）"}, nil
}
func sampleChange(id string, r m.Change) m.WorkDetail {
	backup := "是"
	if r.NoBackup {
		backup = "否"
	}
	sqlType := "DML"
	upper := strings.ToUpper(strings.TrimSpace(r.SQL))
	if strings.HasPrefix(upper, "CREATE") || strings.HasPrefix(upper, "ALTER") || strings.HasPrefix(upper, "DROP") || strings.HasPrefix(upper, "TRUNCATE") || strings.HasPrefix(upper, "RENAME") {
		sqlType = "DDL"
	}
	return m.WorkDetail{
		Item: m.WorkItem{
			Key: id, Title: r.Title, Group: r.Group, Owner: "demo", Created: time.Now().Format(time.DateTime),
			Status: "待审批", SQLType: sqlType, Instance: r.Instance, Database: r.Database, Backup: backup,
		},
		ID: id, Instance: r.Instance, Database: r.Database, SQL: r.SQL, SQLType: sqlType,
		Flow: "数据分析组（演示）", Backup: backup, CanReview: true,
	}
}
func (c *Client) SubmitChange(ctx context.Context, req m.Change, _ m.ChangeReview) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return "", m.ErrExpired
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	id := strconv.Itoa(len(c.changes) + 1)
	c.changes = append([]m.WorkDetail{sampleChange(id, req)}, c.changes...)
	return id, nil
}

// 演示账号同时扮演发起人、审批人和执行人，仅改变本次会话中的工单状态。
func (c *Client) works(kind string) []m.WorkDetail {
	var items []m.WorkDetail
	if kind == "access" {
		for _, g := range c.requests {
			if g.Status != "待审核" {
				continue
			}
			items = append(items, m.WorkDetail{Item: m.WorkItem{Key: g.ApplyID, Title: g.Title, Group: g.Group, Owner: g.Owner, Status: "待审批"},
				ID: g.ApplyID, Instance: g.Instance, Database: g.Database, Tables: g.Table, Limit: g.Limit, Expires: g.Expires, Flow: "数据分析组（演示）", CanReview: true})
		}
	} else {
		for _, d := range c.changes {
			if kind == "sql" && !d.CanReview {
				continue
			}
			if kind == "changes" {
				d.CanReview = false
			}
			items = append(items, d)
		}
	}
	return items
}
func (c *Client) WorkPage(ctx context.Context, kind string, offset, limit int) (m.WorkPage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return m.WorkPage{}, m.ErrExpired
	}
	items := c.works(kind)
	page := m.WorkPage{Total: len(items), Rows: []m.WorkItem{}}
	for i := offset; i < len(items) && i < offset+limit; i++ {
		page.Rows = append(page.Rows, items[i].Item)
	}
	return page, ctx.Err()
}
func (c *Client) WorkDetail(ctx context.Context, kind string, offset int, key string) (m.WorkDetail, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return m.WorkDetail{}, m.ErrExpired
	}
	for i, d := range c.works(kind) {
		if i >= offset && i < offset+m.WorkPageSize && d.Item.Key == key {
			return d, ctx.Err()
		}
	}
	return m.WorkDetail{}, errObject
}
func (c *Client) ActOnWork(ctx context.Context, kind string, d m.WorkDetail, action, remark string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return m.ErrExpired
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if kind == "access" {
		for i, g := range c.requests {
			if g.ApplyID == d.ID && g.Status == "待审核" {
				if action == "approve" {
					c.requests[i].Status = "审核通过"
				} else {
					c.requests[i].Status = "审核不通过"
				}
				return nil
			}
		}
		return errObject
	}
	for i := range c.changes {
		entry := &c.changes[i]
		if entry.ID != d.ID {
			continue
		}
		switch {
		case action == "approve" && entry.CanReview:
			entry.Item.Status = "待执行"
			entry.CanExecute = true
		case action == "reject" && entry.CanReview:
			entry.Item.Status = "已终止"
		case action == "execute" && entry.CanExecute:
			entry.Item.Status = "执行完成"
			entry.CanExecute = false
		default:
			return errObject
		}
		entry.CanReview = false
		entry.LastOperation = remark
		return nil
	}
	return errObject
}
