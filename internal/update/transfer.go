package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"
)

var (
	errDisk     = errors.New("无法写入更新包，请检查保存目录和磁盘空间")
	errNoRanges = errors.New("服务器不支持分段下载")
)

type Progress struct {
	Phase      string `json:"phase"`
	Downloaded int64  `json:"downloaded"`
	Speed      int64  `json:"speed"`
}

type reporter struct {
	mu             sync.Mutex
	notify         func(Progress)
	done, previous int64
	last           time.Time
}

// 多段共用进度，限制传给 WebView 的事件频率。
func (p *reporter) report(phase string, delta int64) {
	if p.notify == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.done += delta
	elapsed := time.Since(p.last)
	if delta > 0 && elapsed < 400*time.Millisecond {
		return
	}
	var speed int64
	if elapsed > 0 && p.done > p.previous {
		speed = int64(float64(p.done-p.previous) / elapsed.Seconds())
	}
	p.notify(Progress{Phase: phase, Downloaded: p.done, Speed: speed})
	p.last, p.previous = time.Now(), p.done
}

// 仅重试网络中断和临时服务错误，用户取消、摘要或磁盘错误立即返回。
func retry(ctx context.Context, progress *reporter, run func() error) error {
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := run()
		if !errors.Is(err, errNetwork) || attempt == 2 {
			return err
		}
		progress.report("retrying", 0)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second << attempt):
		}
	}
}

func downloadFile(ctx context.Context, url string, file *os.File, size int64, progress *reporter) error {
	progress.report("downloading", 0)
	if size >= 4<<20 {
		// 每个协程只写入自己的区间。所有写入停止后才允许回退或校验。
		group, cancel := context.WithCancelCause(ctx)
		defer cancel(nil)
		var wg sync.WaitGroup
		const parts = 4
		for i := range int64(parts) {
			wg.Go(func() {
				if err := downloadRange(group, url, file, size, size*i/parts, size*(i+1)/parts, progress); err != nil {
					cancel(err)
				}
			})
		}
		wg.Wait()
		if err := context.Cause(group); !errors.Is(err, errNoRanges) {
			return err
		}
		progress.report("downloading", -progress.done)
	}
	return downloadRange(ctx, url, file, size, 0, size, progress)
}

// 用 [start,end) 表示文件区间。重连只请求尚未写入的字节。
func downloadRange(ctx context.Context, url string, file *os.File, size, start, end int64, p *reporter) error {
	offset := start
	return retry(ctx, p, func() error {
		// 单次请求长时间没有收到新数据才超时，慢速下载不受固定总时长限制。
		attempt, cancel := context.WithCancel(ctx)
		defer cancel()
		const idle = 45 * time.Second
		timer := time.AfterFunc(idle, cancel)
		defer timer.Stop()
		var header string
		if offset > 0 || end < size {
			header = fmt.Sprintf("bytes=%d-%d", offset, end-1)
		}
		resp, err := get(attempt, url, header)
		if errors.Is(err, errNoRanges) && start == 0 && end == size {
			resp, err = get(attempt, url, "")
		}
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusPartialContent {
			if resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, end-1, size) {
				return errHash
			}
		} else if start != 0 || end != size {
			return errNoRanges
		} else if offset > 0 {
			// 续传请求返回完整文件时，从零覆盖本次下载的临时文件。
			p.report("downloading", -offset)
			offset = 0
		}
		if resp.ContentLength >= 0 && resp.ContentLength != end-offset {
			return errHash
		}
		buf := make([]byte, 64<<10)
		for {
			if attempt.Err() != nil {
				return errNetwork
			}
			n, readErr := resp.Body.Read(buf)
			if n > 0 {
				timer.Reset(idle)
				if int64(n) > end-offset {
					return errHash
				}
				if _, err := file.WriteAt(buf[:n], offset); err != nil {
					return errDisk
				}
				offset += int64(n)
				p.report("downloading", int64(n))
			}
			if readErr == io.EOF {
				if offset != end {
					return errHash
				}
				return nil
			}
			if readErr != nil {
				if offset == end {
					return errHash
				}
				return errNetwork
			}
		}
	})
}
