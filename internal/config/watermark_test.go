package config

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"testing"

	"github.com/zalando/go-keyring"
)

func checkWatermark(t *testing.T, s *Store, fallback, want bool) {
	t.Helper()
	if got, err := s.Watermark(fallback); err != nil || got != want {
		t.Fatalf("默认值 %t，读到 %t，期望 %t，错误 %v", fallback, got, want, err)
	}
}

func TestWatermarkRoundTrip(t *testing.T) {
	s := preferenceStore(t)
	checkWatermark(t, s, false, false)
	checkWatermark(t, s, true, true)
	if _, err := os.Stat(s.watermarkFile()); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("读取默认值不应创建文件")
	}
	reopened := New("https://test.invalid", "user")
	reopened.dir = s.dir
	for _, enabled := range []bool{false, true, false} {
		if err := s.SaveWatermark(enabled); err != nil {
			t.Fatal(err)
		}
		checkWatermark(t, reopened, !enabled, enabled)
		codec, err := s.codec(false)
		if err != nil {
			t.Fatal(err)
		}
		data := readLocal(t, s.watermarkFile())
		got, err := codec.Open(nil, nil, data, []byte(s.watermarkScope()))
		if err != nil || string(got) != strconv.FormatBool(enabled) {
			t.Fatal("密文只应包含水印开关值")
		}
	}
}

func TestWatermarkIsolation(t *testing.T) {
	s := preferenceStore(t)
	if err := s.Save([]Favorite{{Alias: "示例", SQL: "SELECT 1"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDatabases("a", []string{"db"}); err != nil {
		t.Fatal(err)
	}
	favorites, databases := readLocal(t, s.file()), readLocal(t, s.databasesFile())
	if err := s.SaveWatermark(true); err != nil {
		t.Fatal(err)
	}
	for _, other := range []*Store{New("https://test.invalid", "other"), New("https://other.invalid", "user")} {
		other.dir = s.dir
		checkWatermark(t, other, false, false)
		if err := other.SaveWatermark(false); err != nil {
			t.Fatal(err)
		}
		checkWatermark(t, other, true, false)
	}
	checkWatermark(t, s, false, true)
	if !bytes.Equal(favorites, readLocal(t, s.file())) || !bytes.Equal(databases, readLocal(t, s.databasesFile())) {
		t.Fatal("水印偏好改写了原有配置")
	}
}

func TestWatermarkPreservesInvalidFile(t *testing.T) {
	for _, mode := range []string{"损坏密文", "意外空值", "错误类型", "错误用途", "密钥丢失"} {
		t.Run(mode, func(t *testing.T) {
			s := preferenceStore(t)
			path, scope := s.watermarkFile(), s.watermarkScope()
			if err := s.SaveWatermark(false); err != nil {
				t.Fatal(err)
			}
			var err error
			switch mode {
			case "损坏密文":
				err = os.WriteFile(path, []byte("bad"), 0600)
			case "意外空值":
				err = s.save(path, scope, nil)
			case "错误类型":
				err = s.save(path, scope, "true")
			case "错误用途":
				err = s.save(path, s.databasesScope(), false)
			case "密钥丢失":
				err = keyring.Delete(service, s.profile)
			}
			if err != nil {
				t.Fatal(err)
			}
			before := readLocal(t, path)
			if got, err := s.Watermark(true); !errors.Is(err, errStorage) || !got {
				t.Fatalf("应报告配置错误并返回默认值，得到 %t，%v", got, err)
			}
			if !errors.Is(s.SaveWatermark(true), errStorage) || !bytes.Equal(before, readLocal(t, path)) {
				t.Fatal("不可覆盖异常文件")
			}
			if mode == "密钥丢失" {
				if !errors.Is(s.Save(nil), errStorage) || !errors.Is(s.SaveDatabases("a", []string{"db"}), errStorage) {
					t.Fatal("已有水印配置时，不应为其他文件创建新密钥")
				}
				if _, err := keyring.Get(service, s.profile); !errors.Is(err, keyring.ErrNotFound) {
					t.Fatal("不应重建密钥")
				}
			}
		})
	}
}
