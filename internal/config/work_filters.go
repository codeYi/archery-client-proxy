package config

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxWorkPresets     = 50
	maxPresetIDRunes   = 64
	maxPresetNameRunes = 40
	maxPresetUsers     = 200
	maxPresetUserRunes = 80
)

type WorkFilterPreset struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Users []string `json:"users"`
}

type WorkTabFilters struct {
	ActiveID string             `json:"activeId"`
	Presets  []WorkFilterPreset `json:"presets"`
}

func validWorkFilterKind(kind string) bool {
	return kind == "sql" || kind == "access" || kind == "changes"
}

// WorkFilterScope 只映射本地筛选配置，远端查询和审核仍使用各自的工单类型。
func WorkFilterScope(kind string) string {
	if kind == "access" {
		return "sql"
	}
	return kind
}

func (s *Store) workFiltersFile() string {
	return filepath.Join(s.dir, s.profile+".workfilters.bin")
}

func (s *Store) workFiltersScope() string {
	return s.profile + "\x00workfilters"
}

// NormalizeWorkTabFilters 校验并规整一组自定义筛选配置。
func NormalizeWorkTabFilters(kind string, tab WorkTabFilters) (WorkTabFilters, error) {
	if !validWorkFilterKind(kind) {
		return WorkTabFilters{}, errors.New("不支持的工单标签页")
	}
	limit := maxWorkPresets
	if kind != "changes" {
		limit *= 2 // 兼容旧版两类待审各有 50 个条件的情况。
	}
	if len(tab.Presets) > limit {
		return WorkTabFilters{}, fmt.Errorf("最多保存 %d 个自定义筛选条件", limit)
	}
	out := WorkTabFilters{
		ActiveID: strings.TrimSpace(tab.ActiveID),
		Presets:  make([]WorkFilterPreset, 0, len(tab.Presets)),
	}
	seenIDs := make(map[string]struct{}, len(tab.Presets))
	seenNames := make(map[string]struct{}, len(tab.Presets))
	activeValid := out.ActiveID == ""

	for _, p := range tab.Presets {
		id := strings.TrimSpace(p.ID)
		if !validName(id) || utf8.RuneCountInString(id) > maxPresetIDRunes {
			return WorkTabFilters{}, errors.New("筛选条件标识无效")
		}
		if _, dup := seenIDs[id]; dup {
			return WorkTabFilters{}, errors.New("筛选条件标识重复")
		}
		seenIDs[id] = struct{}{}

		name := strings.TrimSpace(p.Name)
		if !validName(name) || utf8.RuneCountInString(name) > maxPresetNameRunes {
			return WorkTabFilters{}, errors.New("请填写 1 至 40 字的条件名称")
		}
		nameKey := strings.ToLower(name)
		if _, dup := seenNames[nameKey]; dup {
			return WorkTabFilters{}, errors.New("已存在同名筛选条件")
		}
		seenNames[nameKey] = struct{}{}

		users := make([]string, 0, len(p.Users))
		for _, raw := range p.Users {
			u := strings.TrimSpace(raw)
			if u == "" {
				continue
			}
			if !validName(u) || utf8.RuneCountInString(u) > maxPresetUserRunes {
				return WorkTabFilters{}, errors.New("所选用户名称无效")
			}
			if !slices.ContainsFunc(users, func(existing string) bool {
				return strings.EqualFold(existing, u)
			}) {
				users = append(users, u)
			}
		}
		if len(users) == 0 || len(users) > maxPresetUsers {
			return WorkTabFilters{}, errors.New("请为自定义条件选择至少 1 位用户（最多 200 位）")
		}
		if id == out.ActiveID {
			activeValid = true
		}
		out.Presets = append(out.Presets, WorkFilterPreset{
			ID:    id,
			Name:  name,
			Users: users,
		})
	}
	if !activeValid {
		return WorkTabFilters{}, errors.New("选中的筛选条件不存在")
	}
	return out, nil
}

func CloneWorkTabFilters(tab WorkTabFilters) WorkTabFilters {
	out := WorkTabFilters{
		ActiveID: tab.ActiveID,
		Presets:  make([]WorkFilterPreset, len(tab.Presets)),
	}
	for i, p := range tab.Presets {
		out.Presets[i] = WorkFilterPreset{
			ID:    p.ID,
			Name:  p.Name,
			Users: slices.Clone(p.Users),
		}
	}
	return out
}

