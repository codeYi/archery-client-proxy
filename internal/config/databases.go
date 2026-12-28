package config

import (
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func (s *Store) databasesFile() string {
	return filepath.Join(s.dir, s.profile+".databases.bin")
}

func (s *Store) databasesScope() string {
	return s.profile + "\x00databases"
}

func validName(name string) bool {
	return strings.TrimSpace(name) != "" && utf8.ValidString(name) && !strings.ContainsRune(name, '\x00')
}

func (s *Store) databases(instance string) (map[string][]string, error) {
	if !validName(instance) {
		return nil, errors.New("请选择有效的实例")
	}
	prefs := make(map[string][]string)
	if err := s.load(s.databasesFile(), s.databasesScope(), &prefs); err != nil || prefs == nil {
		return nil, errStorage
	}
	return prefs, nil
}

// LoadDatabases 返回指定实例的可见库名单。nil 表示显示全部，非 nil 空切片表示全部隐藏。
// 这只是对象树的显示设置，不能代替访问控制。
func (s *Store) LoadDatabases(instance string) ([]string, error) {
	storageMu.Lock()
	defer storageMu.Unlock()
	prefs, err := s.databases(instance)
	if err != nil {
		return nil, err
	}
	return prefs[instance], nil
}

// SaveDatabases 只修改一个实例。重置时删除对应键，空数组原样编码，保留全隐藏的选择。
func (s *Store) SaveDatabases(instance string, names []string) error {
	for _, name := range names {
		if !validName(name) {
			return errors.New("数据库名称无效")
		}
	}
	storageMu.Lock()
	defer storageMu.Unlock()
	prefs, err := s.databases(instance)
	if err != nil {
		return err
	}
	if names == nil {
		if _, exists := prefs[instance]; !exists {
			return nil
		}
		delete(prefs, instance)
	} else {
		prefs[instance] = names
	}
	return s.save(s.databasesFile(), s.databasesScope(), prefs)
}
