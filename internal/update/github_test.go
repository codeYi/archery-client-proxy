package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

const (
	repo        = "team/archery-desktop"
	apiBase     = "https://api.github.com/repos/" + repo
	firstPage   = apiBase + "/tags?per_page=100&page=1"
	releases    = apiBase + "/releases/tags/"
	windowsFile = "ArcheryDesktop-windows-amd64.exe"
	macFile     = "ArcheryDesktop-macos-universal.dmg"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

type reply struct {
	url    string
	status int
	body   string
}

// 所有请求按顺序核对，防止重试、重定向或意外网络请求绕过断言。
func mockGitHub(t *testing.T, replies ...reply) {
	t.Helper()
	previous := client
	t.Cleanup(func() {
		client = previous
		if len(replies) > 0 {
			t.Errorf("missing request for %s", replies[0].url)
		}
	})
	transport := transportFunc(func(req *http.Request) (*http.Response, error) {
		if len(replies) == 0 || req.URL.String() != replies[0].url || req.Method != http.MethodGet {
			t.Fatalf("unexpected %s %s", req.Method, req.URL)
		}
		if req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			t.Fatal("unexpected credentials on public request")
		}
		r := replies[0]
		replies = replies[1:]
		return &http.Response{
			Request: req, StatusCode: r.status, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader(r.body)), ContentLength: -1,
		}, nil
	})
	client = &http.Client{Transport: transport, CheckRedirect: allowAssetRedirect}
}

func TestBuildIdentity(t *testing.T) {
	for _, tag := range []string{"1.2.3", "v1.2", "v00.2.3", "v1.2.3-rc1", "v1.2.3+build", "v65536.0.0", "v1.1.-2"} {
		if _, ok := versionCode(tag); ok {
			t.Errorf("accepted invalid tag %q", tag)
		}
	}
	for _, tag := range []string{"v0.0.0", "v65535.65535.65535"} {
		if _, ok := versionCode(tag); !ok {
			t.Errorf("rejected valid tag %q", tag)
		}
	}
	for _, invalid := range []string{"https://github.com/a/b", "a/..", "a/.", "/b", "a/b/c", "a/b?x", "a/b%2fc", "-a/b", "a /b"} {
		if validRepo(invalid) {
			t.Errorf("accepted invalid repository %q", invalid)
		}
	}
	for _, invalid := range []string{"{", "{}", `{"info":{"productVersion":"v1.2.3"}}`, `{"info":{"productVersion":"1.2.3"},"updateRepository":"a/.."}`} {
		if _, err := ParseBuild([]byte(invalid)); err == nil {
			t.Errorf("accepted invalid build %s", invalid)
		}
	}
	local, err := ParseBuild([]byte(`{"info":{"productVersion":"0.3.3"}}`))
	if err != nil || local != (Build{Version: "0.3.3"}) {
		t.Fatalf("local build: %+v, %v", local, err)
	}
	build, err := ParseBuild([]byte(`{"info":{"productVersion":"0.3.3"},"updateRepository":"team/archery-desktop"}`))
	if err != nil || build != (Build{Version: "0.3.3", Repository: repo}) {
		t.Fatalf("release build: %+v, %v", build, err)
	}
	mockGitHub(t)
	if _, err := build.Check(t.Context(), "other/archery-desktop"); err == nil {
		t.Error("overrode pinned repository")
	}
}

