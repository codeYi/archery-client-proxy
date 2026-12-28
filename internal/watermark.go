package desktop

import (
	"strings"
	"unicode"
	"unicode/utf8"

	m "archery-desktop/internal/model"
)

// 显示名只用于水印，账号仍是会话、配置和权限核对的唯一依据。
func watermarkIdentity(user, display string) string {
	display = strings.TrimSpace(display)
	if display == "" || strings.EqualFold(user, display) || !utf8.ValidString(display) ||
		strings.IndexFunc(display, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return user
	}
	identity := display + " " + user
	for _, suffix := range []string{" " + user, "(" + user + ")", "（" + user + "）"} {
		if strings.HasSuffix(display, suffix) {
			identity = display
			break
		}
	}
	// CSV 的账号长度按 UTF-8 字节记录。超出上限时优先保留完整账号。
	if len(identity) > 255 {
		return user
	}
	return identity
}

// 在身份验证完成后、会话对工作台可用前读取本机设置。演示模式不会写入用户配置。
func loadWatermark(c *connection, info *m.Session) {
	c.watermarkUser = watermarkIdentity(c.user, info.DisplayName)
	info.WatermarkUser = c.watermarkUser
	c.watermark = true
	if !c.demo {
		enabled, err := c.store.Watermark(true)
		if err != nil {
			info.WatermarkError = "水印设置读取失败，已保持开启。请检查系统钥匙串和本机配置。"
		} else {
			c.watermark = enabled
		}
	}
	info.Watermark = c.watermark
}

// SetWatermark 只控制本地展示和后续导出。权限与脱敏始终由 Archery 校验。
func (a *App) SetWatermark(enabled bool) error {
	a.auth.Lock()
	defer a.auth.Unlock()
	c, err := a.session()
	if err != nil {
		return err
	}
	if !c.demo {
		if err := c.store.SaveWatermark(enabled); err != nil {
			return err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != c || c.ctx.Err() != nil {
		return m.ErrExpired
	}
	c.watermark = enabled
	return nil
}
