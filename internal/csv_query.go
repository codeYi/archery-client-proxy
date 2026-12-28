package desktop

import (
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"strings"

	m "archery-desktop/internal/model"
	"archery-desktop/internal/policy"
)

const (
	maxCSVBatch     = 5000
	maxCSVRows      = 10_000_000
	pageTargetBytes = 8 << 20
)

type csvQuery struct {
	req            m.Query
	plan           policy.PagePlan
	batch, maxRows int
}

// StartCSVExport 只冻结实例、数据库和用户选定的 SQL 与上限，原有标签不参与后续分页。
// 只有选好保存位置并且任务开始执行后才会请求数据。
func (a *App) StartCSVExport(req m.Query, name string, batchSize, maxRows int) (string, error) {
	c, err := a.session()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(req.Instance) == "" || strings.TrimSpace(req.Database) == "" || req.Limit != 0 {
		return "", errors.New("请选择实例和数据库，后台导出请使用独立的行数上限")
	}
	if batchSize < 1 || batchSize > maxCSVBatch || maxRows < 1 || maxRows > maxCSVRows {
		return "", errors.New("每批行数应为 1 到 5,000，导出上限应为 1 到 10,000,000")
	}
	plan, err := policy.PlanPages(req.SQL)
	if err != nil {
		return "", err
	}
	req.SQL = ""
	task := &exportTask{
		info:   TaskInfo{Format: "csv", Direct: true},
		direct: &csvQuery{req: req, plan: plan, batch: batchSize, maxRows: maxRows},
	}
	return a.enqueue(c, "", name, task)
}

// 与交互查询共用并发额度。每页结束即归还额度，不占用标签或向 WebView 发送结果。
func (a *App) queryPage(ctx context.Context, c *connection, req m.Query) (m.Result, error) {
	select {
	case <-ctx.Done():
		return m.Result{}, ctx.Err()
	case c.slots <- struct{}{}:
	}
	defer func() { <-c.slots }()
	if ctx.Err() != nil {
		return m.Result{}, ctx.Err()
	}
	result, err := c.api.Query(ctx, req)
	if err = a.check(c, err); err != nil {
		return m.Result{}, err
	}
	return result, ctx.Err()
}

// 只对单批明确超出内存预算的情况减半重取同一偏移。网络异常、权限错误等直接中止。
func (q *csvQuery) read(a *App, c *connection, ctx context.Context, done, take int) (m.Result, error) {
	for {
		if err := ctx.Err(); err != nil {
			return m.Result{}, err
		}
		req := q.req
		sql, err := q.plan.SQL(done, take)
		if err != nil {
			return m.Result{}, err
		}
		req.SQL, req.Limit = sql, max(1, take)
		page, err := a.queryPage(ctx, c, req)
		if errors.Is(err, m.ErrResultTooLarge) && take > 1 {
			take /= 2
			q.batch = take
			continue
		}
		if err != nil {
			return m.Result{}, err
		}
		if len(page.Rows) > take {
			return m.Result{}, errors.New("接口返回行数超过请求的分页范围，已停止导出")
		}
		// 宽行数据后续按约 8 MiB 的解码大小缩小批次，避免反复触发硬上限。
		if n := size(page); n > pageTargetBytes {
			q.batch = max(1, int(int64(len(page.Rows))*pageTargetBytes/int64(n)))
		}
		return page, nil
	}
}

// 只保留上一批的指纹。连续整批相同可能是接口忽略了 OFFSET，不能盲目反复写入。
func pageSignature(h *maphash.Hash, rows [][]*string) uint64 {
	h.Reset()
	for _, row := range rows {
		for _, v := range row {
			if v == nil {
				h.WriteByte(0xff)
			} else {
				h.WriteString(*v)
			}
			h.WriteByte(0)
		}
	}
	return h.Sum64()
}

func (a *App) writeCSVQuery(c *connection, t *exportTask) error {
	q := t.direct
	// 最多多读一行确认是否达到用户设置的文件上限，绝不超过 SQL 自身的 LIMIT。
	stop := q.maxRows + 1
	if q.plan.Limit >= 0 {
		stop = min(stop, q.plan.Limit)
	}
	return t.plan.WriteCSVStream(t.ctx, t.path, func(appendPage func([]string, [][]*string) error) error {
		var h maphash.Hash
		var last uint64
		done := 0
		for {
			page, err := q.read(a, c, t.ctx, done, min(q.batch, stop-done))
			if err != nil {
				return fmt.Errorf("已写入临时文件 %d 行，取数失败：%w", done, err)
			}
			n := len(page.Rows)
			if n > 0 {
				sig := pageSignature(&h, page.Rows)
				if done > 0 && sig == last {
					return errors.New("连续两批结果完全相同，请将唯一键加入查询字段和排序，并确认接口支持 OFFSET")
				}
				last = sig
			}
			used := min(n, q.maxRows-done)
			if err = appendPage(page.Columns, page.Rows[:used]); err != nil {
				return err
			}
			done += used
			a.mu.Lock()
			if used > 0 {
				t.info.Batches++
			}
			t.info.Done = done
			t.info.Masked = t.info.Masked || page.Masked
			t.info.Capped = n > used
			a.mu.Unlock()
			// 服务端可能另有单批上限。短页不能证明已经读完，下一批用实际行数推进。
			if n == 0 || n > used || done == stop {
				return nil
			}
		}
	})
}
