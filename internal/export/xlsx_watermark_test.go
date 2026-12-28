package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"image/png"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/xuri/excelize/v2"
	"golang.org/x/image/font/gofont/goregular"
)

// 同时核对工作表、关系及 PNG，避免图像已写入压缩包但流式工作表没有引用。
func readWatermark(t *testing.T, filename string) []byte {
	t.Helper()
	files, err := zip.OpenReader(filename)
	if err != nil {
		t.Fatal(err)
	}
	defer files.Close()
	read := func(name string) []byte {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var sheet struct {
		Picture *struct {
			ID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"picture"`
	}
	if err = xml.Unmarshal(read("xl/worksheets/sheet1.xml"), &sheet); err != nil {
		t.Fatal(err)
	}
	if sheet.Picture == nil {
		for _, file := range files.File {
			if path.Dir(file.Name) == "xl/media" {
				t.Fatal("存在没有引用的图片")
			}
		}
		return nil
	}
	var rels struct {
		Items []struct {
			ID     string `xml:"Id,attr"`
			Type   string `xml:"Type,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err = xml.Unmarshal(read("xl/worksheets/_rels/sheet1.xml.rels"), &rels); err != nil {
		t.Fatal(err)
	}
	for _, item := range rels.Items {
		if item.ID == sheet.Picture.ID && item.ID != "" && item.Type == excelize.SourceRelationshipImage {
			return read(path.Join("xl/worksheets", item.Target))
		}
	}
	t.Fatal("工作表背景图片引用无效")
	return nil
}

func TestXLSXWatermark(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "导出.xlsx")
	columns := []string{"编号", "忽略", "字段"}
	rows := [][]*string{{ptr("00000000123456789012345"), ptr("a"), nil}, {ptr("2"), ptr("b"), ptr("=2+2")}}
	plan := Plan{ColumnIDs: []int{2, 0}, RowIDs: []int{1, 0}, PartSize: 1, Watermark: "alice 2026-12-26 17:39:15"}
	folder, err := WritePlan(t.Context(), dest, "xlsx", columns, rows, plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	var first []byte
	for i, filename := range []string{"导出_001.xlsx", "导出_002.xlsx"} {
		batch := filepath.Join(folder, filename)
		picture := readWatermark(t, batch)
		if len(picture) == 0 || i > 0 && !bytes.Equal(first, picture) {
			t.Fatal("分件水印应一致且非空")
		}
		first = picture
		want := [][]string{{"字段", "编号"}, {"=2+2", "2"}}
		if i == 1 {
			want[1] = []string{"\\N", "00000000123456789012345"}
		}
		if got := readOutput(t, batch, "xlsx"); !reflect.DeepEqual(got, want) {
			t.Fatalf("分件数据变更 %q", got)
		}
	}
	plan.Watermark = ""
	plan.PartSize = 0
	if _, err = WritePlan(t.Context(), dest, "xlsx", columns, rows, plan, nil); err != nil {
		t.Fatal(err)
	}
	if got := readWatermark(t, dest); got != nil {
		t.Fatal("关闭水印时不应嵌入图片")
	}
}

func TestWatermarkChinese(t *testing.T) {
	found := false
	for _, file := range watermarkFonts() {
		if _, err := os.Stat(file); err == nil {
			found = true
			break
		}
	}
	if !found {
		t.Skip("本机未安装可用中文字体")
	}
	picture, err := watermarkPNG("张三 2026-12-26 17:39:15")
	if err != nil {
		t.Fatal(err)
	}
	other, err := watermarkPNG("李四 2026-12-26 17:39:15")
	if err != nil || bytes.Equal(picture, other) {
		t.Fatal("不同中文账号的水印应不同", err)
	}
	tile, err := png.Decode(bytes.NewReader(picture))
	if err != nil {
		t.Fatal(err)
	}
	if b := tile.Bounds(); b.Dx() != 350 || b.Dy() != 210 {
		t.Fatal("平铺尺寸错误", b)
	}
	// 逆向旋转后文字应在两行的中心附近，且大部分背景保持透明。
	sin, cos := math.Sincos(20 * math.Pi / 180)
	var top, bottom, outside int
	for y := 0; y < 210; y++ {
		for x := 0; x < 350; x++ {
			r, g, b, a := tile.At(x, y).RGBA()
			if a == 0 {
				continue
			}
			if r != g || g != b || a > 64*257 {
				t.Fatal("水印应为半透明灰色")
			}
			d := float64(x-175)*sin + float64(y-105)*cos
			switch {
			case math.Abs(d+13.5) < 12:
				top++
			case math.Abs(d-13.5) < 12:
				bottom++
			default:
				outside++
			}
		}
	}
	if top < 300 || bottom < 100 || outside > 100 {
		t.Fatalf("水印文字位置异常 %d, %d, %d", top, bottom, outside)
	}
}

func TestWatermarkFontFallback(t *testing.T) {
	if data, err := renderWatermark(bytes.NewReader(goregular.TTF), "alice 2026-12-26 17:39:15"); err != nil || len(data) == 0 {
		t.Fatal(err)
	}
	if _, err := renderWatermark(bytes.NewReader(goregular.TTF), "张三"); err == nil {
		t.Fatal("不能把缺字方框当作有效水印")
	}
}
