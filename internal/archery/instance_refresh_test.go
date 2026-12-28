package archery

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

const readableReports = `{"status":0,"data":[{"db_type":"mysql","instance_name":"reports"}]}`

// 使用内存代替网络，配合 synctest 的虚拟时间控制并发和缓存过期。
type instanceTransport func(context.Context) string

func (send instanceTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method != http.MethodGet || r.URL.Path != "/group/user_all_instances/" {
		return nil, errors.New("只应请求可读实例列表")
	}
	body := send(r.Context())
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func instanceSession(t *testing.T, send instanceTransport) *session {
	t.Helper()
	c, err := New("https://archery.invalid")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	return &session{base: c.base, lifetime: ctx, cancel: cancel, http: &http.Client{Transport: send}}
}

func TestInstanceRefreshExpiryAndFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		resume := make(chan struct{})
		s := instanceSession(t, func(ctx context.Context) string {
			switch calls.Add(1) {
			case 1:
				return readableReports
			case 2:
				<-resume
				return `{"status":0,"data":null}`
			default:
				return `{"status":0,"data":[]}`
			}
		})
		ctx := t.Context()
		if err := s.allowInstance(ctx, "reports"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30*time.Second - time.Nanosecond)
		if err := s.allowInstance(ctx, "reports"); err != nil || calls.Load() != 1 {
			t.Fatal("不应提前刷新", err)
		}
		time.Sleep(time.Nanosecond)
		results := make(chan error, 12)
		for range cap(results) {
			go func() { results <- s.allowInstance(ctx, "reports") }()
		}
		synctest.Wait()
		close(resume)
		for range cap(results) {
			if err := <-results; !errors.Is(err, errProtocol) {
				t.Fatal("过期后的并发请求应共享同一失败结果", err)
			}
		}
		if calls.Load() != 2 || s.instances.Load() != nil {
			t.Fatal("应只刷新一次且清空旧权限", calls.Load())
		}
		if err := s.allowInstance(ctx, "reports"); err == nil || calls.Load() != 3 {
			t.Fatal("下一次必须重新核对并拒绝已撤销的权限", err)
		}
	})
}

func TestInstanceRefreshCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		s := instanceSession(t, func(ctx context.Context) string {
			if calls.Add(1) == 1 {
				<-ctx.Done()
			}
			return readableReports
		})
		first, stopFirst := context.WithCancel(t.Context())
		defer stopFirst()
		waiter, stopWaiter := context.WithCancel(t.Context())
		defer stopWaiter()
		firstDone, waiterDone := make(chan error, 1), make(chan error, 1)
		go func() { firstDone <- s.allowInstance(first, "reports") }()
		synctest.Wait()
		go func() { waiterDone <- s.allowInstance(waiter, "reports") }()
		others := make(chan error, 6)
		for range cap(others) {
			go func() { others <- s.allowInstance(t.Context(), "reports") }()
		}
		synctest.Wait()
		stopWaiter()
		if err := <-waiterDone; !errors.Is(err, context.Canceled) || calls.Load() != 1 {
			t.Fatal("等待者应能独立取消", err, calls.Load())
		}
		stopFirst()
		if err := <-firstDone; !errors.Is(err, context.Canceled) {
			t.Fatal("发起者应能取消请求", err)
		}
		for range cap(others) {
			if err := <-others; err != nil {
				t.Fatal("其他调用者仍应完成核对", err)
			}
		}
		if calls.Load() != 2 {
			t.Fatal("发起者取消后其余调用者只能补发一次", calls.Load())
		}
	})
}

func TestInstanceRefreshCannotUndoForcedRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		resume := make(chan struct{})
		s := instanceSession(t, func(context.Context) string {
			switch calls.Add(1) {
			case 1:
				<-resume
				return readableReports
			case 2:
				return `{"status":0,"data":[]}`
			default:
				return `{}`
			}
		})
		result := make(chan error, 1)
		go func() { result <- s.allowInstance(t.Context(), "reports") }()
		synctest.Wait()
		names, err := s.fetchInstances(t.Context())
		close(resume)
		if err != nil || len(names) != 0 || <-result == nil {
			t.Fatal("迟到的响应不能恢复已撤销权限", err)
		}
		if err := s.allowInstance(t.Context(), "reports"); err == nil || calls.Load() != 2 {
			t.Fatal("应保留强制刷新结果", err)
		}
		if _, err := s.fetchInstances(t.Context()); err == nil || s.instances.Load() != nil || calls.Load() != 3 {
			t.Fatal("强制刷新失败必须清空尚未过期的快照", err)
		}
	})
}

func TestInstanceRefreshSessionClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		s := instanceSession(t, func(ctx context.Context) string {
			calls.Add(1)
			<-ctx.Done()
			return readableReports
		})
		results := make(chan error, 4)
		for range cap(results) {
			go func() { results <- s.allowInstance(t.Context(), "reports") }()
		}
		synctest.Wait()
		s.close()
		for range cap(results) {
			if err := <-results; !errors.Is(err, context.Canceled) {
				t.Fatal("关闭会话应取消所有等待者", err)
			}
		}
		if calls.Load() != 1 || s.instances.Load() != nil {
			t.Fatal("会话关闭后不应重试或保留授权")
		}
	})
}
