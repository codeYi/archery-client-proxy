package export

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/math/fixed"
)

func watermarkFonts() []string {
	switch runtime.GOOS {
	case "windows":
		root := os.Getenv("SystemRoot")
		if !filepath.IsAbs(root) {
			root = `C:\Windows`
		}
		return []string{
			filepath.Join(root, "Fonts", "msyh.ttc"),
			filepath.Join(root, "Fonts", "Deng.ttf"),
			filepath.Join(root, "Fonts", "simhei.ttf"),
			filepath.Join(root, "Fonts", "simsun.ttc"),
		}
	case "darwin":
		return []string{"/System/Library/Fonts/PingFang.ttc", "/System/Library/Fonts/STHeiti Light.ttc", "/System/Library/Fonts/Supplemental/Songti.ttc"}
	default:
		return []string{"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc", "/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc"}
	}
}

// 按需读取本机字体。工作簿只嵌入渲染后的图像，不附带字体文件。
func watermarkPNG(text string) ([]byte, error) {
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
		return nil, errors.New("水印文字无效")
	}
	for _, path := range watermarkFonts() {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		picture, err := renderWatermark(file, text)
		file.Close()
		if err == nil {
			return picture, nil
		}
	}
	return renderWatermark(bytes.NewReader(goregular.TTF), text)
}

func renderWatermark(src io.ReaderAt, text string) ([]byte, error) {
	collection, err := opentype.ParseCollectionReaderAt(src)
	if err != nil {
		return nil, err
	}
	f, err := collection.Font(0)
	if err != nil {
		return nil, err
	}
	// 以双倍分辨率排版，再旋转缩小，减轻斜线锯齿。
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 36, DPI: 72})
	if err != nil {
		return nil, err
	}
	defer face.Close()
	lines := []string{text}
	if i := strings.LastIndexByte(text, ' '); i > 0 {
		if _, err := time.Parse(time.TimeOnly, text[i+1:]); err == nil {
			lines = []string{text[:i], text[i+1:]}
		}
	}
	// 长账号按字符折行，避免裁切用户名。缺字时换用下一种字体。
	var parts []string
	for _, line := range lines {
		start := 0
		var width fixed.Int26_6
		for pos, r := range line {
			_, advance, ok := face.GlyphBounds(r)
			if !ok {
				return nil, errors.New("本机字体无法显示完整水印，请安装支持账号字符的字体")
			}
			if width+advance > fixed.I(780) {
				parts = append(parts, line[start:pos])
				start, width = pos, 0
			}
			width += advance
		}
		parts = append(parts, line[start:])
	}
	const spacing = 54
	w, h := 0, spacing*len(parts)
	bounds := make([]fixed.Rectangle26_6, len(parts))
	for i, line := range parts {
		bounds[i], _ = font.BoundString(face, line)
		w = max(w, bounds[i].Max.X.Ceil()-bounds[i].Min.X.Floor()+8)
	}
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	d := font.Drawer{Dst: mask, Src: image.Opaque, Face: face}
	for i, line := range parts {
		b := bounds[i]
		d.Dot = fixed.Point26_6{
			X: (fixed.I(w) - b.Min.X - b.Max.X) / 2,
			Y: fixed.I(i*spacing+spacing/2) - (b.Min.Y+b.Max.Y)/2,
		}
		d.DrawString(line)
	}
	sin, cos := math.Sincos(-20 * math.Pi / 180)
	scale := min(0.5, 300/float64(w))
	sin, cos = sin*scale, cos*scale
	width := max(350, int(math.Ceil(cos*float64(w)-sin*float64(h)))+24)
	height := max(210, int(math.Ceil(-sin*float64(w)+cos*float64(h)))+32)
	tile := image.NewAlpha(image.Rect(0, 0, width, height))
	transform := f64.Aff3{
		cos, -sin, (float64(width) - cos*float64(w) + sin*float64(h)) / 2,
		sin, cos, (float64(height) - sin*float64(w) - cos*float64(h)) / 2,
	}
	draw.BiLinear.Transform(tile, transform, mask, mask.Bounds(), draw.Src, nil)
	dst := image.NewNRGBA(tile.Bounds())
	gray := image.NewUniform(color.NRGBA{R: 102, G: 102, B: 102, A: 55})
	draw.DrawMask(dst, dst.Bounds(), gray, image.Point{}, tile, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
