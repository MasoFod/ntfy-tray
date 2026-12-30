package core

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

// 更新发布仓库信息（对应 release.yml 上传的 ZIP 命名规则）。
const (
	updateOwner = "MasoFod"
	updateRepo  = "ntfy-tray"
	maxZipBytes = 256 << 20 // 256 MB
)

// localizedError 使哨兵错误在保持 errors.Is 可比较的同时按当前语言返回描述。
type localizedError string

func (e localizedError) Error() string { return i18n.T(string(e)) }

// ErrNoRelease 表示仓库尚未发布任何正式 Release（GitHub API 返回 404）。
var ErrNoRelease error = localizedError("core.err_no_release")

// ReleaseAsset 是 GitHub Release 中的单个附件。
type ReleaseAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

// ReleaseInfo 是从 GitHub Releases API 读取的版本信息。
type ReleaseInfo struct {
	TagName    string         `json:"tag_name"`
	Name       string         `json:"name"`
	HTMLURL    string         `json:"html_url"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []ReleaseAsset `json:"assets"`
}

func latestReleaseAPIURL() string {
	return fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", updateOwner, updateRepo)
}

func newSecureHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New(i18n.T("core.err_too_many_redirects"))
			}
			return validateTransferURL(req.URL.String())
		},
	}
}

// validateTransferURL 强制更新相关网络请求使用 HTTPS（仅允许回环地址的 HTTP 便于本地测试）。
func validateTransferURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf(i18n.T("core.err_invalid_download_url"), raw)
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		if strings.EqualFold(host, "localhost") {
			return nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	return fmt.Errorf(i18n.T("core.err_https_only"), u.Scheme)
}

func userAgentHeader() string {
	v := strings.TrimSpace(Version)
	if v == "" {
		v = "dev"
	}
	return "ntfy-tray/" + v
}

// FetchLatestRelease 从 GitHub Releases 查询仓库最新的正式版本（非草稿、非预发布）。
func FetchLatestRelease(ctx context.Context, client *http.Client) (*ReleaseInfo, error) {
	return fetchLatestReleaseFrom(ctx, client, latestReleaseAPIURL())
}

func fetchLatestReleaseFrom(ctx context.Context, client *http.Client, apiURL string) (*ReleaseInfo, error) {
	if err := validateTransferURL(apiURL); err != nil {
		return nil, err
	}
	if client == nil {
		client = newSecureHTTPClient(15 * time.Second)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", userAgentHeader())

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf(i18n.T("core.err_github_connect"), err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, ErrNoRelease
	case http.StatusForbidden, http.StatusTooManyRequests:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return nil, errors.New(i18n.T("core.err_github_rate_limit"))
		}
		return nil, fmt.Errorf(i18n.T("core.err_github_forbidden"), resp.StatusCode)
	default:
		return nil, fmt.Errorf(i18n.T("core.err_github_http"), resp.StatusCode)
	}

	var rel ReleaseInfo
	dec := json.NewDecoder(io.LimitReader(resp.Body, 8<<20))
	if err := dec.Decode(&rel); err != nil {
		return nil, fmt.Errorf(i18n.T("core.err_release_parse"), err)
	}
	if strings.TrimSpace(rel.TagName) == "" {
		return nil, errors.New(i18n.T("core.err_release_no_tag"))
	}
	if strings.TrimSpace(rel.HTMLURL) == "" {
		rel.HTMLURL = fmt.Sprintf("https://github.com/%s/%s/releases", updateOwner, updateRepo)
	}
	return &rel, nil
}

func splitVersionParts(v string) (coreNums []int, pre string, hasPre bool, err error) {
	s := strings.TrimSpace(v)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "v"), "V")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
		hasPre = true
		if pre == "" {
			return nil, "", false, fmt.Errorf(i18n.T("core.err_prerelease_invalid"), v)
		}
	}
	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return nil, "", false, fmt.Errorf(i18n.T("core.err_version_parse"), v)
	}
	for _, p := range parts {
		if p == "" {
			return nil, "", false, fmt.Errorf(i18n.T("core.err_version_parse"), v)
		}
		n, convErr := strconv.Atoi(p)
		if convErr != nil || n < 0 {
			return nil, "", false, fmt.Errorf(i18n.T("core.err_version_parse"), v)
		}
		coreNums = append(coreNums, n)
	}
	return coreNums, pre, hasPre, nil
}

func comparePrerelease(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		if i >= len(pa) {
			return -1
		}
		if i >= len(pb) {
			return 1
		}
		sa, sb := pa[i], pb[i]
		na, ea := strconv.Atoi(sa)
		nb, eb := strconv.Atoi(sb)
		switch {
		case ea == nil && eb == nil:
			if na != nb {
				if na < nb {
					return -1
				}
				return 1
			}
		case ea == nil && eb != nil:
			return -1 // 数字标识符优先级低于字母标识符
		case ea != nil && eb == nil:
			return 1
		default:
			if sa != sb {
				if sa < sb {
					return -1
				}
				return 1
			}
		}
	}
	return 0
}

// CompareVersions 比较两个语义化版本号（支持 v 前缀与预发布后缀），a<b 返回 -1，相等返回 0，a>b 返回 1。
func CompareVersions(a, b string) (int, error) {
	an, apre, ahas, err := splitVersionParts(a)
	if err != nil {
		return 0, err
	}
	bn, bpre, bhas, err := splitVersionParts(b)
	if err != nil {
		return 0, err
	}
	n := len(an)
	if len(bn) > n {
		n = len(bn)
	}
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(an) {
			av = an[i]
		}
		if i < len(bn) {
			bv = bn[i]
		}
		if av != bv {
			if av < bv {
				return -1, nil
			}
			return 1, nil
		}
	}
	if ahas != bhas {
		if ahas {
			return -1, nil // 预发布版早于同数字正式版
		}
		return 1, nil
	}
	if !ahas {
		return 0, nil
	}
	return comparePrerelease(apre, bpre), nil
}

// IsUpdateAvailable 判断给定 Release 是否值得安装。
// 开发构建（"dev"）允许更新到最新正式版；正式版本按语义化版本号比较，仅在远程更新时返回 true。
func IsUpdateAvailable(currentVersion, latestTag string) bool {
	cur := strings.TrimSpace(currentVersion)
	if cur == "" || strings.EqualFold(cur, "dev") || strings.HasPrefix(strings.ToLower(cur), "0.0.0-dev") {
		return strings.TrimSpace(latestTag) != ""
	}
	cmp, err := CompareVersions(cur, latestTag)
	if err != nil {
		return false
	}
	return cmp < 0
}

// SelectUpdateAssets 按当前运行架构（如 amd64 / 386）选择发布包 ZIP 与 SHA256SUMS 校验文件。
func SelectUpdateAssets(rel *ReleaseInfo, goarch string) (zipAsset, sumsAsset *ReleaseAsset, err error) {
	if rel == nil {
		return nil, nil, errors.New(i18n.T("core.err_release_nil"))
	}
	wantZip := fmt.Sprintf("ntfy-tray_%s_windows_%s.zip", rel.TagName, goarch)
	archToken := "windows_" + goarch
	for i := range rel.Assets {
		a := &rel.Assets[i]
		if a.Name == wantZip {
			z := *a
			zipAsset = &z
			break
		}
	}
	if zipAsset == nil {
		for i := range rel.Assets {
			a := &rel.Assets[i]
			if strings.HasSuffix(strings.ToLower(a.Name), ".zip") && strings.Contains(a.Name, archToken) {
				z := *a
				zipAsset = &z
				break
			}
		}
	}
	if zipAsset == nil {
		return nil, nil, fmt.Errorf(i18n.T("core.err_no_asset_arch"), goarch)
	}

	for i := range rel.Assets {
		a := &rel.Assets[i]
		if a.Name == "SHA256SUMS.txt" || a.Name == zipAsset.Name+".sha256" {
			s := *a
			sumsAsset = &s
			if a.Name == "SHA256SUMS.txt" {
				return zipAsset, sumsAsset, nil
			}
		}
	}
	return nil, nil, errors.New(i18n.T("core.err_no_sums"))
}

func isSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// ParseSHA256Sums 解析 sha256sum 格式文本（每行 "<64位哈希>  <文件名>"，兼容 "*文件名" 与单独哈希）。
func ParseSHA256Sums(content string) map[string]string {
	out := make(map[string]string)
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		h := strings.ToLower(fields[0])
		if !isSHA256Hex(h) {
			continue
		}
		if len(fields) == 1 {
			out["*"] = h
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = filepath.ToSlash(name)
		out[name] = h
		base := path.Base(name)
		if _, exists := out[base]; !exists {
			out[base] = h
		}
	}
	return out
}

// ExpectedSHA256 从校验表中查找指定文件名的期望 SHA256 哈希。
func ExpectedSHA256(sums map[string]string, filename string) (string, error) {
	candidates := []string{filename, "./" + filename, strings.TrimPrefix(filename, "./"), path.Base(filename)}
	for _, k := range candidates {
		if h, ok := sums[k]; ok && h != "" {
			return h, nil
		}
	}
	if h, ok := sums["*"]; ok && h != "" {
		return h, nil
	}
	return "", fmt.Errorf(i18n.T("core.err_sum_not_found"), filename)
}

// VerifyFileSHA256 校验文件 SHA256 是否与期望值一致（常量时间比较）。
func VerifyFileSHA256(filePath, expectedHex string) error {
	want, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(expectedHex)))
	if err != nil || len(want) != sha256.Size {
		return errors.New(i18n.T("core.err_sum_format"))
	}
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(h.Sum(nil), want) != 1 {
		return errors.New(i18n.T("core.err_sum_mismatch"))
	}
	return nil
}

func applyAuthOrUA(req *http.Request) {
	req.Header.Set("User-Agent", userAgentHeader())
}

// DownloadBytes 下载小文件到内存（如 SHA256SUMS.txt），限制最大字节数。
func DownloadBytes(ctx context.Context, client *http.Client, rawURL string, maxBytes int64) ([]byte, error) {
	if err := validateTransferURL(rawURL); err != nil {
		return nil, err
	}
	if client == nil {
		client = newSecureHTTPClient(60 * time.Second)
	}
	if maxBytes <= 0 {
		maxBytes = 4 << 20
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	applyAuthOrUA(req)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(i18n.T("core.err_download_sums_http"), resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New(i18n.T("core.err_download_too_large"))
	}
	return data, nil
}

// DownloadFile 将 URL 内容流式下载到 dstPath（先写 .part 临时文件，成功后原子重命名）。
// 若 expectedSize > 0，同时核对下载字节数；progress 非空时按字节进度回调。
func DownloadFile(ctx context.Context, client *http.Client, rawURL, dstPath string, expectedSize int64, progress func(done, total int64)) error {
	if err := validateTransferURL(rawURL); err != nil {
		return err
	}
	if client == nil {
		client = newSecureHTTPClient(10 * time.Minute)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	applyAuthOrUA(req)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf(i18n.T("core.err_download_zip_http"), resp.StatusCode)
	}

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	tmpPath := dstPath + ".part"
	_ = os.Remove(tmpPath)
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		_ = out.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	total := expectedSize
	if total <= 0 {
		total = resp.ContentLength
	}
	var done int64
	buf := make([]byte, 64*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			if maxZipBytes > 0 && done > maxZipBytes {
				return errors.New(i18n.T("core.err_download_max_size"))
			}
			if progress != nil {
				progress(done, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if expectedSize > 0 && done != expectedSize {
		return fmt.Errorf(i18n.T("core.err_download_incomplete"), done, expectedSize)
	}
	if err := out.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ExtractExeFromZip 从 ZIP 包中提取 ntfy-tray.exe（找不到同名项时提取唯一的 .exe 项）到 dstPath。
func ExtractExeFromZip(zipPath, dstPath string, maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = maxZipBytes
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf(i18n.T("core.err_zip_open"), err)
	}
	defer zr.Close()

	var chosen *zip.File
	var singleExe *zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := path.Base(filepath.ToSlash(f.Name))
		if strings.EqualFold(name, "ntfy-tray.exe") {
			chosen = f
			break
		}
		if strings.HasSuffix(strings.ToLower(name), ".exe") {
			singleExe = f
		}
	}
	if chosen == nil {
		chosen = singleExe
	}
	if chosen == nil {
		return errors.New(i18n.T("core.err_exe_not_found"))
	}
	if chosen.UncompressedSize64 == 0 || chosen.UncompressedSize64 > uint64(maxBytes) {
		return errors.New(i18n.T("core.err_exe_bad_size"))
	}
	rc, err := chosen.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	tmpPath := dstPath + ".extracting"
	_ = os.Remove(tmpPath)
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	n, err := io.Copy(out, io.LimitReader(rc, maxBytes+1))
	closeErr := out.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if err != nil {
			return err
		}
		return closeErr
	}
	if n > maxBytes {
		_ = os.Remove(tmpPath)
		return errors.New(i18n.T("core.err_exe_too_large"))
	}
	if err := os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}
