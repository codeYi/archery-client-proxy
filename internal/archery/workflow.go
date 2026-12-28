package archery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	m "archery-desktop/internal/model"
	"golang.org/x/net/html"
)

var workflowStatus = map[string]string{
	"workflow_finish": "执行完成", "workflow_abort": "已终止", "workflow_manreviewing": "待审批",
	"workflow_review_pass": "待执行", "workflow_timingtask": "已定时", "workflow_queuing": "排队中",
	"workflow_executing": "执行中", "workflow_autoreviewwrong": "预检未通过", "workflow_exception": "执行异常",
}

func (c *Client) WorkPage(ctx context.Context, kind string, offset, limit int) (m.WorkPage, error) {
	return c.active.Load().workPage(ctx, kind, offset, limit)
}

func (s *session) workPage(ctx context.Context, kind string, offset, limit int) (m.WorkPage, error) {
	var out m.WorkPage
	route := "workflow/list/"
	args := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	switch kind {
	case "changes":
		route = "sqlworkflow_list/"
	case "sql":
		args.Set("workflow_type", "2")
	case "access":
		args.Set("workflow_type", "1")
	default:
		return out, errProtocol
	}
	body, err := s.request(ctx, http.MethodPost, route, args)
	if err != nil {
		return out, err
	}
	var page struct {
		Total *int `json:"total"`
		Rows  []struct {
			ID          json.RawMessage `json:"id"`
			Name        string          `json:"workflow_name"`
			Engineer    string          `json:"engineer_display"`
			Status      string          `json:"status"`
			SyntaxType  int             `json:"syntax_type"`
			Instance    string          `json:"instance__instance_name"`
			InstanceAlt string          `json:"instance_name"`
			Database    string          `json:"db_name"`
			Backup      any             `json:"is_backup"`
			AuditID     json.RawMessage `json:"audit_id"`
			Kind        int             `json:"workflow_type"`
			Title       string          `json:"workflow_title"`
			Owner       string          `json:"create_user_display"`
			Stage       string          `json:"current_audit"`
			Pending     *int            `json:"current_status"`
			Group       string          `json:"group_name"`
			Created     string          `json:"create_time"`
		} `json:"rows"`
	}
	if json.Unmarshal(body, &page) != nil || page.Total == nil || page.Rows == nil || *page.Total < len(page.Rows) || len(page.Rows) > limit {
		return out, errProtocol
	}
	out.Total = *page.Total
	out.Rows = make([]m.WorkItem, 0, len(page.Rows))
	for _, r := range page.Rows {
		item := m.WorkItem{Group: r.Group, Created: r.Created}
		if kind == "changes" {
			item.Key = strconv.FormatUint(positiveID(r.ID), 10)
			item.Title, item.Owner, item.Status = r.Name, r.Engineer, workflowStatus[r.Status]
			if item.Status == "" {
				item.Status = "未知状态"
			}
			switch r.SyntaxType {
			case 1:
				item.SQLType = "DDL"
			case 2:
				item.SQLType = "DML"
			}
			if r.Instance != "" {
				item.Instance = r.Instance
			} else {
				item.Instance = r.InstanceAlt
			}
			item.Database = r.Database
			item.Backup = parseBackupFlag(r.Backup)
		} else {
			if strconv.Itoa(r.Kind) != args.Get("workflow_type") || r.Pending == nil || *r.Pending != 0 {
				return m.WorkPage{}, errProtocol
			}
			item.Key = strconv.FormatUint(positiveID(r.AuditID), 10)
			item.Title, item.Owner, item.Stage, item.Status = r.Title, r.Owner, r.Stage, "待审批"
		}
		if !validID(item.Key) || item.Title == "" {
			return m.WorkPage{}, errProtocol
		}
		out.Rows = append(out.Rows, item)
	}
	return out, nil
}

