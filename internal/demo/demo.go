// Package demo 以独立进程内样本模拟 Archery 会话。不访问网络、文件或数据库。
package demo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	m "archery-desktop/internal/model"
)

const instanceName = "analytics-mysql"
const groupName = "数据分析组"
const demoBase = "https://archery.example.invalid/"

type Client struct {
	mu       sync.Mutex
	active   bool
	requests []m.Grant
	changes  []m.WorkDetail
}

func New() *Client { return &Client{} }

func (c *Client) Login(ctx context.Context, _, _ string) (m.Session, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return m.Session{}, err
	}
	c.active = true
	c.changes = []m.WorkDetail{sampleChange("1", m.Change{Title: "更新订单状态", Instance: instanceName, Database: "commerce", Group: groupName, SQL: "UPDATE orders SET status = 'paid' WHERE order_id = 1001;"})}
	c.requests = []m.Grant{{
		ApplyID:   "1",
		DetailURL: demoBase + "queryapplydetail/1/",
		Owner:     "demo", Title: "订单趋势核对", Instance: instanceName, Database: "commerce", Table: "orders",
		Group: groupName, Expires: expires(), Status: "审核通过", Limit: 1000,
	}}
	return m.Session{User: "demo", DisplayName: "演示用户"}, nil
}

func (c *Client) Verify(context.Context, string) (m.Session, error) {
	return m.Session{}, errors.New("离线演示无需动态验证码")
}

func (c *Client) check(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return m.ErrExpired
	}
	return ctx.Err()
}

func (c *Client) Refresh(ctx context.Context) (m.Session, error) {
	if err := c.check(ctx); err != nil {
		return m.Session{}, err
	}
	return m.Session{User: "demo", DisplayName: "演示用户"}, nil
}

func (c *Client) Logout(context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.active = false
	c.requests = nil
	c.changes = nil
	return nil
}

func (c *Client) Instances(ctx context.Context) ([]string, error) {
	if err := c.check(ctx); err != nil {
		return nil, err
	}
	return []string{instanceName}, nil
}

func (c *Client) Resources(ctx context.Context, instance, db, table string) ([]string, error) {
	if err := c.check(ctx); err != nil {
		return nil, err
	}
	if instance != instanceName {
		return nil, errObject
	}
	if db == "" && table == "" {
		return []string{"commerce", "reports"}, nil
	}
	if table == "" {
		var names []string
		for _, t := range catalog {
			if t.db == db {
				names = append(names, t.name)
			}
		}
		if len(names) == 0 {
			return nil, errObject
		}
		return names, nil
	}
	t, err := lookup(db, table)
	if err != nil {
		return nil, err
	}
	cols := make([]string, len(t.columns))
	for i, col := range t.columns {
		cols[i] = col.name
	}
	return cols, nil
}

func (c *Client) Describe(ctx context.Context, instance, db, table string) (string, error) {
	if err := c.check(ctx); err != nil {
		return "", err
	}
	if instance != instanceName {
		return "", errObject
	}
	t, err := lookup(db, table)
	if err != nil {
		return "", err
	}
	return t.structure(), nil
}

func (t tableData) structure() string {
	fields := make([]string, 0, len(t.columns)+2)
	for _, col := range t.columns {
		fields = append(fields, fmt.Sprintf("  `%s` %s NOT NULL COMMENT '%s'", col.name, col.kind, col.label))
	}
	fields = append(fields, fmt.Sprintf("  PRIMARY KEY (`%s`)", t.columns[0].name))
	if t.index != "" {
		fields = append(fields, fmt.Sprintf("  KEY `idx_%s` (`%s`)", t.index, t.index))
	}
	return fmt.Sprintf("CREATE TABLE `%s` (\n%s\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='%s（演示）';", t.name, strings.Join(fields, ",\n"), t.label)
}

func (c *Client) Groups(ctx context.Context) ([]string, error) {
	if err := c.check(ctx); err != nil {
		return nil, err
	}
	return []string{groupName}, nil
}

