package main

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestInspectIndexesSourceWithoutBuildDependencies(t *testing.T) {
	src := fstest.MapFS{
		"main.go":                   {Data: []byte("package main\nfunc main() { wails.Run(options.App{Bind: []any{app}}) }")},
		"frontend/src/view.vue":     {Data: []byte("<script>\napi()\n  .Query()\nwindow.open(url)\n</script>")},
		"frontend/src/view.test.ts": {Data: []byte("api().TestOnly()")},
		"internal/app.go": {Data: []byte(`package desktop
type service interface { Query() }
func (a *App) Query() { c.api.Query() }
func (a *App) private() {}
`)},
		"internal/archery/client.go": {Data: []byte(`package archery
func (c *Client) Query() {
	const sql = "query/"
	s.api(ctx, http.MethodPost, sql, nil, nil)
	route := "a/"
	if flag { route = "b/" }
	s.request(ctx, http.MethodGet, route, nil)
	s.request(ctx, "GET", "queryapplydetail/" + row.ApplyID + "/", nil)
}
`)},
		"internal/archery/client_test.go": {Data: []byte("skip invalid test source")},
	}
	report, err := inspect(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"main.go:2", "frontend/src/view.vue:2", "frontend/src/view.vue:4",
		"internal/app.go:2", "internal/app.go:3", "internal/archery/client.go:2",
		"POST query/", "GET a/", "GET b/", "GET queryapplydetail/{ApplyID}/",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("missing %q in report", want)
		}
	}
	if strings.Contains(report, "private") || strings.Contains(report, "TestOnly") {
		t.Fatal("indexed a private method or test fixture")
	}
}