// 待办中的 audit_id 不是业务编号。仅从当前用户的对应列表定位工单，
// 解析同源 302 后自行构造固定路由，保留反向代理前缀。
func (c *Client) WorkDetail(ctx context.Context, kind string, offset int, key string) (m.WorkDetail, error) {
	s := c.active.Load()
	var d m.WorkDetail
	page, err := s.workPage(ctx, kind, offset, m.WorkPageSize)
	if err != nil {
		return d, err
	}
	for _, item := range page.Rows {
		if item.Key == key {
			d.Item = item
			break
		}
	}
	if d.Item.Key == "" {
		return d, errors.New("工单已不在当前列表，请刷新后重试")
	}
	path := "detail/"
	if kind == "access" {
		path = "queryapplydetail/"
	}
	d.ID = key
	if kind != "changes" {
		id, err := s.send(ctx, http.MethodGet, "workflow/"+key+"/", nil, nil, path)
		if err != nil {
			return d, err
		}
		d.ID = string(id)
	}
	body, err := s.request(ctx, http.MethodGet, path+d.ID+"/", nil)
	if err != nil {
		return d, err
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return d, errProtocol
	}
	d.Flow, d.LastOperation = progressFromPage(doc)
	if kind == "access" {
		if err = s.accessScope(ctx, &d); err != nil {
			return d, err
		}
		d.CanReview = hasForm(doc, "query/privaudit/", map[string]string{"apply_id": d.ID, "audit_status": "1"}) &&
			hasForm(doc, "query/privaudit/", map[string]string{"apply_id": d.ID, "audit_status": "2"})
		return d, nil
	}
	status := ""
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch nodeAttr(n, "id") {
		case "editSqlContent":
			if n.Data == "input" {
				d.SQL = nodeAttr(n, "value")
			}
		case "workflow_detail_status":
			status = progressText(n)
		}
		if n.Data == "tr" && nodeAttr(n, "class") == "success" {
			var cols []string
			for cell := range n.ChildNodes() {
				if cell.Type == html.ElementNode && cell.Data == "td" {
					cols = append(cols, progressText(cell))
				}
			}
			if len(cols) == 10 {
				d.Instance, d.Database, d.Backup, d.SQLType = cols[1], cols[2], cols[6], cols[9]
			}
		}
	}
	if d.Instance == "" || d.Database == "" || strings.TrimSpace(d.SQL) == "" || workflowStatus[status] != d.Item.Status {
		return d, errors.New("工单状态已改变或未识别到完整 SQL，请刷新核对")
	}
	d.CanReview = kind == "sql" && status == "workflow_manreviewing" &&
		hasForm(doc, "passed/", map[string]string{"workflow_id": d.ID}) && hasForm(doc, "cancel/", map[string]string{"workflow_id": d.ID})
	d.CanExecute = kind == "changes" && status == "workflow_review_pass" && hasForm(doc, "execute/", map[string]string{"workflow_id": d.ID, "mode": "auto"})
	return d, nil
}

// 详情模板会截短库名。按标题检索可见申请并核对编号，展示完整范围。
func (s *session) accessScope(ctx context.Context, d *m.WorkDetail) error {
	for offset := 0; offset < 2000; offset += 100 {
		b, err := s.request(ctx, http.MethodPost, "query/applylist/", url.Values{"limit": {"100"}, "offset": {strconv.Itoa(offset)}, "search": {d.Item.Title}})
		if err != nil {
			return err
		}
		var list struct {
			Rows  []grantRow `json:"rows"`
			Total int        `json:"total"`
		}
		if json.Unmarshal(b, &list) != nil || list.Rows == nil {
			return errProtocol
		}
		for _, g := range list.Rows {
			if strconv.FormatUint(positiveID(g.ApplyID), 10) != d.ID {
				continue
			}
			scope := positiveID(g.PrivType)
			if g.Title != d.Item.Title || g.Status == nil || *g.Status != 0 || g.Instance == "" || g.DBList == "" || g.Expires == "" ||
				(scope != 1 && scope != 2) || (scope == 2 && g.TableList == "") {
				return errProtocol
			}
			d.Instance, d.Database, d.Limit, d.Expires = g.Instance, g.DBList, g.Limit, g.Expires
			if scope == 2 {
				d.Tables = g.TableList
			}
			return nil
		}
		if offset+len(list.Rows) >= list.Total || len(list.Rows) < 100 {
			break
		}
	}
	return errors.New("未找到完整权限范围，请刷新待办")
}

func nodeAttr(n *html.Node, key string) string { return attr(html.Token{Attr: n.Attr}, key) }

func parseBackupFlag(v any) string {
	switch b := v.(type) {
	case bool:
		if b {
			return "是"
		}
		return "否"
	case string:
		switch strings.ToLower(strings.TrimSpace(b)) {
		case "是", "true", "1", "yes":
			return "是"
		case "否", "false", "0", "no":
			return "否"
		}
	}
	return ""
}

func hasForm(doc *html.Node, route string, fields map[string]string) bool {
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.Data != "form" || !strings.EqualFold(nodeAttr(n, "method"), "post") || !strings.HasSuffix(nodeAttr(n, "action"), "/"+route) {
			continue
		}
		values := map[string]string{}
		for input := range n.Descendants() {
			if input.Type == html.ElementNode && input.Data == "input" && nodeAttr(input, "type") == "hidden" {
				values[nodeAttr(input, "name")] = nodeAttr(input, "value")
			}
		}
		match := true
		for name, value := range fields {
			if values[name] != value {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func (c *Client) ActOnWork(ctx context.Context, kind string, d m.WorkDetail, action, remark string) error {
	form := url.Values{"workflow_id": {d.ID}}
	route, path := "", "detail/"
	switch {
	case action == "execute" && kind == "changes" && d.CanExecute:
		route = "execute/"
		form.Set("mode", "auto")
	case (action == "approve" || action == "reject") && kind == "access" && d.CanReview:
		route, path = "query/privaudit/", "queryapplydetail/"
		form = url.Values{"apply_id": {d.ID}, "audit_remark": {remark}, "audit_status": {"1"}}
		if action == "reject" {
			form.Set("audit_status", "2")
		}
	case action == "approve" && kind == "sql" && d.CanReview:
		route = "passed/"
		form.Set("audit_remark", remark)
	case action == "reject" && kind == "sql" && d.CanReview:
		route = "cancel/"
		form.Set("cancel_remark", remark)
	default:
		return errForbidden
	}
	id, err := c.active.Load().send(ctx, http.MethodPost, route, form, nil, path)
	if err != nil {
		return err
	}
	if string(id) != d.ID {
		return errProtocol
	}
	return nil
}
