// Command archery-inspect 离线索引桌面端与 Archery 的调用位置。
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func main() {
	root := flag.String("root", ".", "Archery Desktop 源码根目录")
	flag.Parse()
	report, err := inspect(os.DirFS(*root))
	if err == nil {
		_, err = fmt.Print(report)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "分析失败，", err)
		os.Exit(1)
	}
}

type index struct {
	app, contract, client map[string]string
	ui, calls, routes     map[string][]string
	entry, browser        []string
}

func inspect(src fs.FS) (string, error) {
	i := index{
		app: map[string]string{}, contract: map[string]string{}, client: map[string]string{},
		ui: map[string][]string{}, calls: map[string][]string{}, routes: map[string][]string{},
	}
	for _, root := range []string{"main.go", "internal", "frontend/src"} {
		err := fs.WalkDir(src, root, func(file string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() || strings.HasSuffix(file, "_test.go") ||
				strings.HasSuffix(file, ".test.ts") || strings.HasSuffix(file, ".spec.ts") {
				return err
			}
			ext := path.Ext(file)
			if ext != ".go" && ext != ".ts" && ext != ".vue" {
				return nil
			}
			data, err := fs.ReadFile(src, file)
			if err != nil {
				return err
			}
			if ext == ".go" {
				return i.goFile(file, data)
			}
			i.frontend(file, data)
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	return i.markdown(), nil
}

var (
	uiCall     = regexp.MustCompile(`\bapi\(\)\s*\.\s*([A-Z]\w*)\s*\(`)
	navigation = regexp.MustCompile(`\b(window\.open|BrowserOpenURL|window\.location|document\.location)\b|<a\s+[^>]*\bhref\s*=|target=["']_blank["']`)
)

func (i *index) frontend(file string, data []byte) {
	location := func(offset int) string {
		return fmt.Sprintf("%s:%d", file, 1+bytes.Count(data[:offset], []byte("\n")))
	}
	for _, match := range uiCall.FindAllSubmatchIndex(data, -1) {
		method := string(data[match[2]:match[3]])
		i.ui[method] = append(i.ui[method], location(match[0]))
	}
	if n := bytes.Index(data, []byte("window.go?.desktop?.App")); n >= 0 {
		i.entry = append(i.entry, "前端取得 Wails 对象 · "+code(location(n)))
	}
	for _, match := range navigation.FindAllIndex(data, -1) {
		i.browser = append(i.browser, "前端导航或链接标记 · "+code(location(match[0])))
	}
}

func receiver(f *ast.FuncDecl) string {
	if f.Recv == nil {
		return ""
	}
	typ := f.Recv.List[0].Type
	if p, ok := typ.(*ast.StarExpr); ok {
		typ = p.X
	}
	if id, ok := typ.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

func (i *index) goFile(file string, data []byte) error {
	pos := token.NewFileSet()
	tree, err := parser.ParseFile(pos, file, data, parser.SkipObjectResolution)
	if err != nil {
		return err
	}
	at := func(n ast.Node) string {
		return fmt.Sprintf("%s:%d", file, pos.PositionFor(n.Pos(), false).Line)
	}
	desktop := path.Dir(file) == "internal"
	archery := path.Dir(file) == "internal/archery"
	for n := range ast.Preorder(tree) {
		switch n := n.(type) {
		case *ast.KeyValueExpr:
			if file == "main.go" && ident(n.Key) == "Bind" {
				i.entry = append(i.entry, "Wails 绑定配置 · "+code(at(n)))
			}
		case *ast.TypeSpec:
			if t, ok := n.Type.(*ast.InterfaceType); ok && desktop && n.Name.Name == "service" {
				for _, method := range t.Methods.List {
					for _, name := range method.Names {
						i.contract[name.Name] = at(name)
					}
				}
			}
		case *ast.BasicLit:
			if strings.Contains(n.Value, "网页") || strings.Contains(n.Value, "浏览器") {
				i.browser = append(i.browser, "Go 文案提及网页或浏览器 · "+code(at(n)))
			}
			switch {
			case strings.Contains(n.Value, "https://api.github.com/"):
				i.entry = append(i.entry, "GitHub API 地址 · "+code(at(n)))
			case strings.Contains(n.Value, "/tags?"):
				i.entry = append(i.entry, "标签查询路径 · "+code(at(n)))
			case strings.Contains(n.Value, "/releases/tags/"):
				i.entry = append(i.entry, "按标签查询发布信息的路径 · "+code(at(n)))
			case strings.Contains(n.Value, "/releases/download/"):
				i.entry = append(i.entry, "版本附件下载路径 · "+code(at(n)))
			}
		case *ast.FuncDecl:
			if n.Body == nil {
				continue
			}
			name := n.Name.Name
			if n.Name.IsExported() {
				if desktop && receiver(n) == "App" {
					i.app[name] = at(n)
				}
				if archery && receiver(n) == "Client" {
					i.client[name] = at(n)
				}
			}
			for node := range ast.Preorder(n.Body) {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					continue
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					continue
				}
				method := sel.Sel.Name
				switch {
				case method == "BrowserOpenURL":
					i.browser = append(i.browser, "Go 调用 BrowserOpenURL · "+code(at(call)))
				case desktop && strings.HasPrefix(method, "New") && ident(sel.X) == "archery":
					i.entry = append(i.entry, "创建 Archery 连接 · "+code(at(call)))
				case desktop && serviceCall(n, sel.X):
					i.calls[method] = append(i.calls[method], code(name)+" "+code(at(call)))
				case archery && (method == "api" || method == "request") && len(call.Args) >= 3 && name != "api":
					for _, route := range requestPaths(n, call) {
						i.routes[route] = append(i.routes[route], code(name)+" "+code(at(call)))
					}
				}
			}
		}
	}
	return nil
}

func ident(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// service 可能来自 connection.api，也可能由登录函数作为参数传入。
func serviceCall(f *ast.FuncDecl, expr ast.Expr) bool {
	if s, ok := expr.(*ast.SelectorExpr); ok {
		return s.Sel.Name == "api"
	}
	for _, p := range f.Type.Params.List {
		if ident(p.Type) == "service" {
			for _, name := range p.Names {
				if name.Name == ident(expr) {
					return true
				}
			}
		}
	}
	return false
}

func literal(e ast.Expr) string {
	if v, ok := e.(*ast.BasicLit); ok && v.Kind == token.STRING {
		s, _ := strconv.Unquote(v.Value)
		return s
	}
	return ""
}

func pathTemplate(e ast.Expr) string {
	switch expr := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		return literal(expr)
	case *ast.BinaryExpr:
		if expr.Op == token.ADD {
			return pathTemplate(expr.X) + pathTemplate(expr.Y)
		}
	case *ast.SelectorExpr:
		return "{" + expr.Sel.Name + "}"
	case *ast.Ident:
		return "{" + expr.Name + "}"
	}
	return "{动态值}"
}

// 兼容直接字面量、局部常量、按业务分支切换路径的列表请求。
func requestPaths(f *ast.FuncDecl, call *ast.CallExpr) []string {
	method := literal(call.Args[1])
	if sel, ok := call.Args[1].(*ast.SelectorExpr); ok && ident(sel.X) == "http" {
		method = strings.ToUpper(strings.TrimPrefix(sel.Sel.Name, "Method"))
	}
	if method == "" {
		method = "动态方法"
	}
	route := call.Args[2]
	values := []string{}
	collect := func(e ast.Expr) {
		values = append(values, method+" "+pathTemplate(e))
	}
	if key := ident(route); key != "" {
		for node := range ast.Preorder(f.Body) {
			if node.Pos() >= call.Pos() {
				break
			}
			switch n := node.(type) {
			case *ast.AssignStmt:
				for j, lhs := range n.Lhs {
					if ident(lhs) == key && j < len(n.Rhs) {
						collect(n.Rhs[j])
					}
				}
			case *ast.ValueSpec:
				for j, name := range n.Names {
					if name.Name == key && j < len(n.Values) {
						collect(n.Values[j])
					}
				}
			}
		}
	}
	if len(values) == 0 {
		collect(route)
	}
	slices.Sort(values)
	return slices.Compact(values)
}

func code(s string) string {
	if s == "" {
		return "—"
	}
	return "`" + strings.NewReplacer("|", "\\|", "`", "′", "\n", " ").Replace(s) + "`"
}

func (i *index) markdown() string {
	var b strings.Builder
	b.WriteString("# Archery Desktop 客户端与服务端调用索引\n\n")
	fmt.Fprintf(&b, "静态扫描识别到 %d 个 App 导出方法、%d 个 service 接口方法、%d 组 HTTP 方法与候选路径。\n\n",
		len(i.app), len(i.contract), len(i.routes))
	b.WriteString("## 连接入口\n\n")
	for _, entry := range i.entry {
		fmt.Fprintln(&b, "- "+entry)
	}
	b.WriteString("\n## 前端与 Wails\n\n")
	b.WriteString("按名称关联 Vue / TypeScript 的 `api().方法()` 和 Go 的 `App` 导出方法。横线表示未匹配。\n\n")
	b.WriteString("| 方法 | 前端调用位置 | Go 定义 |\n|---|---|---|\n")
	methods := maps.Clone(i.app)
	for name := range i.ui {
		methods[name] = i.app[name]
	}
	for _, name := range slices.Sorted(maps.Keys(methods)) {
		var refs []string
		for _, loc := range i.ui[name] {
			refs = append(refs, code(loc))
		}
		fmt.Fprintf(&b, "| %s | %s | %s |\n", code(name), locations(refs), code(i.app[name]))
	}
	b.WriteString("\n## 从桌面端到在线适配器\n\n")
	b.WriteString("同名接口可以由在线或演示服务实现。调用位置包括后台任务和辅助函数。\n\n")
	b.WriteString("| service 方法 | 接口定义 | 桌面端直接调用 | archery.Client 定义 |\n|---|---|---|---|\n")
	for _, name := range slices.Sorted(maps.Keys(i.contract)) {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", code(name), code(i.contract[name]), locations(i.calls[name]), code(i.client[name]))
	}
	b.WriteString("\n## Archery HTTP 请求\n\n")
	b.WriteString("路径相对配置的站点地址，花括号表示运行时填入的值。分支内给同名变量赋值的路径列为候选，实际请求取决于运行条件。\n\n")
	b.WriteString("| 方法与路径 | 适配器函数及请求位置 |\n|---|---|\n")
	for _, route := range slices.Sorted(maps.Keys(i.routes)) {
		fmt.Fprintf(&b, "| %s | %s |\n", code(route), locations(i.routes[route]))
	}
	b.WriteString("\n## 外部浏览器依赖复核\n\n")
	if len(i.browser) == 0 {
		b.WriteString("扫描范围内未匹配到下述导航标记或提示文案。\n")
	}
	for _, hit := range i.browser {
		fmt.Fprintln(&b, "- "+hit)
	}
	b.WriteString("\n## 分析边界\n\n")
	b.WriteString("扫描 `main.go`、`internal` 的 Go 源码和 `frontend/src` 的 Vue、TypeScript 源码，排除常规测试文件。Go 语法树定位直接调用，HTTP 索引覆盖 `internal/archery` 内的 `request` 与 `api` 封装。前端按文本匹配桥接调用、window.open、location、链接和 BrowserOpenURL。网页提示或链接需人工复核。动态调用、平台条件和实际网络行为需运行验证。\n")
	return b.String()
}

func locations(items []string) string {
	if len(items) == 0 {
		return "—"
	}
	return strings.Join(items, "<br>")
}
