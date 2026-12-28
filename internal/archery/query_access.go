package archery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	m "archery-desktop/internal/model"
	"golang.org/x/net/html"
)

// 标准模板把权限管理按钮放在 privilege_id 列。普通账号的格式化函数体为空。
// 跳过脚本中的注释和字符串，不执行页面代码，也不把显示名当登录名。
var (
	accessScriptToken    = regexp.MustCompile(`(?s)//[^\n\r]*|/\*.*?\*/|'(?:\\.|[^'\\])*'|"(?:\\.|[^"\\])*"|\x60(?:\\.|[^\x60\\])*\x60|\bfield\s*:\s*(?:'privilege_id'|"privilege_id")`)
	emptyAccessFormatter = regexp.MustCompile(`^\s*,\s*formatter\s*:\s*function\s*\(\s*value\s*,\s*row\s*,\s*index\s*\)\s*\{\s*\}`)
)

func personalAccessPage(page []byte) (bool, string) {
	z := html.NewTokenizer(bytes.NewReader(page))
	var table, script, column, users bool
	var display string
	for {
		switch z.Next() {
		case html.ErrorToken:
			return z.Err() == io.EOF && table && column, display
		case html.StartTagToken:
			t := z.Token()
			switch t.Data {
			case "table":
				if attr(t, "id") == "privileges-list" {
					if table {
						return false, ""
					}
					table = true
				}
			case "select":
				users = attr(t, "id") == "user_display"
			case "option":
				if v := attr(t, "value"); users && v != "" && v != "all" {
					if display != "" && display != v {
						return false, ""
					}
					display = v
				}
			case "script":
				kind := attr(t, "type")
				script = attr(t, "src") == "" && (kind == "" || kind == "text/javascript" || kind == "application/javascript")
			}
		case html.EndTagToken:
			switch z.Token().Data {
			case "script":
				script = false
			case "select":
				users = false
			}
		case html.TextToken:
			if !script {
				continue
			}
			text := z.Text()
			for {
				loc := accessScriptToken.FindIndex(text)
				if loc == nil {
					break
				}
				if text[loc[0]] == 'f' {
					if column || !emptyAccessFormatter.Match(text[loc[1]:]) {
						return false, ""
					}
					column = true
				}
				text = text[loc[1]:]
			}
		}
	}
}

const (
	accessPageSize = 100
	accessMaxPages = 20
)

// QueryAccess 只核对登录用户的明细授权。角色权限不一定有明细，不能据此拒绝查询。
func (c *Client) QueryAccess(ctx context.Context) (m.AccessSnapshot, error) {
	s := c.active.Load()
	if s == nil || s.user == "" {
		return m.AccessSnapshot{}, m.ErrExpired
	}
	bounded, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := s.queryAccess(bounded)
	if s.lifetime.Err() != nil || errors.Is(err, m.ErrExpired) {
		return m.AccessSnapshot{}, m.ErrExpired
	}
	if ctx.Err() != nil {
		return m.AccessSnapshot{}, ctx.Err()
	}
	return out, err
}

type accessRow struct {
	ID       json.RawMessage `json:"privilege_id"`
	User     json.RawMessage `json:"user_name"`
	Display  string          `json:"user_display"`
	Instance string          `json:"instance__instance_name"`
	Database string          `json:"db_name"`
	Table    string          `json:"table_name"`
	Kind     json.RawMessage `json:"priv_type"`
	Limit    json.Number     `json:"limit_num"`
	Expires  string          `json:"valid_date"`
	Deleted  json.RawMessage `json:"is_deleted"`
}

