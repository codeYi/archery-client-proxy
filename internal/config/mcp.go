package config

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

type MCPScope struct {
	Instance    string   `json:"instance"`
	Database    string   `json:"database"`
	Environment string   `json:"environment"`
	Tables      []string `json:"tables"`
	Note        string   `json:"note"`
}

// MCPSettings 只保存用户的选择。启用状态、配对信任和策略令牌均留在登录会话内。
type MCPSettings struct {
	Scopes       []MCPScope `json:"scopes"`
	PairMinutes  int        `json:"pairMinutes"`
	IdleMinutes  int        `json:"idleMinutes"`
	MaxClients   int        `json:"maxClients"`
	MaxRows      int        `json:"maxRows"`
	AllowDetails bool       `json:"allowDetails"`
	Rules        string     `json:"rules"`
}

func DefaultMCP() MCPSettings {
	return MCPSettings{Scopes: []MCPScope{}, PairMinutes: 2, IdleMinutes: 60, MaxClients: 8, MaxRows: 100}
}

var productionName = regexp.MustCompile(`(?i)(^|[^a-z0-9])prod(uction)?([^a-z0-9]|$)|生产`)

func validMCPName(s string, n int) bool {
	return validName(s) && s != "*" && utf8.RuneCountInString(s) <= n && strings.TrimSpace(s) == s && !strings.ContainsAny(s, "\r\n")
}

func (s MCPSettings) Validate() error {
	if s.PairMinutes < 1 || s.PairMinutes > 10 || s.IdleMinutes < 5 || s.IdleMinutes > 240 ||
		s.MaxClients < 1 || s.MaxClients > 16 || s.MaxRows < 1 || s.MaxRows > 500 || utf8.RuneCountInString(s.Rules) > 4000 {
		return errors.New("请检查连接策略、行数或智能体规范长度")
	}
	env := map[string]string{}
	dbs := map[[2]string]bool{}
	total := 0
	for _, scope := range s.Scopes {
		key := [2]string{scope.Instance, scope.Database}
		if dbs[key] || !validMCPName(scope.Instance, 256) || !validMCPName(scope.Database, 256) || len(scope.Tables) == 0 || utf8.RuneCountInString(scope.Note) > 500 {
			return errors.New("请检查实例、库和说明，每个库至少选择一张表且不可重复添加")
		}
		dbs[key] = true
		switch scope.Environment {
		case "TEST", "DEV", "UAT", "PROD":
		default:
			return errors.New("请明确标注每个实例的环境")
		}
		if productionName.MatchString(scope.Instance) && scope.Environment != "PROD" {
			return errors.New("生产实例必须标为 PROD")
		}
		if old := env[scope.Instance]; old != "" && old != scope.Environment {
			return errors.New("同一实例的环境必须一致")
		}
		env[scope.Instance] = scope.Environment
		tables := map[string]bool{}
		for _, table := range scope.Tables {
			if !validMCPName(table, 64) || tables[table] {
				return errors.New("表名无效或重复")
			}
			tables[table] = true
			total++
		}
	}
	if len(s.Scopes) > 64 || total > 2000 {
		return errors.New("最多开放 64 个库、合计 2000 张表")
	}
	return nil
}

func (s *Store) mcpFile() string { return filepath.Join(s.dir, s.profile+".mcp.bin") }

func (s *Store) mcp() (MCPSettings, error) {
	v := DefaultMCP()
	p := &v
	if s.load(s.mcpFile(), s.profile+"\x00mcp", &p) != nil || p == nil || p.Validate() != nil {
		return MCPSettings{}, errStorage
	}
	return *p, nil
}

func (s *Store) LoadMCP() (MCPSettings, error) {
	storageMu.Lock()
	defer storageMu.Unlock()
	return s.mcp()
}

func (s *Store) SaveMCP(v MCPSettings) error {
	if err := v.Validate(); err != nil {
		return err
	}
	storageMu.Lock()
	defer storageMu.Unlock()
	if _, err := s.mcp(); err != nil {
		return err
	}
	return s.save(s.mcpFile(), s.profile+"\x00mcp", v)
}
