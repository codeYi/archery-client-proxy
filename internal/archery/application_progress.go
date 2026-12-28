package archery

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	m "archery-desktop/internal/model"
	"golang.org/x/net/html"
)

// 详情只接受本次会话重新核实过的编号，不接受前端传入的地址。
func (c *Client) ApplicationProgress(ctx context.Context, applyID string) (m.ApplicationProgress, error) {
	var progress m.ApplicationProgress
	s := c.active.Load()
	rows, err := s.listGrants(ctx, true)
	if err != nil {
		return progress, err
	}
	for _, row := range rows {
		if row.ApplyID == "" || row.ApplyID != applyID {
			continue
		}
		body, err := s.request(ctx, http.MethodGet, "queryapplydetail/"+row.ApplyID+"/", nil)
		if err != nil {
			return progress, err
		}
		progress.Status = row.Status
		progress.Flow, progress.LastOperation = parseProgress(body)
		if progress.Flow == "" && progress.LastOperation == "" {
			return m.ApplicationProgress{}, errors.New("未识别到审批信息，可刷新申请记录查看最新状态")
		}
		return progress, nil
	}
	return progress, errors.New("当前可见的申请记录中未找到该申请，请刷新列表")
}

// 对照 Archery v1.12 的 queryapplydetail.html 和 workflow_display.html，
// 仅取“审批流”下方的说明和“操作信息”表格。页面、脚本和表单均不传给 WebView。
func parseProgress(body []byte) (flow, operation string) {
	page, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return "", ""
	}
	return progressFromPage(page)
}

func progressFromPage(page *html.Node) (flow, operation string) {
	for node := range page.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		switch node.Data {
		case "h4":
			if progressText(node) == "审批流" {
				next := node.NextSibling
				for next != nil && next.Type != html.ElementNode {
					next = next.NextSibling
				}
				if next != nil && next.Data == "h5" {
					flow = progressText(next)
				}
			}
		case "table":
			if info := operationInfo(node); info != "" {
				operation = info
			}
		}
	}
	return flow, operation
}

func operationInfo(table *html.Node) string {
	var matched bool
	for cell := range table.Descendants() {
		if cell.Type != html.ElementNode {
			continue
		}
		switch cell.Data {
		case "th":
			if matched || progressText(cell) != "操作信息" {
				return ""
			}
			matched = true
		case "td":
			if matched {
				return progressText(cell)
			}
			return ""
		}
	}
	return ""
}

func progressText(node *html.Node) string {
	var text strings.Builder
	for child := range node.ChildNodes() {
		switch child.Type {
		case html.TextNode:
			text.WriteString(child.Data)
		case html.ElementNode:
			if child.Data != "span" && child.Data != "u" {
				continue
			}
			if slices.Contains(strings.Fields(attr(html.Token{Attr: child.Attr}, "class")), "glyphicon-arrow-right") {
				text.WriteString(" → ")
			} else {
				text.WriteString(progressText(child))
			}
		}
	}
	return strings.Join(strings.Fields(text.String()), " ")
}
