package archery

import (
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
)

func (c *Client) Groups(ctx context.Context) ([]string, error) {
	return c.active.Load().groups(ctx)
}

func (s *session) groups(ctx context.Context) ([]string, error) {
	page, err := s.request(ctx, http.MethodGet, "queryapplylist/", nil)
	if err != nil {
		return nil, err
	}
	groups := inspectPage(page).groups
	if len(groups) == 0 {
		return nil, errors.New("未找到可用资源组，请检查查询申请权限及资源组设置")
	}
	seen := make(map[string]bool, len(groups))
	unique := groups[:0]
	for _, group := range groups {
		if !seen[group] {
			seen[group] = true
			unique = append(unique, group)
		}
	}
	return unique, nil
}

func (c *Client) GroupInstances(ctx context.Context, group string) ([]string, error) {
	return c.active.Load().groupInstances(ctx, group)
}

// 资源组接口描述组内的关联关系。只返回当前账号也能读取的 MySQL 实例。
func (s *session) groupInstances(ctx context.Context, group string) ([]string, error) {
	if s == nil {
		return nil, m.ErrExpired
	}
	if strings.TrimSpace(group) == "" {
		return nil, errors.New("请先选择资源组")
	}
	groups, err := s.groups(ctx)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(groups, group) {
		return nil, errors.New("当前账号没有所选资源组")
	}
	visible, err := s.fetchInstances(ctx)
	if err != nil {
		return nil, err
	}
	items, err := s.fetchGroupInstances(ctx, group)
	if err != nil {
		return nil, err
	}
	allowed := make(map[string]bool, len(visible))
	for _, name := range visible {
		allowed[name] = true
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		if item.Engine == "mysql" && allowed[item.Name] {
			names = append(names, item.Name)
			delete(allowed, item.Name)
		}
	}
	return names, nil
}

// 仅查询已核对过可见性的资源组。调用方还需与账号可读实例取交集。
func (s *session) fetchGroupInstances(ctx context.Context, group string) ([]instance, error) {
	var items []instance
	err := s.api(ctx, http.MethodPost, "group/instances/", url.Values{
		"group_name": {group}, "tag_code": {"can_read"}, "db_type": {"mysql"},
	}, &items)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return nil, errProtocol
	}
	return items, nil
}

// 提交时重新核对组内实例，不信任先前下拉框的结果。
func (s *session) checkGroup(ctx context.Context, group, target string) (string, error) {
	names, err := s.groupInstances(ctx, group)
	if err != nil {
		return "", err
	}
	if !slices.Contains(names, target) {
		return "", errors.New("此资源组未关联目标查询实例，请更换资源组")
	}
	var flow struct {
		Auditors string `json:"auditors"`
	}
	err = s.api(ctx, http.MethodPost, "group/auditors/", url.Values{
		"group_name": {group}, "workflow_type": {"1"},
	}, &flow)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(flow.Auditors) == "" {
		return "", errors.New("资源组尚未配置查询审批流程，请联系管理员")
	}
	return flow.Auditors, nil
}

// Apply 是唯一创建业务申请的接口，提交前必须由用户明确确认；审批由 Archery 负责。
func (c *Client) Apply(ctx context.Context, req m.Application) (m.ApplicationReceipt, error) {
	if req.Group == "" || req.Instance == "" || req.Database == "" || strings.TrimSpace(req.Title) == "" || req.Limit <= 0 {
		return m.ApplicationReceipt{}, errors.New("请填写完整申请资料，申请行数须为正整数")
	}
	if _, err := time.Parse(time.DateOnly, req.Expires); err != nil {
		return m.ApplicationReceipt{}, errors.New("申请有效期应为年-月-日")
	}
	// 上游用逗号拼接数据库和表清单，不接受会改变授权范围的名称。
	if strings.Contains(req.Database, ",") || strings.Contains(req.Table, ",") {
		return m.ApplicationReceipt{}, errors.New("该版本不支持申请名称包含逗号的库表")
	}
	s := c.active.Load()
	auditors, err := s.checkGroup(ctx, req.Group, req.Instance)
	if err != nil {
		return m.ApplicationReceipt{}, err
	}
	form := url.Values{
		"title": {req.Title}, "group_name": {req.Group}, "instance_name": {req.Instance},
		"valid_date": {req.Expires}, "limit_num": {strconv.Itoa(req.Limit)},
		"workflow_auditors": {auditors},
	}
	if req.Table == "" {
		form.Set("priv_type", "1")
		form.Set("db_list[]", req.Database)
	} else {
		form.Set("priv_type", "2")
		form.Set("db_name", req.Database)
		form.Set("table_list[]", req.Table)
	}
	return s.submitApplication(ctx, req, form)
}

type grantRow struct {
	ApplyID   json.RawMessage `json:"apply_id"`
	UserName  string          `json:"user_name"`
	PrivType  json.RawMessage `json:"priv_type"`
	Owner     string          `json:"user_display"`
	Instance  string          `json:"instance__instance_name"`
	Database  string          `json:"db_name"`
	DBList    string          `json:"db_list"`
	Table     string          `json:"table_name"`
	TableList string          `json:"table_list"`
	Group     string          `json:"group_name"`
	Title     string          `json:"title"`
	Expires   string          `json:"valid_date"`
	Status    *int            `json:"status"`
	Limit     int             `json:"limit_num"`
}

func (c *Client) Applications(ctx context.Context) ([]m.Grant, error) {
	return c.active.Load().listGrants(ctx, true)
}

func (c *Client) Privileges(ctx context.Context) ([]m.Grant, error) {
	return c.active.Load().listGrants(ctx, false)
}

// 采用服务端可见范围，审批员和管理员可能看见其他用户。
func (s *session) grantRows(ctx context.Context, applications bool, limit int) ([]grantRow, error) {
	route := "query/userprivileges/"
	if applications {
		route = "query/applylist/"
	}
	body, err := s.request(ctx, http.MethodPost, route, url.Values{"limit": {strconv.Itoa(limit)}, "offset": {"0"}})
	if err != nil {
		return nil, err
	}
	var list struct {
		Rows []grantRow `json:"rows"`
	}
	if json.Unmarshal(body, &list) != nil || list.Rows == nil {
		return nil, errProtocol
	}
	return list.Rows, nil
}

func (s *session) listGrants(ctx context.Context, applications bool) ([]m.Grant, error) {
	rows, err := s.grantRows(ctx, applications, 100)
	if err != nil {
		return nil, err
	}
	grants := make([]m.Grant, 0, len(rows))
	for _, r := range rows {
		var applyID, detailURL string
		status := "生效中"
		if applications {
			r.Database, r.Table = r.DBList, r.TableList
			if id := positiveID(r.ApplyID); id != 0 {
				applyID = strconv.FormatUint(id, 10)
				detailURL = s.detailURL(id)
			}
			states := [...]string{"待审核", "审核通过", "审核不通过", "审核取消"}
			status = "未知"
			if r.Status != nil && *r.Status >= 0 && *r.Status < len(states) {
				status = states[*r.Status]
			}
		}
		grants = append(grants, m.Grant{
			ApplyID: applyID, DetailURL: detailURL, Owner: r.Owner, Instance: r.Instance, Database: r.Database, Table: r.Table,
			Group: r.Group, Title: r.Title, Expires: r.Expires, Status: status, Limit: r.Limit,
		})
	}
	return grants, nil
}
