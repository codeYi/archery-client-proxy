package export

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CSVWatermarkReport 仅在文件发布成功后显示。每份分件都独立记录同一个水印。
type CSVWatermarkReport struct {
	Files, Full, Metadata, Partial, Empty int
}

func (r *CSVWatermarkReport) Note() string {
	if r == nil || r.Files == 0 {
		return ""
	}
	if r.Empty > 0 || r.Partial > 0 {
		return fmt.Sprintf("共 %d 份，其中 %d 份仅写入部分标记，%d 份无法写入。需要完整水印时请使用本机 NTFS 目录或 XLSX。", r.Files, r.Partial, r.Empty)
	}
	if r.Full < r.Files {
		return fmt.Sprintf("%d 份文件的完整水印依赖 Windows 文件附加信息，上传或转发可能丢失。", r.Files-r.Full)
	}
	return "CSV 已写入隐形水印，重新另存可能丢失。"
}

type csvMark struct {
	packet []byte
	bit    int
}

func (p Plan) newCSVMark() (*csvMark, error) {
	if p.Watermark == "" {
		return nil, nil
	}
	account, clock, valid := parseCSVStamp(p.Watermark)
	if !valid {
		return nil, errors.New("水印账号或时间格式无效")
	}
	pos := len(account)
	// 校验值、账号长度、账号和本地时刻。首位始终为 1，短文件也能带有标记。
	packet := make([]byte, 5+pos+4)
	packet[4] = byte(pos)
	copy(packet[5:], account)
	binary.BigEndian.PutUint32(packet[5+pos:], uint32(clock.Unix()))
	binary.BigEndian.PutUint32(packet, crc32.ChecksumIEEE(packet[4:])|0x80000000)
	return &csvMark{packet: packet}, nil
}

func (p Plan) finishCSV(dst io.Writer, m *csvMark) {
	if m == nil {
		return
	}
	metadata := saveCSVMetadata(dst, p.Watermark)
	if r := p.CSVReport; r != nil {
		r.Files++
		if metadata {
			r.Metadata++
		}
		if m.bit == 8*len(m.packet) {
			r.Full++
		} else if !metadata {
			if m.bit == 0 {
				r.Empty++
			} else {
				r.Partial++
			}
		}
	}
}

// 仅在内容简单且加引号与不加引号等价的字段中依次写入位。
// 需要转义的字段、NULL、空字符串保持原编码规则，不插入零宽字符或额外列。
func (m *csvMark) row(w *bufio.Writer, row []string, embed bool) error {
	for j, s := range row {
		if j > 0 {
			w.WriteByte(',')
		}
		first, _ := utf8.DecodeRuneInString(s)
		quote := s == "\\." || strings.ContainsAny(s, ",\"\r\n") || unicode.IsSpace(first) || len(row) == 1 && s == ""
		if embed && !quote && s != "" && s != "\\N" && m.bit < len(m.packet)*8 {
			quote = m.packet[m.bit/8]&(0x80>>uint(m.bit%8)) != 0
			m.bit++
		}
		if quote {
			w.WriteByte('"')
			w.WriteString(strings.ReplaceAll(s, "\"", "\"\""))
			w.WriteByte('"')
		} else {
			w.WriteString(s)
		}
	}
	return w.WriteByte('\n')
}
