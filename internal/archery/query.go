package archery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	m "archery-desktop/internal/model"
)

type instance struct {
	Name   string `json:"instance_name"`
	Engine string `json:"db_type"`
}

type instanceSet struct {
	names []string
	until time.Time
}

type instanceRefresh struct {
	done chan struct{}
	err  error
}

func (c *Client) Instances(ctx context.Context) ([]string, error) {
	return c.active.Load().fetchInstances(ctx)
}

// 手动刷新和申请权限时始终向服务端重新核对，调用方不能修改缓存。
func (s *session) fetchInstances(ctx context.Context) ([]string, error) {
	names, err := s.readableInstances(ctx, true)
	return slices.Clone(names), err
}

func (s *session) instanceSnapshot() *instanceSet {
	list := s.instances.Load()
	if list == nil || !time.Now().Before(list.until) {
		return nil
	}
	return list
}

// 返回会话内只读快照。过期时并发查询共用一次请求，等待者可以单独取消。
func (s *session) readableInstances(ctx context.Context, force bool) ([]string, error) {
	if s == nil {
		return nil, m.ErrExpired
	}
	for {
		if !force {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if s.lifetime.Err() != nil {
				return nil, context.Canceled
			}
			if list := s.instanceSnapshot(); list != nil {
				return list.names, nil
			}
		}
		s.instanceMu.Lock()
		if !force && s.instanceSnapshot() != nil {
			s.instanceMu.Unlock()
			continue // 等锁时刷新已完成。
		}
		call := s.instanceCall
		start := force || call == nil
		if start {
			call = &instanceRefresh{done: make(chan struct{})}
			s.instanceCall = call
			s.instances.Store(nil)
		}
		s.instanceMu.Unlock()

		if start {
			if err := s.refreshInstances(ctx, call); err != nil {
				return nil, err
			}
		} else {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-s.lifetime.Done():
				return nil, context.Canceled
			case <-call.done:
				if call.err != nil {
					return nil, call.err
				}
			}
		}
		force = false // 始终从最新快照读取，期间可能发生了强制刷新。
	}
}

func (s *session) refreshInstances(ctx context.Context, call *instanceRefresh) error {
	names, err := s.requestInstances(ctx)
	s.instanceMu.Lock()
	defer s.instanceMu.Unlock()
	defer close(call.done)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = s.lifetime.Err()
	}
	// 更晚的强制刷新优先，旧响应不能恢复已撤销权限或清除新快照。
	if s.instanceCall == call {
		s.instanceCall = nil
		if err == nil {
			s.instances.Store(&instanceSet{names: names, until: time.Now().Add(30 * time.Second)})
		}
	} else if err == nil && s.instanceCall == nil && s.instanceSnapshot() == nil {
		err = errors.New("可读实例列表已变更，请刷新后重试")
	}
	// 共享服务端错误。发起者自己取消时，其余等待者仍可重新核对。
	if ctx.Err() == nil {
		call.err = err
	}
	return err
}

func (s *session) requestInstances(ctx context.Context) ([]string, error) {
	var items []instance
	err := s.api(ctx, http.MethodGet, "group/user_all_instances/", url.Values{
		"db_type[]": {"mysql"}, "tag_codes[]": {"can_read"},
	}, &items)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return nil, errProtocol
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		if item.Engine == "mysql" && item.Name != "" {
			names = append(names, item.Name)
		}
	}
	return names, nil
}

// 某些上游元数据接口只检查实例名。每次调用先核对可读 MySQL 列表，
// 短期快照仅属于该会话，显式刷新或请求失败都会替换旧授权。
func (s *session) allowInstance(ctx context.Context, name string) error {
	names, err := s.readableInstances(ctx, false)
	if err != nil {
		return err
	}
	if !slices.Contains(names, name) {
		return errors.New("当前账号不可查询该 MySQL 实例，请刷新实例列表")
	}
	return nil
}

// v1.12.0 元数据查询由 MySQL 适配器引用标识符，不向它传入引号边界。
func (s *session) allowMetadata(ctx context.Context, instance, db, table string) error {
	if strings.ContainsAny(db+table, "\x00\x60\r\n") {
		return errors.New("库表名包含该版本不支持的特殊字符")
	}
	return s.allowInstance(ctx, instance)
}

func (c *Client) Resources(ctx context.Context, instance, db, table string) ([]string, error) {
	if instance == "" || (db == "" && table != "") {
		return nil, errors.New("请先选择实例和上层对象")
	}
	kind := "database"
	if db != "" {
		kind = "table"
	}
	if table != "" {
		kind = "column"
	}
	s := c.active.Load()
	if err := s.allowMetadata(ctx, instance, db, table); err != nil {
		return nil, err
	}
	var items []string
	err := s.api(ctx, http.MethodGet, "instance/instance_resource/", url.Values{
		"instance_name": {instance}, "resource_type": {kind}, "db_name": {db}, "tb_name": {table},
	}, &items)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return nil, errProtocol
	}
	return items, nil
}

