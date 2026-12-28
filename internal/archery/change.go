package archery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	m "archery-desktop/internal/model"
	"golang.org/x/net/html"
)

func validID(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n > 0 && id == strconv.FormatUint(n, 10)
}

type resource struct {
	name string
	id   uint64
}

func resourceID(items []resource, name string) uint64 {
	for _, item := range items {
		if item.name == name {
			return item.id
		}
	}
	return 0
}
func resourceNames(items []resource, err error) ([]string, error) {
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.name)
	}
	return names, nil
}

// 表单联动只缓存本会话最近选择的资源组及实例。预检和提交都绕过这份快照。
type changeCatalog struct {
	until   time.Time
	groups  []resource
	group   string
	targets []resource
}

func (s *session) changeGroups(ctx context.Context) ([]resource, error) {
	page, err := s.request(ctx, http.MethodGet, "submitsql/", nil)
	if err != nil {
		return nil, err
	}
	z := html.NewTokenizer(bytes.NewReader(page))
	var groups []resource
	inside := false
	for {
		t := z.Next()
		if t == html.ErrorToken {
			break
		}
		if t != html.StartTagToken && t != html.EndTagToken {
			continue
		}
		node := z.Token()
		if node.Data == "select" {
			inside = t == html.StartTagToken && attr(node, "id") == "group_name"
		}
		if inside && node.Data == "option" && t == html.StartTagToken {
			name, id := attr(node, "value"), attr(node, "group-id")
			if name == "" || !validID(id) {
				continue
			}
			n, _ := strconv.ParseUint(id, 10, 64)
			if old := resourceID(groups, name); old == 0 {
				groups = append(groups, resource{name, n})
			} else if old != n {
				return nil, errProtocol
			}
		}
	}
	if len(groups) == 0 {
		return nil, errors.New("未找到可用的上线资源组，请检查 SQL 上线权限")
	}
	return groups, nil
}
func (c *Client) ChangeGroups(ctx context.Context) ([]string, error) {
	s := c.active.Load()
	groups, err := s.changeGroups(ctx)
	if err == nil {
		s.changes.Store(&changeCatalog{groups: groups, until: time.Now().Add(30 * time.Second)})
	}
	return resourceNames(groups, err)
}

type writeInstance struct {
	instance
	ID json.RawMessage `json:"id"`
}

func (s *session) changeTargets(ctx context.Context, group string, fresh bool) (uint64, []resource, error) {
	if s == nil {
		return 0, nil, m.ErrExpired
	}
	var err error
	snapshot := s.changes.Load()
	if fresh || snapshot == nil || time.Now().After(snapshot.until) {
		groups, e := s.changeGroups(ctx)
		if e != nil {
			return 0, nil, e
		}
		snapshot = &changeCatalog{groups: groups, until: time.Now().Add(30 * time.Second)}
	} else if snapshot.group == group && group != "" {
		return resourceID(snapshot.groups, group), snapshot.targets, nil
	}
	groups := snapshot.groups
	groupID := resourceID(groups, group)
	if groupID == 0 {
		return 0, nil, errors.New("无权向该资源组提交变更")
	}
	var visible, linked []writeInstance
	if err = s.api(ctx, http.MethodGet, "group/user_all_instances/", url.Values{"db_type[]": {"mysql"}, "tag_codes[]": {"can_write"}}, &visible); err != nil {
		return 0, nil, err
	}
	if err = s.api(ctx, http.MethodPost, "group/instances/", url.Values{"group_name": {group}, "db_type": {"mysql"}, "tag_code": {"can_write"}}, &linked); err != nil {
		return 0, nil, err
	}
	if visible == nil || linked == nil {
		return 0, nil, errProtocol
	}
	allowed := map[string]uint64{}
	for _, i := range visible {
		if i.Engine == "mysql" && i.Name != "" {
			allowed[i.Name] = positiveID(i.ID)
		}
	}
	var targets []resource
	for _, i := range linked {
		id := positiveID(i.ID)
		if i.Engine == "mysql" && id > 0 && allowed[i.Name] == id {
			targets = append(targets, resource{i.Name, id})
			delete(allowed, i.Name)
		}
	}
	if !fresh {
		s.changes.Store(&changeCatalog{until: snapshot.until, groups: groups, group: group, targets: targets})
	}
	return groupID, targets, nil
}
func (c *Client) ChangeInstances(ctx context.Context, group string) ([]string, error) {
	_, items, err := c.active.Load().changeTargets(ctx, group, false)
	return resourceNames(items, err)
}

func (s *session) changeDatabases(ctx context.Context, group, name string, fresh bool) (m.ChangeReview, []string, error) {
	var result m.ChangeReview
	gid, targets, err := s.changeTargets(ctx, group, fresh)
	if err != nil {
		return result, nil, err
	}
	iid := resourceID(targets, name)
	if iid == 0 {
		return result, nil, errors.New("目标不属于当前资源组的可写 MySQL 实例")
	}
	var dbs []string
	err = s.api(ctx, http.MethodGet, "instance/instance_resource/", url.Values{"instance_name": {name}, "resource_type": {"database"}}, &dbs)
	if err != nil {
		return result, nil, err
	}
	if dbs == nil {
		return result, nil, errProtocol
	}
	result.GroupID, result.InstanceID = gid, iid
	return result, dbs, nil
}
func (c *Client) ChangeDatabases(ctx context.Context, group, instance string) ([]string, error) {
	_, names, err := c.active.Load().changeDatabases(ctx, group, instance, false)
	return names, err
}

