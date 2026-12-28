package desktop

import (
	"errors"
	"net/url"
	"reflect"
	"slices"
	"strings"

	m "archery-desktop/internal/model"
)

func (a *App) ChangeGroups() ([]string, error) {
	return call(a, func(c *connection) ([]string, error) { return c.api.ChangeGroups(c.ctx) })
}
func (a *App) ChangeInstances(group string) ([]string, error) {
	return call(a, func(c *connection) ([]string, error) { return c.api.ChangeInstances(c.ctx, group) })
}
func (a *App) ChangeDatabases(group, instance string) ([]string, error) {
	return call(a, func(c *connection) ([]string, error) {
		return c.api.ChangeDatabases(c.ctx, group, instance)
	})
}

type preparedChange struct {
	req    m.Change
	review m.ChangeReview
}

var errSubmitting = errors.New("已有工单操作正在处理")

// 预检与提交绑定同一登录、完整表单和服务端目标编号。只有本地语法与服务端预检均无错误才允许确认一次。
func (a *App) ReviewChange(req m.Change) (m.ChangeReview, error) {
	if !a.apply.TryLock() {
		return m.ChangeReview{}, errSubmitting
	}
	defer a.apply.Unlock()
	return call(a, func(c *connection) (m.ChangeReview, error) {
		c.prepared = nil
		if strings.TrimSpace(req.Title) == "" || len([]rune(req.Title)) > 50 || req.Group == "" || req.Instance == "" || req.Database == "" {
			return m.ChangeReview{}, errors.New("请填写工单标题并选择完整的变更目标")
		}
		if req.DemandURL != "" {
			u, err := url.Parse(req.DemandURL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || len([]rune(req.DemandURL)) > 500 {
				return m.ChangeReview{}, errors.New("请填写完整的 HTTP 或 HTTPS 需求链接")
			}
		}
		backup := "是"
		if req.NoBackup {
			backup = "否"
		}
		localAudit := auditChangeSQL(req.SQL, req.Database, req.Instance, backup, 0, nil)
		if !localAudit.Valid {
			return m.ChangeReview{Errors: 1, Audit: localAudit}, errors.New(localAudit.Error)
		}
		review, err := c.api.ReviewChange(c.ctx, req)
		if err != nil {
			return review, err
		}
		advices := review.Advices
		if len(advices) == 0 && review.Advice != "" {
			advices = []string{review.Advice}
		}
		review.Audit = auditChangeSQL(req.SQL, req.Database, req.Instance, backup, review.Affected, advices)
		if review.Errors == 0 && review.Audit.Valid {
			c.prepared = &preparedChange{req, review}
		}
		return review, nil
	})
}

func (a *App) SubmitChange(req m.Change, confirmed bool) (string, error) {
	if !confirmed {
		return "", errors.New("请确认提交 SQL 上线工单")
	}
	if !a.apply.TryLock() {
		return "", errSubmitting
	}
	defer a.apply.Unlock()
	return call(a, func(c *connection) (string, error) {
		p := c.prepared
		c.prepared = nil
		if p == nil || p.req != req || !p.review.Audit.Valid {
			return "", errors.New("工单信息已变化或预检已失效，请重新预检")
		}
		return c.api.SubmitChange(c.ctx, req, p.review)
	})
}

func validWorkPage(kind string, page int) bool {
	return (kind == "sql" || kind == "access" || kind == "changes") && page >= 0 && page < 1000000
}

func (a *App) WorkPage(kind string, page int, countsOnly bool) (m.WorkPage, error) {
	return call(a, func(c *connection) (m.WorkPage, error) {
		if !validWorkPage(kind, page) {
			return m.WorkPage{}, errors.New("工单列表参数错误")
		}
		limit := m.WorkPageSize
		if countsOnly {
			limit = 1
		}
		result, err := c.api.WorkPage(c.ctx, kind, page*m.WorkPageSize, limit)
		if countsOnly {
			result.Rows = []m.WorkItem{}
		}
		return result, err
	})
}

func enrichWorkDetail(kind string, d *m.WorkDetail) {
	if kind == "access" {
		return
	}
	d.Audit = auditChangeSQL(d.SQL, d.Database, d.Instance, d.Backup, 0, nil)
	if d.SQLType == "" {
		d.SQLType = d.Audit.SQLType
	}
	if d.Item.SQLType == "" {
		d.Item.SQLType = d.SQLType
	}
}

func normalizeWorkDetail(d m.WorkDetail) m.WorkDetail {
	d.ConfirmedRisks = nil
	if len(d.Audit.Tables) == 0 {
		d.Audit.Tables = nil
	}
	if len(d.Audit.Operations) == 0 {
		d.Audit.Operations = nil
	}
	if len(d.Audit.Risks) == 0 {
		d.Audit.Risks = nil
	}
	return d
}

func allRisksAcknowledged(risks []m.SQLRisk, confirmed []string) bool {
	for _, r := range risks {
		if !slices.Contains(confirmed, r.ID) {
			return false
		}
	}
	return true
}

func (a *App) WorkDetail(kind string, page int, key string) (m.WorkDetail, error) {
	return call(a, func(c *connection) (m.WorkDetail, error) {
		if !validWorkPage(kind, page) || key == "" {
			return m.WorkDetail{}, errors.New("工单参数错误")
		}
		d, err := c.api.WorkDetail(c.ctx, kind, page*m.WorkPageSize, key)
		if err == nil {
			enrichWorkDetail(kind, &d)
		}
		return d, err
	})
}

func (a *App) ActOnWork(kind string, page int, shown m.WorkDetail, action, remark string, confirmed bool) error {
	remark = strings.TrimSpace(remark)
	if !confirmed || !validWorkPage(kind, page) || shown.Item.Key == "" {
		return errors.New("请核对工单并确认操作")
	}
	if len([]rune(remark)) > 200 || (action == "reject" && remark == "") {
		return errors.New("驳回原因不能为空，审批意见最多 200 字")
	}
	if !a.apply.TryLock() {
		return errSubmitting
	}
	defer a.apply.Unlock()
	_, err := call(a, func(c *connection) (bool, error) {
		d, err := c.api.WorkDetail(c.ctx, kind, page*m.WorkPageSize, shown.Item.Key)
		if err != nil {
			return false, err
		}
		enrichWorkDetail(kind, &d)
		if !reflect.DeepEqual(normalizeWorkDetail(d), normalizeWorkDetail(shown)) {
			return false, errors.New("工单内容、审批节点或权限已变化，请刷新并重新核对")
		}
		switch action {
		case "execute":
			if !d.CanExecute || kind != "changes" || d.Item.Status != "待执行" {
				return false, errors.New("工单未通过终审或当前账号无执行权限")
			}
			if !d.Audit.Valid {
				return false, errors.New("SQL 语法或范围校验未通过，强门禁已拦截执行")
			}
		case "approve":
			if !d.CanReview || kind == "changes" {
				return false, errors.New("当前账号不可审批该工单")
			}
			if kind == "sql" {
				if !d.Audit.Valid {
					return false, errors.New("SQL 语法或范围校验未通过，强门禁已拦截审批，请驳回修改")
				}
				if !allRisksAcknowledged(d.Audit.Risks, shown.ConfirmedRisks) {
					return false, errors.New("请逐项勾选确认全部 SQL 风险提醒后再审批通过")
				}
			}
		case "reject":
			if !d.CanReview || kind == "changes" {
				return false, errors.New("当前账号不可审批该工单")
			}
		default:
			return false, errors.New("不支持的工单操作")
		}
		return true, c.api.ActOnWork(c.ctx, kind, d, action, remark)
	})
	return err
}
