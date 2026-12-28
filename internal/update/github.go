// Package update 只读取公开 GitHub 标签和发布附件，与 Archery 登录会话隔离。
package update

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Build struct {
	Version      string `json:"version"`
	Repository   string `json:"repository"`
	RepositoryID uint64 `json:"-"`
}

type Result struct {
	Tag        string `json:"tag"`
	Ready      bool   `json:"ready"`
	File       string `json:"file"`
	Size       int64  `json:"size"`
	repository string
	digest     string
}

var (
	repoPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?/[A-Za-z0-9_.-]{1,100}$`)
	tagPattern  = regexp.MustCompile(`^v(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})\.(0|[1-9][0-9]{0,4})$`)
	errMissing  = errors.New("找不到公开仓库或发布文件，请检查仓库名和访问权限")
	errInvalid  = errors.New("GitHub 返回的版本信息无效")
	errNetwork  = errors.New("无法连接 GitHub，请检查网络后重试")
	client      = &http.Client{CheckRedirect: allowAssetRedirect}
)

func validRepo(s string) bool {
	return repoPattern.MatchString(s) && !strings.HasSuffix(s, "/.") && !strings.HasSuffix(s, "/..")
}

// 三段无前导零的 16 位版本号与 Windows 文件版本的约束一致。
func versionCode(tag string) (uint64, bool) {
	parts := tagPattern.FindStringSubmatch(tag)
	if parts == nil {
		return 0, false
	}
	var code uint64
	for _, part := range parts[1:] {
		n, err := strconv.ParseUint(part, 10, 16)
		if err != nil {
			return 0, false
		}
		code = (code << 16) | n
	}
	return code, true
}

func ParseBuild(data []byte) (Build, error) {
	var config struct {
		Info               struct{ ProductVersion string } `json:"info"`
		UpdateRepository   string                          `json:"updateRepository"`
		UpdateRepositoryID uint64                          `json:"updateRepositoryId"`
	}
	if json.Unmarshal(data, &config) != nil {
		return Build{}, errors.New("无法解析 wails.json")
	}
	b := Build{Version: config.Info.ProductVersion, Repository: config.UpdateRepository, RepositoryID: config.UpdateRepositoryID}
	if b.RepositoryID != 0 && b.Repository == "" {
		return Build{}, errors.New("缺少 GitHub 仓库名")
	}
	if _, ok := versionCode("v" + b.Version); !ok || (b.Repository != "" && !validRepo(b.Repository)) {
		return Build{}, errors.New("请检查版本号和 GitHub 更新仓库")
	}
	return b, nil
}

func allowAssetRedirect(req *http.Request, via []*http.Request) error {
	// API 重定向可能表示仓库已移交。只允许文件下载跳到 GitHub 的附件存储。
	if len(via) >= 4 || via[0].URL.Host != "github.com" || req.URL.Scheme != "https" || req.URL.User != nil {
		return errInvalid
	}
	switch req.URL.Host {
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com", "github-releases.githubusercontent.com":
		return nil
	}
	return errInvalid
}

func get(ctx context.Context, address, byteRange string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errInvalid
	}
	req.Header.Set("User-Agent", "ArcheryDesktop-Updater")
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
		req.Header.Set("Accept-Encoding", "identity")
	}
	if req.URL.Host == "api.github.com" {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errInvalid) {
			return nil, errInvalid
		}
		return nil, errNetwork
	}
	if resp.StatusCode == http.StatusOK || (byteRange != "" && resp.StatusCode == http.StatusPartialContent) {
		return resp, nil
	}
	resp.Body.Close()
	if byteRange != "" && resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		return nil, errNoRanges
	}
	if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode >= 500 {
		return nil, fmt.Errorf("%w（HTTP %d）", errNetwork, resp.StatusCode)
	}
	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, errMissing
	case http.StatusTooManyRequests, http.StatusForbidden:
		return nil, errors.New("GitHub 限制了访问，请稍后再试")
	default:
		return nil, fmt.Errorf("GitHub 请求失败（HTTP %d）", resp.StatusCode)
	}
}

func read(ctx context.Context, address string, limit int64) ([]byte, error) {
	resp, err := get(ctx, address, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, errNetwork
	}
	if int64(len(data)) > limit {
		return nil, errInvalid
	}
	return data, nil
}

func platformFile(osName, arch string) string {
	switch {
	case osName == "darwin" && (arch == "amd64" || arch == "arm64"):
		return "ArcheryDesktop-macos-universal.dmg"
	case osName == "windows" && arch == "amd64":
		return "ArcheryDesktop-windows-amd64.exe"
	}
	return ""
}

type tagInfo struct {
	Name string
	code uint64
}

func newerTags(ctx context.Context, api string, current uint64) ([]tagInfo, error) {
	var newer []tagInfo
	for page := 1; page <= 10; page++ {
		data, err := read(ctx, fmt.Sprintf("%s/tags?per_page=100&page=%d", api, page), 1<<20)
		if err != nil {
			return nil, err
		}
		var tags []tagInfo
		if json.Unmarshal(data, &tags) != nil || tags == nil {
			return nil, errInvalid
		}
		for _, tag := range tags {
			code, ok := versionCode(tag.Name)
			if ok && code > current {
				tag.code = code
				newer = append(newer, tag)
			}
		}
		if len(tags) < 100 {
			slices.SortFunc(newer, func(a, b tagInfo) int { return cmp.Compare(b.code, a.code) })
			return newer, nil
		}
	}
	return nil, errors.New("仓库标签过多，无法完整核对版本")
}

func (b Build) Check(ctx context.Context, repo string) (Result, error) {
	return b.check(ctx, repo, platformFile(runtime.GOOS, runtime.GOARCH))
}

func (b Build) check(ctx context.Context, repo, file string) (Result, error) {
	if !validRepo(repo) || (b.Repository != "" && b.Repository != repo) {
		return Result{}, errors.New("请填写 GitHub 公开仓库，格式为 owner/repo")
	}
	current, ok := versionCode("v" + b.Version)
	if !ok {
		return Result{}, errInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	api := "https://api.github.com/repos/" + repo
	// GitHub 更名后会重定向旧的名称。用稳定 ID 固定来源，避免旧名被其他仓库复用。
	if b.RepositoryID != 0 {
		api = "https://api.github.com/repositories/" + strconv.FormatUint(b.RepositoryID, 10)
	}
	tags, err := newerTags(ctx, api, current)
	if err != nil {
		return Result{}, err
	}
	// 新标签可能尚在构建，优先提供已经发布的最高版本。
	var pending Result
	for _, tag := range tags[:min(10, len(tags))] {
		candidate := Result{Tag: tag.Name, File: file, repository: repo}
		data, err := read(ctx, api+"/releases/tags/"+tag.Name, 2<<20)
		if errors.Is(err, errMissing) {
			if pending.Tag == "" {
				pending = candidate
			}
			continue
		}
		if err != nil {
			return Result{}, err
		}
		var release struct {
			Tag               string `json:"tag_name"`
			HTMLURL           string `json:"html_url"`
			Draft, Prerelease bool
			Assets            []struct {
				Name, State, Digest string
				Size                int64
			}
		}
		if json.Unmarshal(data, &release) != nil || release.Tag != tag.Name {
			return Result{}, errInvalid
		}
		if release.Draft || release.Prerelease {
			continue
		}
		if b.RepositoryID != 0 {
			path, onGitHub := strings.CutPrefix(release.HTMLURL, "https://github.com/")
			canonical, exactTag := strings.CutSuffix(path, "/releases/tag/"+tag.Name)
			if !onGitHub || !exactTag || !validRepo(canonical) {
				return Result{}, errInvalid
			}
			candidate.repository = canonical
		}
		var sums bool
		for _, a := range release.Assets {
			if a.State != "uploaded" || a.Size <= 0 {
				continue
			}
			switch a.Name {
			case "SHA256SUMS":
				sums = a.Size <= 16<<10
			case file:
				if a.Size > 256<<20 {
					return Result{}, errInvalid
				}
				candidate.Size = a.Size
				candidate.digest = a.Digest
			}
		}
		candidate.Ready = file != "" && sums && candidate.Size > 0
		if candidate.Ready {
			return candidate, nil
		}
		if pending.Tag == "" {
			pending = candidate
		}
	}
	if pending.Tag == "" && len(tags) > 10 {
		return Result{}, errors.New("暂时无法核对全部候选版本，请稍后再试")
	}
	return pending, nil
}