func (s *session) verifyChange(ctx context.Context, req m.Change) (m.ChangeReview, error) {
	result, dbs, err := s.changeDatabases(ctx, req.Group, req.Instance, true)
	if err != nil {
		return result, err
	}
	if req.Database == "" || strings.ContainsAny(req.Database, "\x00\x60\r\n") || !slices.Contains(dbs, req.Database) {
		return result, errors.New("该实例中未找到目标库")
	}
	var flow struct {
		Display string `json:"auditors_display"`
	}
	err = s.api(ctx, http.MethodPost, "group/auditors/", url.Values{"group_name": {req.Group}, "workflow_type": {"2"}}, &flow)
	result.Flow = flow.Display
	return result, err
}

func (s *session) postJSON(ctx context.Context, route string, data, output any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return errProtocol
	}
	b, err := s.send(ctx, http.MethodPost, route, nil, payload, "")
	if err != nil {
		return err
	}
	if json.Unmarshal(b, output) != nil {
		return errProtocol
	}
	return nil
}

func (c *Client) ReviewChange(ctx context.Context, req m.Change) (m.ChangeReview, error) {
	s := c.active.Load()
	r, err := s.verifyChange(ctx, req)
	if err != nil {
		return r, err
	}
	var check struct {
		Errors   *int   `json:"error_count"`
		Warnings *int   `json:"warning_count"`
		Critical bool   `json:"is_critical"`
		Affected *int64 `json:"affected_rows"`
		Rows     []struct {
			Level   *int   `json:"errlevel"`
			Rows    int64  `json:"affected_rows"`
			Message string `json:"errormessage"`
		} `json:"rows"`
	}
	err = s.postJSON(ctx, "api/v1/workflow/sqlcheck/", map[string]any{"full_sql": req.SQL, "instance_id": r.InstanceID, "db_name": req.Database}, &check)
	if err != nil {
		return r, err
	}
	if check.Errors == nil || check.Warnings == nil || *check.Errors < 0 || *check.Warnings < 0 || len(check.Rows) == 0 {
		return r, errProtocol
	}
	r.Errors, r.Warnings = *check.Errors, *check.Warnings
	if check.Critical {
		r.Errors = max(r.Errors, 1)
	}
	for _, row := range check.Rows {
		if row.Level == nil || *row.Level < 0 || *row.Level > 2 {
			return r, errProtocol
		}
		if *row.Level == 2 {
			r.Errors = max(r.Errors, 1)
		}
		if *row.Level == 1 {
			r.Warnings = max(r.Warnings, 1)
		}
		if *row.Level > 0 {
			adv := reviewAdvice(row.Message)
			if r.Advice == "" {
				r.Advice = adv
			}
			if !slices.Contains(r.Advices, adv) {
				r.Advices = append(r.Advices, adv)
			}
		}
		r.Affected += row.Rows
	}
	if check.Affected != nil && *check.Affected > 0 {
		r.Affected = *check.Affected
	}
	return r, nil
}

// 审核信息可能带有连接信息、内部路径和 SQL，仅显示已知问题的本地提示。
func reviewAdvice(msg string) string {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "where"):
		return "请核对 WHERE 筛选范围"
	case strings.Contains(lower, "index") || strings.Contains(msg, "索引"):
		return "请检查索引及扫描范围"
	case strings.Contains(lower, "syntax") || strings.Contains(msg, "语法"):
		return "请检查目标 MySQL 版本支持的语法"
	case strings.Contains(lower, "doesn't exist") || strings.Contains(msg, "不存在"):
		return "请检查库、表及字段名"
	case strings.Contains(lower, "limit") || strings.Contains(msg, "行数"):
		return "请核对影响行数限制"
	default:
		return "请核对 SQL 和站点审核规则"
	}
}

func (c *Client) SubmitChange(ctx context.Context, req m.Change, review m.ChangeReview) (string, error) {
	s := c.active.Load()
	target, err := s.verifyChange(ctx, req)
	if err != nil {
		return "", err
	}
	if review.Errors != 0 || target.GroupID != review.GroupID || target.InstanceID != review.InstanceID || target.Flow != review.Flow {
		return "", errors.New("变更目标或审批流程已更新，请重新预检")
	}
	var receipt struct {
		ID json.RawMessage `json:"workflow_id"`
	}
	err = s.postJSON(ctx, "api/v1/workflow/", map[string]any{
		"workflow":    map[string]any{"workflow_name": req.Title, "demand_url": req.DemandURL, "group_id": target.GroupID, "instance": target.InstanceID, "db_name": req.Database, "is_backup": !req.NoBackup, "run_date_start": "", "run_date_end": ""},
		"sql_content": req.SQL,
	}, &receipt)
	if err != nil {
		return "", err
	}
	id := positiveID(receipt.ID)
	if id == 0 {
		return "", errProtocol
	}
	return strconv.FormatUint(id, 10), nil
}