func (c *Client) Describe(ctx context.Context, instance, db, table string) (string, error) {
	if instance == "" || db == "" || table == "" {
		return "", errors.New("请选择要查看的表")
	}
	s := c.active.Load()
	if err := s.allowMetadata(ctx, instance, db, table); err != nil {
		return "", err
	}
	var result struct {
		Rows [][]string `json:"rows"`
	}
	err := s.api(ctx, http.MethodPost, "instance/describetable/", url.Values{
		"instance_name": {instance}, "db_name": {db}, "tb_name": {table}, "schema_name": {""},
	}, &result)
	if err != nil {
		return "", err
	}
	// MySQL 的 SHOW CREATE TABLE 和 SHOW CREATE VIEW 均在第二列返回定义。
	if len(result.Rows) == 0 || len(result.Rows[0]) < 2 {
		return "", errProtocol
	}
	return result.Rows[0][1], nil
}

// wireValue 保留 JSON 数值原文；空字符串和 NULL 在 Go 及前端始终分开。
type wireValue string

func (v *wireValue) UnmarshalJSON(raw []byte) error {
	if len(raw) == 0 {
		return errProtocol
	}
	if raw[0] == '"' {
		// 外层解码器已验证 JSON 语法。普通文本直接复制到结果字符串；
		// 转义序列和无效 UTF-8 仍交给标准库处理。
		if len(raw) >= 2 && bytes.IndexByte(raw, '\\') < 0 && utf8.Valid(raw) {
			*v = wireValue(raw[1 : len(raw)-1])
			return nil
		}
		return json.Unmarshal(raw, (*string)(v))
	}
	if !bytes.Equal(raw, []byte("null")) {
		*v = wireValue(raw)
	}
	return nil
}

// HTTP 的字节数不能代表解码后的大小（例如包含大量 0 的小数值矩阵）。
// 按行解码并提前核对快照预算，避免分配整份中间结果后才发现已超限。
type wireRows struct {
	ctx    context.Context
	budget int
	values [][]*string
}

var errSnapshot = fmt.Errorf("%w（结果超过客户端快照预算），请缩小查询范围", m.ErrResultTooLarge)

func (rows *wireRows) UnmarshalJSON(raw []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	head, err := decoder.Token()
	if err != nil || head != json.Delim('[') {
		return errProtocol
	}
	budget := rows.budget
	rows.values = make([][]*string, 0)
	var row []*wireValue
	for decoder.More() {
		if err := rows.ctx.Err(); err != nil {
			return err
		}
		if err := decoder.Decode(&row); err != nil || len(row) == 0 {
			return errProtocol
		}
		budget -= 24 + 24*len(row)
		for _, cell := range row {
			if cell != nil {
				budget -= len(*cell)
			}
		}
		if budget < 0 {
			return errSnapshot
		}
		line := make([]*string, len(row))
		for i, v := range row {
			line[i] = (*string)(v)
		}
		// 只复用临时指针数组。清空旧指针，防止下一行解码时改写已交付的字符串。
		clear(row)
		rows.values = append(rows.values, line)
	}
	if end, err := decoder.Token(); err != nil || end != json.Delim(']') {
		return errProtocol
	}
	return nil
}

type queryData struct {
	Columns  []string  `json:"column_list"`
	Rows     wireRows  `json:"rows"`
	Duration wireValue `json:"query_time"`
	Delay    wireValue `json:"seconds_behind_master"`
	Masked   bool      `json:"is_masked"`
	RuleHit  bool      `json:"mask_rule_hit"`
}

// Query 只传入服务层已校验的一条只读语句；不改写 LIMIT，不重发、补查或自行脱敏。
func (c *Client) Query(ctx context.Context, req m.Query) (m.Result, error) {
	if req.Instance == "" || req.Database == "" || req.SQL == "" || req.Limit < 0 {
		return m.Result{}, errors.New("查询参数不完整或行数无效")
	}
	s := c.active.Load()
	if err := s.allowInstance(ctx, req.Instance); err != nil {
		return m.Result{}, err
	}
	data := queryData{Rows: wireRows{ctx: ctx, budget: m.SnapshotBytes}}
	err := s.api(ctx, http.MethodPost, "query/", url.Values{
		"instance_name": {req.Instance}, "db_name": {req.Database}, "sql_content": {req.SQL},
		"limit_num": {strconv.Itoa(req.Limit)}, "tb_name": {""}, "schema_name": {""},
	}, &data)
	if err != nil {
		return m.Result{}, err
	}
	if data.Columns == nil || data.Rows.values == nil {
		return m.Result{}, errProtocol
	}
	result := m.Result{
		Columns: data.Columns, Rows: data.Rows.values,
		Duration: string(data.Duration), Delay: string(data.Delay), Masked: data.Masked, RuleHit: data.RuleHit,
	}
	for _, row := range result.Rows {
		if err := ctx.Err(); err != nil {
			return m.Result{}, err
		}
		if len(row) != len(data.Columns) {
			return m.Result{}, errProtocol
		}
	}
	return result, nil
}