func TestRenamedRepositoryUsesPinnedID(t *testing.T) {
	build, err := ParseBuild([]byte(`{"info":{"productVersion":"0.1.0"},"updateRepository":"team/old","updateRepositoryId":1234}`))
	if err != nil || build.RepositoryID != 1234 {
		t.Fatal("missing repository ID", err)
	}
	const api = "https://api.github.com/repositories/1234"
	const release = `{"tag_name":"v0.1.1","html_url":"https://github.com/team/new/releases/tag/v0.1.1","assets":[
		{"name":"SHA256SUMS","size":200,"state":"uploaded"},
		{"name":"ArcheryDesktop-macos-universal.dmg","size":1234,"state":"uploaded"}]}`
	tags := reply{api + "/tags?per_page=100&page=1", 200, `[{"name":"v0.1.1"}]`}
	mockGitHub(t, tags, reply{api + "/releases/tags/v0.1.1", 200, release},
		tags, reply{api + "/releases/tags/v0.1.1", 200, strings.Replace(release, "github.com/", "other.example/", 1)})
	result, err := build.check(t.Context(), build.Repository, macFile)
	if err != nil || !result.Ready || result.repository != "team/new" {
		t.Fatalf("renamed repository: %+v %v", result, err)
	}
	if _, err = build.check(t.Context(), build.Repository, macFile); !errors.Is(err, errInvalid) {
		t.Fatal("accepted non-GitHub URL", err)
	}
}

func TestPlatformFile(t *testing.T) {
	for _, test := range []struct{ os, arch, file string }{
		{"darwin", "amd64", macFile}, {"darwin", "arm64", macFile},
		{"windows", "amd64", windowsFile}, {"windows", "arm64", ""}, {"linux", "amd64", ""},
	} {
		if file := platformFile(test.os, test.arch); file != test.file {
			t.Errorf("%s/%s: got %q, want %q", test.os, test.arch, file, test.file)
		}
	}
}

func TestCheckNewestReadyAcrossPages(t *testing.T) {
	first := make([]tagInfo, 100)
	for j := range first {
		first[j].Name = fmt.Sprintf("v0.1.%d", j)
	}
	first[0].Name = "v0.3.9"
	page, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	mockGitHub(t,
		reply{firstPage, 200, string(page)},
		reply{apiBase + "/tags?per_page=100&page=2", 200, `[{"name":"v0.3.10"},{"name":"v0.3.12"},{"name":"v0.3.11"},{"name":"v1.0.0-beta"},{"name":"v1.0.0"}]`},
		reply{releases + "v1.0.0", 404, ""},
		reply{releases + "v0.3.12", 200, `{"tag_name":"v0.3.12","prerelease":true}`},
		reply{releases + "v0.3.11", 200, `{"tag_name":"v0.3.11","draft":true}`},
		reply{releases + "v0.3.10", 200, `{"tag_name":"v0.3.10","assets":[
			{"name":"SHA256SUMS","state":"uploaded","size":200},
			{"name":"ArcheryDesktop-macos-universal.dmg","state":"uploaded","size":100},
			{"name":"ArcheryDesktop-windows-amd64.exe","state":"uploaded","size":42,"digest":"sha256:` + strings.Repeat("a", 64) + `"}
		]}`},
	)
	got, err := (Build{Version: "0.3.3"}).check(t.Context(), repo, windowsFile)
	if err != nil || !got.Ready || got.Tag != "v0.3.10" || got.Size != 42 ||
		got.File != windowsFile || got.digest != "sha256:"+strings.Repeat("a", 64) || got.repository != repo {
		t.Fatalf("release: %+v, %v", got, err)
	}
}

func TestCheckUnpublishedAndCurrent(t *testing.T) {
	build := Build{Version: "0.3.3"}
	mockGitHub(t,
		reply{firstPage, 200, `[{"name":"v1.0.0"},{"name":"v0.3.4"}]`},
		reply{releases + "v1.0.0", 404, ""},
		reply{releases + "v0.3.4", 404, ""},
		reply{firstPage, 200, `[{"name":"v0.3.3"},{"name":"v0.3.2"},{"name":"v1.0.0-rc.1"}]`},
	)
	pending, err := build.check(t.Context(), repo, macFile)
	if err != nil || pending.Ready || pending.Tag != "v1.0.0" {
		t.Fatalf("pending release: %+v, %v", pending, err)
	}
	current, err := build.check(t.Context(), repo, macFile)
	if err != nil || current.Ready || current.Tag != "" {
		t.Fatalf("current build: %+v, %v", current, err)
	}
}

