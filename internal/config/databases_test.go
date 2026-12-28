package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/zalando/go-keyring"
)

func preferenceStore(t *testing.T) *Store {
	t.Helper()
	keyring.MockInit()
	s := New("https://test.invalid", "user")
	s.dir = t.TempDir()
	return s
}

func checkSelection(t *testing.T, s *Store, instance string, want []string) {
	t.Helper()
	got, err := s.LoadDatabases(instance)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("实例 %q 得到 %#v，期望 %#v，错误 %v", instance, got, want, err)
	}
}

func readLocal(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDatabaseSelectionRoundTrip(t *testing.T) {
	s := preferenceStore(t)
	checkSelection(t, s, "a", nil)
	if err := s.SaveDatabases("a", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.databasesFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("默认显示时无需创建文件")
	}
	names := []string{"订单", "prod", "PROD"}
	if err := s.SaveDatabases("a", names); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDatabases("b", []string{}); err != nil {
		t.Fatal(err)
	}
	reopened := New("https://test.invalid", "user")
	reopened.dir = s.dir
	checkSelection(t, reopened, "a", names)
	checkSelection(t, reopened, "b", []string{})
	checkSelection(t, reopened, "c", nil)
	if err := reopened.SaveDatabases("a", nil); err != nil {
		t.Fatal(err)
	}
	checkSelection(t, s, "a", nil)
	checkSelection(t, s, "b", []string{})
	if err := s.SaveDatabases("b", nil); err != nil {
		t.Fatal(err)
	}
	checkSelection(t, reopened, "b", nil)
}

func TestDatabaseSelectionIsolation(t *testing.T) {
	s := preferenceStore(t)
	const instance = "private-instance"
	names := []string{"private-database"}
	if err := s.SaveDatabases(instance, names); err != nil {
		t.Fatal(err)
	}
	encrypted := readLocal(t, s.databasesFile())
	if bytes.Contains(encrypted, []byte(instance)) || bytes.Contains(encrypted, []byte(names[0])) {
		t.Fatal("本地文件泄漏实例或库名称")
	}
	for _, other := range []*Store{New("https://test.invalid", "other"), New("https://other.invalid", "user")} {
		other.dir = s.dir
		checkSelection(t, other, instance, nil)
		if err := other.SaveDatabases(instance, []string{}); err != nil {
			t.Fatal(err)
		}
		checkSelection(t, other, instance, []string{})
	}
	checkSelection(t, s, instance, names)
}

func TestDatabasePreferencesPreserveFavorites(t *testing.T) {
	s := preferenceStore(t)
	fav := []Favorite{{Alias: "别名", SQL: "SELECT 1"}}
	if err := s.Save(fav); err != nil {
		t.Fatal(err)
	}
	before := readLocal(t, s.file())
	if err := s.SaveDatabases("a", []string{"sales"}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, readLocal(t, s.file())) {
		t.Fatal("收藏文件被改写")
	}
	prefs := readLocal(t, s.databasesFile())
	// 旧版收藏认证数据为 profile，不能用于打开数据库显示偏好。
	codec, err := s.codec(false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = codec.Open(nil, nil, before, []byte(s.profile)); err != nil {
		t.Fatal("收藏格式不兼容", err)
	}
	if _, err = codec.Open(nil, nil, prefs, []byte(s.profile)); err == nil {
		t.Fatal("应隔离两种文件的认证数据")
	}
	prefs[0] ^= 1
	if err := os.WriteFile(s.databasesFile(), prefs, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadDatabases("a"); err == nil {
		t.Fatal("不能加载损坏的文件")
	}
	for _, names := range [][]string{nil, {}, {"x"}} {
		if s.SaveDatabases("b", names) == nil {
			t.Fatal("不可覆盖损坏的文件")
		}
	}
	if !bytes.Equal(prefs, readLocal(t, s.databasesFile())) {
		t.Fatal("损坏文件未保留")
	}
	if got, err := s.Load(); err != nil || !reflect.DeepEqual(got, fav) {
		t.Fatalf("损坏偏好不应影响收藏，%v", err)
	}
	if err := s.Save(nil); err != nil {
		t.Fatal(err)
	}
}

func TestMissingKeyDoesNotReplaceExistingKey(t *testing.T) {
	s := preferenceStore(t)
	if err := s.Save([]Favorite{{Alias: "收藏"}}); err != nil {
		t.Fatal(err)
	}
	if err := keyring.Delete(service, s.profile); err != nil {
		t.Fatal(err)
	}
	if s.SaveDatabases("a", []string{"db"}) == nil {
		t.Fatal("不可为已有收藏创建新密钥")
	}
	if _, err := keyring.Get(service, s.profile); !errors.Is(err, keyring.ErrNotFound) {
		t.Fatal("不应重建密钥")
	}
}

func TestDatabaseSelectionInvalidNames(t *testing.T) {
	s := preferenceStore(t)
	for _, name := range []string{"", "  ", "bad\x00name", "\xff"} {
		if _, err := s.LoadDatabases(name); err == nil {
			t.Fatal("不能读取无效实例")
		}
		if s.SaveDatabases(name, []string{"db"}) == nil || s.SaveDatabases("a", []string{name}) == nil {
			t.Fatal("不可保存无效实例或库名称")
		}
	}
	checkSelection(t, s, "a", nil)
}

func TestConcurrentDatabaseSelections(t *testing.T) {
	s := preferenceStore(t)
	const n = 8
	errs := make(chan error, n)
	for i := range n {
		go func() {
			other := *s
			errs <- other.SaveDatabases(fmt.Sprint(i), []string{fmt.Sprint(i)})
		}()
	}
	for range n {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	for i := range n {
		checkSelection(t, s, fmt.Sprint(i), []string{fmt.Sprint(i)})
	}
}
