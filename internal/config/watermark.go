package config

import "path/filepath"

func (s *Store) watermarkFile() string {
	return filepath.Join(s.dir, s.profile+".watermark.bin")
}

func (s *Store) watermarkScope() string {
	return s.profile + "\x00watermark"
}

// 调用方持有 storageMu。文件不存在时保留默认值，显式的 JSON null 视为损坏。
func (s *Store) watermark(fallback bool) (bool, error) {
	value := &fallback
	if err := s.load(s.watermarkFile(), s.watermarkScope(), &value); err != nil || value == nil {
		return fallback, errStorage
	}
	return *value, nil
}

// Watermark 读取当前站点和账号的水印偏好，未设置时沿用调用方的默认值。
func (s *Store) Watermark(fallback bool) (bool, error) {
	storageMu.Lock()
	defer storageMu.Unlock()
	return s.watermark(fallback)
}

// SaveWatermark 只保存开关值。先核验旧文件，读取失败时保留原文件。
func (s *Store) SaveWatermark(enabled bool) error {
	storageMu.Lock()
	defer storageMu.Unlock()
	if _, err := s.watermark(false); err != nil {
		return err
	}
	return s.save(s.watermarkFile(), s.watermarkScope(), enabled)
}
