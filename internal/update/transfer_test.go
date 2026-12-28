package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// 仅替换网络传输层，保留真实的文件写入、校验和保存流程。
func serveInstaller(t *testing.T, data string, serve transportFunc) Result {
	t.Helper()
	r, _ := windowsUpdate()
	r.Size = int64(len(data))
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte(data)))
	r.digest = "sha256:" + sum
	old := client
	t.Cleanup(func() { client = old })
	client = &http.Client{CheckRedirect: allowAssetRedirect, Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case assetBase + "SHA256SUMS":
			return response(http.StatusOK, sum+"  "+windowsFile+"\n"), nil
		case assetBase + windowsFile:
			return serve(req)
		default:
			t.Errorf("unexpected URL: %s", req.URL)
			return nil, errInvalid
		}
	})}
	return r
}

func response(status int, data string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), ContentLength: int64(len(data)), Body: io.NopCloser(strings.NewReader(data))}
}

type slowReader struct {
	ctx  context.Context
	data string
}

func (s *slowReader) Read(buf []byte) (int, error) {
	if s.data == "" {
		return 0, io.EOF
	}
	select {
	case <-s.ctx.Done():
		return 0, s.ctx.Err()
	case <-time.After(30 * time.Second):
		buf[0] = s.data[0]
		s.data = s.data[1:]
		return 1, nil
	}
}

func TestDownloadKeepsMovingAfterTenMinutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		data := payload + payload
		r := serveInstaller(t, data, func(req *http.Request) (*http.Response, error) {
			resp := response(200, data)
			resp.Body = io.NopCloser(&slowReader{req.Context(), data})
			return resp, nil
		})
		dest, err := r.Download(t.Context(), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(dest)
		if err != nil || string(got) != data {
			t.Fatal("incomplete slow download", err)
		}
	})
}

func TestResumeOnlyAcceptsCorrectRange(t *testing.T) {
	for _, mode := range []string{"resume", "wrong offset", "full response", "stall"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				r := serveInstaller(t, payload, func(req *http.Request) (*http.Response, error) {
					calls++
					if calls == 1 {
						resp := response(200, payload)
						tail := errorReader(func() error { return io.ErrUnexpectedEOF })
						if mode == "stall" {
							tail = func() error { <-req.Context().Done(); return req.Context().Err() }
						}
						resp.Body = io.NopCloser(io.MultiReader(strings.NewReader(payload[:4]), tail))
						return resp, nil
					}
					if calls > 2 || req.Header.Get("Range") != "bytes=4-13" {
						t.Errorf("unexpected retry %d %q", calls, req.Header.Get("Range"))
						return response(404, ""), nil
					}
					if mode == "full response" {
						return response(200, payload), nil
					}
					resp := response(206, payload[4:])
					resp.Header.Set("Content-Range", "bytes 4-13/14")
					if mode == "wrong offset" {
						resp.Header.Set("Content-Range", "bytes 3-12/14")
					}
					return resp, nil
				})
				dir := t.TempDir()
				dest, err := r.Download(t.Context(), dir)
				if mode == "wrong offset" {
					if !errors.Is(err, errHash) || dest != "" {
						t.Fatal("mismatched byte range", dest, err)
					}
					requireEmpty(t, dir)
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(dest)
				if err != nil || string(got) != payload {
					t.Fatal("resume corrupted file", err)
				}
			})
		})
	}
}

type errorReader func() error

func (e errorReader) Read([]byte) (int, error) { return 0, e() }

func requireEmpty(t *testing.T, dir string) {
	t.Helper()
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("unexpected files", files, err)
	}
}

func TestCancelDuringDownloadDoesNotRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	r := serveInstaller(t, payload, func(req *http.Request) (*http.Response, error) {
		calls++
		resp := response(200, payload)
		resp.Body = io.NopCloser(io.MultiReader(strings.NewReader(payload[:4]), errorReader(func() error {
			cancel()
			return ctx.Err()
		})))
		return resp, nil
	})
	dir := t.TempDir()
	if dest, err := r.Download(ctx, dir); err == nil || dest != "" || calls != 1 {
		t.Fatal("cancel leaked a download", dest, err, calls)
	}
	requireEmpty(t, dir)
}

func TestLargeDownloadUsesRangesWithFullBodyFallback(t *testing.T) {
	data := strings.Repeat(payload, 400001)
	for _, supportsRange := range []bool{true, false} {
		t.Run(fmt.Sprintf("range=%v", supportsRange), func(t *testing.T) {
			r := serveInstaller(t, data, func(req *http.Request) (*http.Response, error) {
				header := req.Header.Get("Range")
				if !supportsRange {
					return response(200, data), nil
				}
				var start, end int
				if n, err := fmt.Sscanf(header, "bytes=%d-%d", &start, &end); err != nil || n != 2 || start < 0 || start > end || end >= len(data) || end-start+1 == len(data) {
					t.Errorf("expected a bounded byte range, got %q", header)
					return response(416, ""), nil
				}
				resp := response(206, data[start:end+1])
				resp.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
				return resp, nil
			})
			dest, err := r.Download(t.Context(), t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(dest)
			if err != nil || string(got) != data {
				t.Fatal("wrong assembled file", err)
			}
		})
	}
}
func TestDownloadRetriesTemporaryServerFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		r := serveInstaller(t, payload, func(req *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return response(503, ""), nil
			}
			return response(200, payload), nil
		})
		if _, err := r.Download(t.Context(), t.TempDir()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRejectedRangesFallBackToFullDownload(t *testing.T) {
	data := strings.Repeat(payload, 400000)
	r := serveInstaller(t, data, func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Range") != "" {
			return response(http.StatusRequestedRangeNotSatisfiable, ""), nil
		}
		return response(200, data), nil
	})
	var final Progress
	dest, err := r.DownloadWithProgress(t.Context(), t.TempDir(), func(p Progress) { final = p })
	if err != nil || dest == "" {
		t.Fatal("fallback failed", dest, err)
	}
	if final.Phase != "verifying" || final.Downloaded != int64(len(data)) {
		t.Fatal("unexpected final progress", final)
	}
}

func TestStalledDownloadsFailAndCleanUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		r := serveInstaller(t, payload, func(req *http.Request) (*http.Response, error) {
			calls++
			<-req.Context().Done()
			return nil, req.Context().Err()
		})
		dir := t.TempDir()
		start := time.Now()
		if dest, err := r.Download(t.Context(), dir); !errors.Is(err, errNetwork) || dest != "" || calls < 2 || time.Since(start) > 3*time.Minute {
			t.Fatal("stalled request", dest, err, calls, time.Since(start))
		}
		requireEmpty(t, dir)
	})
}
