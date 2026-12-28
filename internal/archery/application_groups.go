package archery

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	m "archery-desktop/internal/model"
)

// GroupsForInstance 返回可见资源组和当前实例的关联组。匹配不完整时不能自动选组。
// 总等待时间包含页面、账号可读实例列表以及所有组的关联查询。
func (c *Client) GroupsForInstance(ctx context.Context, instanceName string) (m.ApplicationGroups, error) {
	s := c.active.Load()
	if s == nil {
		return m.ApplicationGroups{}, m.ErrExpired
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	groups, err := s.groups(bounded)
	out := m.ApplicationGroups{Groups: groups, Matching: []string{}}
	if err == nil && strings.TrimSpace(instanceName) != "" {
		err = s.matchGroups(bounded, instanceName, &out)
	}
	if s.lifetime.Err() != nil || errors.Is(err, m.ErrExpired) {
		return m.ApplicationGroups{}, m.ErrExpired
	}
	if ctx.Err() != nil {
		return m.ApplicationGroups{}, ctx.Err()
	}
	if err != nil {
		return m.ApplicationGroups{}, err
	}
	return out, nil
}

func (s *session) matchGroups(ctx context.Context, name string, out *m.ApplicationGroups) error {
	visible, err := s.fetchInstances(ctx)
	if errors.Is(err, m.ErrExpired) {
		return err
	}
	if err != nil {
		out.Incomplete = true
		return nil
	}
	if !slices.Contains(visible, name) {
		return nil
	}

	// 每个位置只由一个工作协程写入，等待全部结束后按页面顺序汇总。
	results := make([]struct {
		matched bool
		err     error
	}, len(out.Groups))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var next atomic.Int64
	var workers sync.WaitGroup
	for range min(3, len(out.Groups)) {
		workers.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= len(out.Groups) {
					return
				}
				items, err := s.fetchGroupInstances(ctx, out.Groups[i])
				results[i].err = err
				if errors.Is(err, m.ErrExpired) {
					cancel()
					return
				}
				for _, item := range items {
					// 缺少名称或类型时无法排除该组，不能当成已核实的不匹配。
					if item.Name == "" || item.Engine == "" {
						results[i].err = errProtocol
						break
					}
					if item.Name == name && item.Engine == "mysql" {
						results[i].matched = true
					}
				}
			}
		})
	}
	workers.Wait()
	out.Incomplete = ctx.Err() != nil
	for i, result := range results {
		if errors.Is(result.err, m.ErrExpired) {
			return m.ErrExpired
		}
		if result.err != nil {
			out.Incomplete = true
		} else if result.matched {
			out.Matching = append(out.Matching, out.Groups[i])
		}
	}
	return nil
}
