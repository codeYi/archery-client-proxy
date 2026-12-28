package export

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"time"
	"unicode"
	"unicode/utf8"
)

// ReadCSVWatermark 按字段读取可选引号携带的位。只解析开头的一个完整标记，
// 校验失败时不尝试移位寻找其他候选，避免把普通 CSV 内容误认为账号。
func ReadCSVWatermark(r io.Reader) (string, error) {
	if r == nil {
		return "", errors.New("未提供 CSV 数据")
	}
	source := &io.LimitedReader{R: r, N: 32 << 20}
	reader := csvMarkReader{buf: bufio.NewReader(source), source: source, skipFirst: true}
	if prefix, err := reader.buf.Peek(3); err != nil && err != io.EOF {
		return "", fmt.Errorf("读取 CSV 文件开头失败：%w", err)
	} else if string(prefix) == "\uFEFF" {
		_, _ = reader.buf.Discard(3)
	}
	// 4 字节校验头、1 字节账号长度、账号原文、4 字节 UTC 秒数。
	var packet [4 + 1 + 255 + 4]byte
	size := 5
	for i := 0; i < size; i++ {
		for bit := 0; bit < 8; bit++ {
			value, err := reader.nextBit()
			if err == io.EOF {
				if i == 0 && bit == 0 {
					return "", errors.New("CSV 中未找到水印")
				}
				bits := i*8 + bit
				if i < 5 {
					return "", fmt.Errorf("水印头不完整，仅读到 %d 个可用字段，无法确认是否带有水印", bits)
				}
				return "", fmt.Errorf("水印不完整，可用字段 %d 个，按当前引号排列需要 %d 个", bits, size*8)
			}
			if err != nil {
				return "", fmt.Errorf("读取 CSV 水印失败：%w", err)
			}
			if i == 0 && bit == 0 && value == 0 {
				return "", errors.New("CSV 中未找到水印")
			}
			packet[i] = packet[i]<<1 | value
		}
		if i == 4 {
			if packet[i] == 0 {
				return "", errors.New("CSV 水印账号长度无效")
			}
			size += int(packet[i]) + 4
		}
	}
	if binary.BigEndian.Uint32(packet[:4]) != crc32.ChecksumIEEE(packet[4:size])|0x80000000 {
		return "", errors.New("CSV 水印校验失败，文件可能没有水印或已被重新保存")
	}
	user := packet[5 : size-4]
	if !utf8.Valid(user) {
		return "", errors.New("CSV 水印账号不是有效的 UTF-8 文本")
	}
	if bytes.IndexFunc(user, unicode.IsControl) >= 0 {
		return "", errors.New("CSV 水印账号包含控制字符")
	}
	seconds := binary.BigEndian.Uint32(packet[size-4 : size])
	return string(user) + " " + time.Unix(int64(seconds), 0).UTC().Format(time.DateTime), nil
}

// 标准库的 CSV 解码会丢弃可选引号。这里按同样的逗号、双引号、换行规则
// 扫描字段，只保留头两个字符用于识别特殊空值，不缓存整行或字段。
type csvMarkReader struct {
	buf       *bufio.Reader
	source    *io.LimitedReader
	skipFirst bool
}

const csvMarkEnd rune = -1

func (r csvMarkReader) nextRune() (rune, error) {
	c, n, err := r.buf.ReadRune()
	if err == io.EOF {
		if r.source.N == 0 {
			return 0, errors.New("已达到 32 MiB 读取上限，未取得完整水印")
		}
		return csvMarkEnd, nil
	}
	if err != nil {
		return 0, err
	}
	if c == utf8.RuneError && n == 1 {
		return 0, errors.New("CSV 不是有效的 UTF-8 文本")
	}
	if c == '\r' {
		if next, err := r.buf.Peek(1); err != nil && err != io.EOF {
			return 0, err
		} else if len(next) == 1 && next[0] == '\n' {
			_, _ = r.buf.Discard(1)
			c = '\n'
		}
	}
	return c, nil
}

func (r *csvMarkReader) nextBit() (byte, error) {
	started := false
	for {
		c, err := r.nextRune()
		if err != nil {
			return 0, err
		}
		if c == csvMarkEnd {
			return 0, io.EOF
		}
		// 与标准 CSV 读取器一致，文件开头的空物理行不算逻辑记录。
		if !started && c == '\n' {
			continue
		}
		started = true
		quoted := c == '"'
		if quoted {
			c, err = r.nextRune()
		}
		var prefix [2]rune
		count, skip := 0, false
		for err == nil {
			if quoted {
				if c == csvMarkEnd {
					return 0, errors.New("CSV 中有未闭合的引号")
				}
				if c == '"' {
					c, err = r.nextRune()
					if err != nil || c == ',' || c == '\n' || c == csvMarkEnd {
						break
					}
					if c != '"' {
						return 0, errors.New("CSV 字段结束引号后的字符无效")
					}
				}
			} else if c == ',' || c == '\n' || c == csvMarkEnd {
				break
			} else if c == '"' {
				return 0, errors.New("CSV 字段内存在未转义的引号")
			}
			if count < len(prefix) {
				prefix[count] = c
			}
			count++
			if c == ',' || c == '"' || c == '\r' || c == '\n' {
				skip = true
			}
			c, err = r.nextRune()
		}
		if err != nil {
			return 0, err
		}
		// 无论是否包含表头，第一条完整记录都不参与编码。只有解析完字段后
		// 的换行才是记录边界，带引号内容中的换行并不结束首条记录。
		if r.skipFirst {
			r.skipFirst = c == ','
			continue
		}
		if skip || count == 0 || unicode.IsSpace(prefix[0]) ||
			count == 2 && prefix[0] == '\\' && (prefix[1] == 'N' || prefix[1] == '.') {
			continue
		}
		if quoted {
			return 1, nil
		}
		return 0, nil
	}
}
