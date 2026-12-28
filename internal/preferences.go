package desktop

import (
	"errors"
	"slices"
	"strings"

	m "archery-desktop/internal/model"
)

// 显示偏好只改变目录展示。nil 随实例显示全部，空列表明确隐藏全部。
func (a *App) DatabasePreferences(instance string) ([]string, error) {
	return call(a, func(c *connection) ([]string, error) {
		if strings.TrimSpace(instance) == "" {
			return nil, errors.New("请选择实例")
		}
		a.files.Lock()
		defer a.files.Unlock()
		if c.demo {
			return slices.Clone(c.databases[instance]), nil
		}
		return c.store.LoadDatabases(instance)
	})
}
func (a *App) SaveDatabasePreferences(instance string, names []string) error {
	_, e := call(a, func(c *connection) (bool, error) {
		if strings.TrimSpace(instance) == "" {
			return false, errors.New("请选择实例")
		}
		a.files.Lock()
		defer a.files.Unlock()
		if c.ctx.Err() != nil {
			return false, m.ErrExpired
		}
		if c.demo {
			if c.databases == nil {
				c.databases = make(map[string][]string)
			}
			c.databases[instance] = slices.Clone(names)
			return true, nil
		}
		return true, c.store.SaveDatabases(instance, names)
	})
	return e
}
