// Package config 只持久化主动收藏的 SQL、数据库显示偏好、审批筛选偏好、MCP 设置和水印开关。密码、会话和查询结果均不写入配置。
package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/zalando/go-keyring"
)

const (
	service     = "Archery Desktop"
	maxFileSize = 8 << 20
)

var (
	errStorage = errors.New("无法使用系统钥匙串或读取本地配置，已保留原文件")
	// 同一配置可能被不同 Store 打开。串行化首次创建密钥和读改写，避免实例互相覆盖。
	storageMu sync.Mutex
)

type Store struct{ dir, profile string }

func New(server, user string) *Store {
	base, err := os.UserConfigDir()
	if err != nil {
		return &Store{}
	}
	return &Store{dir: filepath.Join(base, "ArcheryDesktop", "favorites"), profile: fmt.Sprintf("%x", sha256.Sum256([]byte(server+"\x00"+user)))}
}

func (s *Store) file() string { return filepath.Join(s.dir, s.profile+".bin") }

func (s *Store) codec(create bool) (cipher.AEAD, error) {
	secret, err := keyring.Get(service, s.profile)
	if errors.Is(err, keyring.ErrNotFound) && create {
		// 仅允许全新配置创建密钥。缺少已有文件的密钥时，不可因创建另一文件替换它。
		for _, path := range []string{s.file(), s.databasesFile(), s.watermarkFile(), s.workFiltersFile(), s.mcpFile()} {
			if _, e := os.Stat(path); !errors.Is(e, os.ErrNotExist) {
				return nil, errStorage
			}
		}
		key := make([]byte, 32)
		if _, err = rand.Read(key); err != nil {
			return nil, errStorage
		}
		secret = base64.StdEncoding.EncodeToString(key)
		err = keyring.Set(service, s.profile, secret)
	}
	if err != nil {
		return nil, errStorage
	}
	raw, err := base64.StdEncoding.DecodeString(secret)
	if err != nil || len(raw) != 32 {
		return nil, errStorage
	}
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, errStorage
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// load 在文件不存在时保留调用方给出的默认值。不同用途的密文必须使用不同的认证数据。
func (s *Store) load(path, scope string, out any) error {
	if s.dir == "" || s.profile == "" {
		return errStorage
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errStorage
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxFileSize {
		return errStorage
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil || len(data) > maxFileSize {
		return errStorage
	}
	codec, err := s.codec(false)
	if err != nil {
		return errStorage
	}
	raw, err := codec.Open(nil, nil, data, []byte(scope))
	if err != nil || json.Unmarshal(raw, out) != nil {
		return errStorage
	}
	return nil
}

// save 仅在 load 验证原文件后调用。先在同目录写入密文，落盘成功再替换。
func (s *Store) save(path, scope string, items any) error {
	data, err := json.Marshal(items)
	if err != nil || len(data) > maxFileSize-128 {
		return errors.New("本地配置超过容量，请减少保存的内容")
	}
	if os.MkdirAll(s.dir, 0700) != nil {
		return errStorage
	}
	codec, err := s.codec(true)
	if err != nil {
		return errStorage
	}
	f, err := os.CreateTemp(s.dir, ".saving-*")
	if err != nil {
		return errStorage
	}
	defer os.Remove(f.Name())
	_, err = f.Write(codec.Seal(nil, nil, data, []byte(scope)))
	if err == nil {
		err = f.Sync()
	}
	cerr := f.Close()
	if err != nil || cerr != nil || os.Rename(f.Name(), path) != nil {
		return errStorage
	}
	return nil
}
