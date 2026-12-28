package archery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	m "archery-desktop/internal/model"
)

// 服务端既可能把编号编码成整数，也可能对长整数加引号。不要经过浮点数。
func positiveID(raw json.RawMessage) uint64 {
	var n json.Number
	if json.Unmarshal(raw, &n) != nil {
		return 0
	}
	id, err := strconv.ParseUint(n.String(), 10, 64)
	if err != nil {
		return 0
	}
	return id
}

// 只使用登录站点和数字编号生成链接，保留反向代理前缀，不复制服务端任意 URL。
func (s *session) detailURL(id uint64) string {
	if id == 0 {
		return ""
	}
	return s.base.JoinPath("queryapplydetail", strconv.FormatUint(id, 10)+"/").String()
}

// 标准版申请记录按 apply_id 降序排列。提交前取一条作为分界，避免复用同一对象的旧单。
func (s *session) latestApplication(ctx context.Context) (uint64, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	rows, err := s.grantRows(ctx, true, 1)
	if err != nil {
		return 0, err
	}
	var latest uint64
	for _, r := range rows {
		id := positiveID(r.ApplyID)
		if id == 0 {
			return 0, errProtocol
		}
		latest = max(latest, id)
	}
	return latest, nil
}

// user_display 可能是中文姓名。只有接口提供了登录名时才直接核对账号。
// 多个账号可能同时提交同名申请，不能直接取最近一条。
func (s *session) findApplication(ctx context.Context, req m.Application, before uint64) uint64 {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	rows, err := s.grantRows(ctx, true, 100)
	if err != nil {
		return 0
	}
	var match uint64
	var scope uint64 = 1
	if req.Table != "" {
		scope = 2
	}
	for _, r := range rows {
		if r.Title != req.Title || r.Instance != req.Instance || r.Group != req.Group ||
			r.DBList != req.Database || r.TableList != req.Table || r.Expires != req.Expires ||
			r.Limit != req.Limit || r.UserName != "" && r.UserName != s.user ||
			len(r.PrivType) != 0 && positiveID(r.PrivType) != scope {
			continue
		}
		id := positiveID(r.ApplyID)
		if id == 0 {
			return 0
		}
		if id > before {
			if match != 0 {
				return 0
			}
			match = id
		}
	}
	return match
}

// 正式提交只有一次。列表读取是辅助步骤，失败时仍返回已成功的申请回执。
func (s *session) submitApplication(ctx context.Context, req m.Application, form url.Values) (m.ApplicationReceipt, error) {
	var receipt m.ApplicationReceipt
	before, lookupErr := s.latestApplication(ctx)
	if errors.Is(lookupErr, m.ErrExpired) {
		return receipt, m.ErrExpired
	}
	if ctx.Err() != nil {
		return receipt, ctx.Err()
	}
	const route = "query/applyforprivileges/"
	body, err := s.request(ctx, http.MethodPost, route, form)
	if err != nil {
		return receipt, err
	}
	var result struct {
		Status  *int            `json:"status"`
		Msg     string          `json:"msg"`
		ApplyID json.RawMessage `json:"apply_id"`
		Data    json.RawMessage `json:"data"`
	}
	if json.Unmarshal(body, &result) != nil || result.Status == nil {
		return receipt, errProtocol
	}
	if *result.Status != 0 {
		return receipt, serviceError(route, *result.Status, result.Msg)
	}
	receipt.ListURL = s.base.JoinPath("queryapplylist/").String()
	// 部分部署直接返回 apply_id。标准 v1.12.0 通常返回空数组。
	id := positiveID(result.ApplyID)
	var data struct {
		ApplyID json.RawMessage `json:"apply_id"`
	}
	if json.Unmarshal(result.Data, &data) == nil {
		if nested := positiveID(data.ApplyID); nested != 0 {
			if id != 0 && nested != id {
				return receipt, nil
			}
			id = nested
		}
	}
	if id == 0 && lookupErr == nil {
		id = s.findApplication(ctx, req, before)
	}
	receipt.DetailURL = s.detailURL(id)
	return receipt, nil
}