func (r accessRow) grant(today string) (m.AccessGrant, bool) {
	limit, err := strconv.Atoi(r.Limit.String())
	if err != nil || limit <= 0 || strings.TrimSpace(r.Instance) == "" || strings.TrimSpace(r.Database) == "" {
		return m.AccessGrant{}, false
	}
	if _, err := time.Parse(time.DateOnly, r.Expires); err != nil || r.Expires < today {
		return m.AccessGrant{}, false
	}
	if len(r.Deleted) != 0 && string(r.Deleted) != "0" && string(r.Deleted) != "false" {
		return m.AccessGrant{}, false
	}
	switch positiveID(r.Kind) {
	case 1:
		if r.Table != "" && r.Table != "*" {
			return m.AccessGrant{}, false
		}
		r.Table = ""
	case 2:
		if r.Database == "*" || strings.TrimSpace(r.Table) == "" || r.Table == "*" {
			return m.AccessGrant{}, false
		}
	default:
		return m.AccessGrant{}, false
	}
	return m.AccessGrant{Instance: r.Instance, Database: r.Database, Table: r.Table, Limit: limit, Expires: r.Expires}, true
}

func (s *session) queryAccess(ctx context.Context) (m.AccessSnapshot, error) {
	page, err := s.request(ctx, http.MethodGet, "queryuserprivileges/", nil)
	if errors.Is(err, m.ErrExpired) {
		return m.AccessSnapshot{}, err
	}
	if ctx.Err() != nil {
		return m.AccessSnapshot{}, ctx.Err()
	}
	personal, display := personalAccessPage(page)
	out := m.AccessSnapshot{Grants: []m.AccessGrant{}}
	// 标准列表不提供登录名。先暂存这些记录，一旦后续页面出现混合身份就全部放弃。
	var implicit []m.AccessGrant
	seen := make(map[uint64]bool)
	today := time.Now().Format(time.DateOnly)
	offset, total := 0, -1
	consistent, validRows := err == nil, true
	var hasUser, hasAnonymous bool
	for range accessMaxPages {
		data, err := s.request(ctx, http.MethodPost, "query/userprivileges/", url.Values{
			"offset": {strconv.Itoa(offset)}, "limit": {strconv.Itoa(accessPageSize)},
		})
		if err != nil {
			if offset == 0 || errors.Is(err, m.ErrExpired) {
				return m.AccessSnapshot{}, err
			}
			break
		}
		var batch struct {
			Status json.RawMessage   `json:"status"`
			Total  json.Number       `json:"total"`
			Rows   []json.RawMessage `json:"rows"`
		}
		if json.Unmarshal(data, &batch) != nil || batch.Rows == nil || len(batch.Rows) > accessPageSize {
			break
		}
		if len(batch.Status) != 0 && string(batch.Status) != "0" {
			break
		}
		n, err := strconv.Atoi(batch.Total.String())
		if err != nil || n < 0 || total >= 0 && n != total || offset+len(batch.Rows) > n {
			consistent = false
		}
		total = n
		for _, raw := range batch.Rows {
			var r accessRow
			if json.Unmarshal(raw, &r) != nil {
				validRows = false
				if len(r.User) != 0 || r.Display == "" || display != "" && display != r.Display {
					personal = false
				}
				continue
			}
			if len(r.User) != 0 {
				hasUser = true
				var username string
				if json.Unmarshal(r.User, &username) != nil || username != s.user {
					personal = false
					continue
				}
			} else if !personal || strings.TrimSpace(r.Display) == "" || display != "" && r.Display != display {
				personal = false
				continue
			} else {
				hasAnonymous = true
				display = r.Display
			}
			id := positiveID(r.ID)
			if id == 0 {
				consistent = false
			} else if seen[id] {
				consistent = false
				continue
			}
			seen[id] = true
			grant, valid := r.grant(today)
			if !valid {
				validRows = false
				continue
			}
			if len(r.User) != 0 {
				out.Grants = append(out.Grants, grant)
			} else {
				implicit = append(implicit, grant)
			}
		}
		if hasUser && hasAnonymous {
			personal = false
		}
		offset += len(batch.Rows)
		// 管理或未知页面至多检查一页，绝不遍历其他用户的权限明细。
		if !personal || !consistent || len(batch.Rows) == 0 || offset >= total {
			out.Complete = personal && consistent && validRows && offset == total
			break
		}
	}
	if personal {
		out.Grants = append(out.Grants, implicit...)
	}
	return out, nil
}
