package export

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/crc32"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// 独立的已知字节串与 CSV 片段，不使用项目的水印写入代码。
const chineseMarkHex = "c17772c306e5bca0e4b8896b2ffbc3"

func csvMarkFixture(t *testing.T, frame, prefix, newline string) string {
	t.Helper()
	packet, err := hex.DecodeString(frame)
	if err != nil {
		t.Fatal(err)
	}
	var csv strings.Builder
	for i, b := range packet {
		if i > 0 {
			csv.WriteString(newline)
		}
		csv.WriteString(prefix)
		for bit := 7; bit >= 0; bit-- {
			if bit != 7 {
				csv.WriteByte(',')
			}
			value := []string{"编号", "0", `\Nx`, `\.1`, "a b", "尾空格 ", "名字", "x"}[bit]
			if b&(1<<bit) != 0 {
				value = `"` + value + `"`
			}
			csv.WriteString(value)
		}
	}
	return csv.String()
}

func TestReadCSVMarkFields(t *testing.T) {
	skip := `,"",\N,"\N",\.,"\.","引号""转义","带,逗号"," 空白",`
	// 没有末尾换行。前置逗号、换行、双引号、特殊值和 Unicode 首空白均不参与取位。
	skip += "\"跨\r\n行\n文本\",\"回\r车\",\u3000中文,\"\u00a0空格\","
	for _, tc := range []struct{ name, data, want string }{
		{"首条是数据", "1001,张三,10\n" + csvMarkFixture(t, chineseMarkHex, "", "\n"), "张三 2026-12-26 17:39:15"},
		{"带 BOM 与跨行字段", "\uFEFF\"首列\r\n带换行\",编号,金额,\r\n" + csvMarkFixture(t, chineseMarkHex, skip, "\r\n\r\n"), "张三 2026-12-26 17:39:15"},
		{"校验头最高位强制为一", "\n表头\r\n" + csvMarkFixture(t, "962ca38b016400000000", "", "\r\n"), "d 1970-01-01 00:00:00"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadCSVWatermark(iotest.OneByteReader(strings.NewReader(tc.data)))
			if err != nil || got != tc.want {
				t.Fatalf("期望 %q，得到 %q，错误 %v", tc.want, got, err)
			}
		})
	}
}

func TestReadCSVMarkMaximumAndEarlyStop(t *testing.T) {
	name := strings.Repeat("张", 85)
	payload := append([]byte{255}, []byte(name)...)
	payload = append(payload, 0xff, 0xff, 0xff, 0xff)
	packet := binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(payload)|0x80000000)
	packet = append(packet, payload...)
	data := "表头\n" + csvMarkFixture(t, hex.EncodeToString(packet), "", "\n") + ","
	r := io.MultiReader(iotest.OneByteReader(strings.NewReader(data)), iotest.ErrReader(io.ErrUnexpectedEOF))
	got, err := ReadCSVWatermark(r)
	if err != nil || got != name+" 2106-02-07 06:28:15" {
		t.Fatalf("最大账号或时间解析错误 %q %v", got, err)
	}
}

func TestReadCSVMarkInvalidInput(t *testing.T) {
	for _, tc := range []struct{ name, data string }{
		{"空文件", ""},
		{"普通 CSV", "名称,序号\n甲,1\n"},
		{"仅特殊字段", `"",\N,"a,b"`},
		{"不向后搜索", "x," + csvMarkFixture(t, chineseMarkHex, "", "\n")},
		{"未闭合引号", `"未闭合`},
		{"裸引号", `a"x`},
		{"结束引号后有字符", `"a"x`},
		{"内容编码错误", "\xff"},
		{"仅前几位", `"x","y",z`},
		{"长度为零", csvMarkFixture(t, "8000000000", "", "\n")},
		{"缺失最后一个字节", csvMarkFixture(t, chineseMarkHex[:len(chineseMarkHex)-2], "", "\n")},
		{"最高位为零", csvMarkFixture(t, "162ca38b016400000000", "", "\n")},
		{"校验不符", csvMarkFixture(t, "962ca38a016400000000", "", "\n")},
		{"账号编码错误", csvMarkFixture(t, "b0fab58a01ff00000000", "", "\n")},
		{"账号含换行", csvMarkFixture(t, "b02e6aa7010a00000000", "", "\n")},
		{"账号含空字符", csvMarkFixture(t, "fa9e7206010000000000", "", "\n")},
		{"账号含删除字符", csvMarkFixture(t, "811c0518017f00000000", "", "\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ReadCSVWatermark(strings.NewReader("表头\n" + tc.data))
			if got != "" || err == nil || err.Error() == "" {
				t.Fatalf("未拒绝无效水印 %q %v", got, err)
			}
		})
	}
	if got, err := ReadCSVWatermark(iotest.ErrReader(io.ErrUnexpectedEOF)); got != "" || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(got, err)
	}
}

type blankMarkInput int64

func (r *blankMarkInput) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	*r += blankMarkInput(len(p))
	return len(p), nil
}

func TestReadCSVMarkByteLimit(t *testing.T) {
	var count blankMarkInput
	got, err := ReadCSVWatermark(&count)
	if got != "" || err == nil || !strings.Contains(err.Error(), "上限") || count != 32<<20 {
		t.Fatal(got, err, count)
	}
}