func (s *Store) workFilters() (map[string]WorkTabFilters, error) {
	prefs := make(map[string]WorkTabFilters)
	if err := s.load(s.workFiltersFile(), s.workFiltersScope(), &prefs); err != nil || prefs == nil {
		return nil, errStorage
	}
	return prefs, nil
}

// 两个旧列表按 SQL、权限的顺序合并。仅同名且人员相同的条件去重，避免扩大筛选范围。
func mergeReviewFilters(sql, access WorkTabFilters) WorkTabFilters {
	if len(sql.Presets) == 0 {
		return access
	}
	if len(access.Presets) == 0 {
		return sql
	}
	merged := CloneWorkTabFilters(sql)
	// 先预留两边的原名和标识，自动改名不能占用尚未处理的权限条件。
	names := make(map[string]bool)
	ids := make(map[string]bool)
	for _, tab := range []WorkTabFilters{sql, access} {
		for _, p := range tab.Presets {
			names[strings.ToLower(p.Name)] = true
			ids[p.ID] = true
		}
	}
	for _, p := range access.Presets {
		selected := merged.ActiveID == "" && access.ActiveID == p.ID
		conflict := slices.IndexFunc(sql.Presets, func(q WorkFilterPreset) bool {
			return strings.EqualFold(q.Name, p.Name)
		})
		if conflict >= 0 {
			existing := sql.Presets[conflict]
			if sameApplicants(existing.Users, p.Users) {
				if selected {
					merged.ActiveID = existing.ID
				}
				continue
			}
			p.Name = availableAccessName(p.Name, names)
			names[strings.ToLower(p.Name)] = true
		}
		if slices.ContainsFunc(sql.Presets, func(q WorkFilterPreset) bool { return q.ID == p.ID }) {
			for n := 1; ids[p.ID]; n++ {
				p.ID = fmt.Sprintf("access-%d", n)
			}
			ids[p.ID] = true
		}
		merged.Presets = append(merged.Presets, p)
		if selected {
			merged.ActiveID = p.ID
		}
	}
	return merged
}

func availableAccessName(name string, reserved map[string]bool) string {
	base := []rune(name)
	for n := 1; ; n++ {
		suffix := "（权限）"
		if n > 1 {
			suffix = fmt.Sprintf("（权限%d）", n)
		}
		limit := maxPresetNameRunes - utf8.RuneCountInString(suffix)
		candidate := string(base[:min(len(base), limit)]) + suffix
		if !reserved[strings.ToLower(candidate)] {
			return candidate
		}
	}
}

func sameApplicants(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for _, name := range a {
		if !slices.ContainsFunc(b, func(u string) bool { return strings.EqualFold(u, name) }) {
			return false
		}
	}
	return true
}

// WorkFilterTabs 保留三个标签的接口，演示和真实账号使用相同的映射。
func WorkFilterTabs(prefs map[string]WorkTabFilters) map[string]WorkTabFilters {
	pending := mergeReviewFilters(prefs["sql"], prefs["access"])
	return map[string]WorkTabFilters{
		"sql":     CloneWorkTabFilters(pending),
		"access":  CloneWorkTabFilters(pending),
		"changes": CloneWorkTabFilters(prefs["changes"]),
	}
}

func (s *Store) LoadWorkFilters() (map[string]WorkTabFilters, error) {
	storageMu.Lock()
	defer storageMu.Unlock()
	prefs, err := s.workFilters()
	if err != nil {
		return nil, err
	}
	return WorkFilterTabs(prefs), nil
}

// SaveWorkFilters 首次保存待审条件时用同一次加密写入替换旧的两份配置。
func (s *Store) SaveWorkFilters(kind string, tab WorkTabFilters) error {
	normalized, err := NormalizeWorkTabFilters(kind, tab)
	if err != nil {
		return err
	}
	storageMu.Lock()
	defer storageMu.Unlock()
	prefs, err := s.workFilters()
	if err != nil {
		return err
	}
	kind = WorkFilterScope(kind)
	_, exists := prefs[kind]
	if kind == "sql" {
		_, legacy := prefs["access"]
		exists = exists || legacy
		delete(prefs, "access")
	}
	if len(normalized.Presets) == 0 {
		if !exists {
			return nil
		}
		delete(prefs, kind)
	} else {
		prefs[kind] = normalized
	}
	return s.save(s.workFiltersFile(), s.workFiltersScope(), prefs)
}
