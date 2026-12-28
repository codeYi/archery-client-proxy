package desktop

import (
	"errors"
	"net/url"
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
	return call(a, func(c *connection) ([]string, error) { return c.api.ChangeDatabases(c.ctx, group, instance) })
}

type preparedChange struct {
	req    m.Change
	review m.ChangeReview
}

var errSubmitting = errors.New("已有工单操作正在处理")

// 预检与提交绑定同一登录、完整表单和服务端目标编号。只有预检无错误才允许确认一次。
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
		if err := validateChange(req.SQL, req.Database); err != nil {
			return m.ChangeReview{}, err
		}
		review, err := c.api.ReviewChange(c.ctx, req)
		if err == nil && review.Errors == 0 {
			c.prepared = &preparedChange{req, review}
		}
		return review, err
	})
}
func (a *App) SubmitChange(req m.Change, confirmed bool) (string, error) {
	if !confirmed {
		return "", errors.New("请确认提交 SQL 变更工单")
	}
	if !a.apply.TryLock() {
		return "", errSubmitting
	}
	defer a.apply.Unlock()
	return call(a, func(c *connection) (string, error) {
		p := c.prepared
		c.prepared = nil
		if p == nil || p.req != req {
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

func (a *App) WorkDetail(kind string, page int, key string) (m.WorkDetail, error) {
	return call(a, func(c *connection) (m.WorkDetail, error) {
		if !validWorkPage(kind, page) || key == "" {
			return m.WorkDetail{}, errors.New("工单参数错误")
		}
		return c.api.WorkDetail(c.ctx, kind, page*m.WorkPageSize, key)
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
		if d != shown {
			return false, errors.New("工单内容、审批节点或权限已变化，请刷新并重新核对")
		}
		switch action {
		case "execute":
			if !d.CanExecute || kind != "changes" {
				return false, errors.New("工单未通过审批或当前账号无执行权限")
			}
		case "approve", "reject":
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