func (c *Client) GroupsForInstance(ctx context.Context, instance string) (m.ApplicationGroups, error) {
	groups, err := c.Groups(ctx)
	if err != nil {
		return m.ApplicationGroups{}, err
	}
	out := m.ApplicationGroups{Groups: groups, Matching: []string{}}
	if instance == instanceName {
		out.Matching = []string{groupName}
	}
	return out, nil
}

func (c *Client) GroupInstances(ctx context.Context, group string) ([]string, error) {
	if err := c.check(ctx); err != nil {
		return nil, err
	}
	if group != groupName {
		return nil, errors.New("当前账号没有所选资源组")
	}
	return []string{instanceName}, nil
}

func (c *Client) Apply(ctx context.Context, req m.Application) (m.ApplicationReceipt, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return m.ApplicationReceipt{}, m.ErrExpired
	}
	if err := ctx.Err(); err != nil {
		return m.ApplicationReceipt{}, err
	}
	if req.Instance != instanceName || req.Group != groupName || (req.Database != "commerce" && req.Database != "reports") {
		return m.ApplicationReceipt{}, errObject
	}
	if req.Table != "" {
		if _, err := lookup(req.Database, req.Table); err != nil {
			return m.ApplicationReceipt{}, err
		}
	}
	if strings.TrimSpace(req.Title) == "" || req.Limit < 1 || req.Expires == "" {
		return m.ApplicationReceipt{}, errors.New("请完整填写申请资料")
	}
	for _, a := range c.requests {
		if a.Database == req.Database && a.Table == req.Table && a.Status == "待审核" {
			return m.ApplicationReceipt{}, errors.New("该对象已有待审核的演示申请")
		}
	}
	applyID := strconv.Itoa(len(c.requests) + 1)
	receipt := m.ApplicationReceipt{
		ListURL:   demoBase + "queryapplylist/",
		DetailURL: demoBase + "queryapplydetail/" + applyID + "/",
	}
	c.requests = append([]m.Grant{{
		ApplyID:   applyID,
		DetailURL: receipt.DetailURL,
		Owner:     "demo", Title: req.Title, Instance: req.Instance, Database: req.Database, Table: req.Table,
		Group: req.Group, Expires: req.Expires, Status: "待审核", Limit: req.Limit,
	}}, c.requests...)
	return receipt, nil
}

func (c *Client) Applications(ctx context.Context) ([]m.Grant, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return nil, m.ErrExpired
	}
	return slices.Clone(c.requests), ctx.Err()
}

func (c *Client) ApplicationProgress(ctx context.Context, applyID string) (m.ApplicationProgress, error) {
	rows, err := c.Applications(ctx)
	if err != nil {
		return m.ApplicationProgress{}, err
	}
	for _, row := range rows {
		if row.ApplyID == applyID {
			return m.ApplicationProgress{Status: row.Status, Flow: "数据分析组（演示）"}, nil
		}
	}
	return m.ApplicationProgress{}, errObject
}

func expires() string { return time.Now().AddDate(0, 1, 0).Format(time.DateOnly) }

func (c *Client) QueryAccess(ctx context.Context) (m.AccessSnapshot, error) {
	grants, err := c.Privileges(ctx)
	if err != nil {
		return m.AccessSnapshot{}, err
	}
	out := m.AccessSnapshot{Grants: make([]m.AccessGrant, 0, len(grants)), Complete: true}
	for _, g := range grants {
		out.Grants = append(out.Grants, m.AccessGrant{Instance: g.Instance, Database: g.Database, Table: g.Table, Expires: g.Expires, Limit: g.Limit})
	}
	return out, nil
}

func (c *Client) Privileges(ctx context.Context) ([]m.Grant, error) {
	if err := c.check(ctx); err != nil {
		return nil, err
	}
	var grants []m.Grant
	for _, t := range catalog {
		if !t.restricted {
			grants = append(grants, m.Grant{Owner: "demo", Instance: instanceName, Database: t.db, Table: t.name, Group: groupName, Expires: expires(), Status: "生效中", Limit: 1000})
		}
	}
	return grants, nil
}
