package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	fileexport "archery-desktop/internal/export"
	m "archery-desktop/internal/model"
)

func TestWatermarkIdentity(t *testing.T) {
	for name, want := range map[string]string{
		"":                      "100254",
		"100254":                "100254",
		" 李明 ":                  "李明 100254",
		"李明（100254）":            "李明（100254）",
		"李明 100254":             "李明 100254",
		"李\n明":                  "100254",
		strings.Repeat("李", 90): "100254",
	} {
		if got := watermarkIdentity("100254", name); got != want {
			t.Errorf("%q: got %q, want %q", name, got, want)
		}
	}
}

func TestWatermarkStartsOnAndFollowsAccount(t *testing.T) {
	a := New()
	defer Shutdown(a)
	if err := a.SetWatermark(false); !errors.Is(err, m.ErrExpired) {
		t.Fatal(err)
	}
	info, err := a.Demo()
	if err != nil || !info.Watermark || info.User != "demo" || info.WatermarkUser != "演示用户 demo" {
		t.Fatal(info, err)
	}
	if err := a.SetWatermark(false); err != nil {
		t.Fatal(err)
	}
	if info, err := a.Refresh(); err != nil || info.Watermark {
		t.Fatal(info, err)
	}
	if err := a.Logout(); err != nil {
		t.Fatal(err)
	}
	if info, err := a.Demo(); err != nil || !info.Watermark {
		t.Fatal("演示开关不应跨会话", info, err)
	}
}

func TestWatermarkTaskIsolation(t *testing.T) {
	a, s, r, dir := readyExport(t)
	if err := a.SetWatermark(true); err != nil {
		t.Fatal(err)
	}
	id, resume := blockedTask(t, a, s, r)
	released := false
	defer func() {
		if !released {
			resume()
		}
	}()
	if err := a.SetWatermark(false); err != nil {
		t.Fatal(err)
	}
	id2 := startTask(t, a, r, csvRequest("second"))
	resume()
	released = true
	a.workers.Wait()
	first := assertTask(t, a, id, "completed")
	second := assertTask(t, a, id2, "completed")
	if first.WatermarkNote == "" || second.Watermarked || second.WatermarkNote != "" {
		t.Fatal(first, second)
	}
	if stamp, err := fileexport.ReadCSVMetadata(filepath.Join(dir, "first.csv")); err == nil {
		if !strings.HasPrefix(stamp, "演示用户 demo ") {
			t.Fatal(stamp)
		}
		if _, err = time.Parse(time.DateTime, strings.TrimPrefix(stamp, "演示用户 demo ")); err != nil {
			t.Fatal(err)
		}
	} else if !strings.Contains(first.WatermarkNote, "部分标记") {
		t.Fatal(err, first)
	}
	if _, err := fileexport.ReadCSVMetadata(filepath.Join(dir, "second.csv")); err == nil {
		t.Fatal("关闭后仍有水印")
	}
	plain, err := os.ReadFile(filepath.Join(dir, "second.csv"))
	if err != nil || strings.Contains(string(plain), "\"") {
		t.Fatal("不带水印的输出异常", string(plain), err)
	}
}

func TestBackgroundWatermark(t *testing.T) {
	a, _ := setup(t)
	if err := a.SetWatermark(true); err != nil {
		t.Fatal(err)
	}
	path := csvTarget(t, a)
	q := csvSource()
	// 24 行演示数据需要 9 列，才能完整容纳带中文显示名的隐形标记。
	q.SQL = "SELECT order_id,customer,city,status,amount,created_at,order_id AS id2,city AS city2,status AS status2 FROM orders WHERE amount >= 0 ORDER BY order_id"
	id := queueCSV(t, a, q, 4, 500)
	a.workers.Wait()
	info := assertTask(t, a, id, "completed")
	if !info.Watermarked || info.Batches < 2 {
		t.Fatal(info)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if stamp, err := fileexport.ReadCSVWatermark(f); err != nil || !strings.HasPrefix(stamp, "演示用户 demo ") {
		t.Fatal(stamp, err)
	}
}