func TestTagErrorsDoNotReportCurrent(t *testing.T) {
	for _, r := range []reply{
		{firstPage, 404, ""}, {firstPage, 429, ""}, {firstPage, 503, ""},
		{firstPage, 200, "null"}, {firstPage, 200, strings.Repeat(" ", 1<<20) + "[]"},
	} {
		t.Run(fmt.Sprintf("status_%d", r.status), func(t *testing.T) {
			mockGitHub(t, r)
			if _, err := (Build{Version: "0.3.3"}).check(t.Context(), repo, macFile); err == nil {
				t.Fatal("reported up-to-date after an invalid response")
			}
		})
	}
}

func TestCheckLimitsReleaseLookups(t *testing.T) {
	var tags []string
	var replies []reply
	for patch := 11; patch > 0; patch-- {
		tag := fmt.Sprintf("v1.0.%d", patch)
		tags = append(tags, `{"name":"`+tag+`"}`)
		if patch > 1 {
			replies = append(replies, reply{releases + tag, 404, ""})
		}
	}
	page := reply{firstPage, 200, "[" + strings.Join(tags, ",") + "]"}
	mockGitHub(t, append([]reply{page}, replies...)...)
	pending, err := (Build{Version: "0.3.3"}).check(t.Context(), repo, macFile)
	if err != nil || pending.Ready || pending.Tag != "v1.0.11" {
		t.Fatalf("pending release: %+v, %v", pending, err)
	}
}

func TestReleaseValidation(t *testing.T) {
	const file = `{"name":"ArcheryDesktop-macos-universal.dmg","size":1024,"state":"uploaded"}`
	const sums = `{"name":"SHA256SUMS","size":200,"state":"uploaded"}`
	const release = `{"tag_name":"v1.0.0","assets":[`
	for _, tc := range []struct {
		name, body string
		invalid    bool
	}{
		{"invalid json", "{", true},
		{"wrong tag", `{"tag_name":"v9.9.9"}`, true},
		{"missing checksum", release + file + "]}", false},
		{"missing build", release + sums + "]}", false},
		{"large checksum", release + file + "," + strings.Replace(sums, "200", "16385", 1) + "]}", false},
		{"incomplete upload", release + strings.Replace(file, "uploaded", "open", 1) + "," + sums + "]}", false},
		{"large build", release + strings.Replace(file, "1024", "268435457", 1) + "," + sums + "]}", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mockGitHub(t, reply{firstPage, 200, `[{"name":"v1.0.0"}]`}, reply{releases + "v1.0.0", 200, tc.body})
			got, err := (Build{Version: "0.3.3"}).check(t.Context(), repo, macFile)
			if got.Ready || (tc.invalid && !errors.Is(err, errInvalid)) || (!tc.invalid && (err != nil || got.Tag != "v1.0.0")) {
				t.Fatalf("release: %+v, %v", got, err)
			}
		})
	}
}

func TestAssetRedirect(t *testing.T) {
	request := func(address string) *http.Request {
		req, err := http.NewRequest(http.MethodGet, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		return req
	}
	source := request("https://github.com/team/repo/releases/download/v1.0.0/file.exe")
	target := request("https://release-assets.githubusercontent.com/download")
	if err := allowAssetRedirect(target, []*http.Request{source}); err != nil {
		t.Fatal(err)
	}
	for _, dest := range []string{
		"http://objects.githubusercontent.com/f", "https://objects.githubusercontent.com.evil.example/f",
		"https://a@objects.githubusercontent.com/f", "https://objects.githubusercontent.com:8443/f",
	} {
		if err := allowAssetRedirect(request(dest), []*http.Request{source}); err == nil {
			t.Errorf("accepted redirect to %s", dest)
		}
	}
	for _, via := range [][]*http.Request{{request(firstPage)}, {source, target, target, target}} {
		if err := allowAssetRedirect(target, via); err == nil {
			t.Error("accepted API redirect or excessive redirect chain")
		}
	}
}
