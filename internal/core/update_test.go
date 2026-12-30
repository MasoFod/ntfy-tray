package core

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.2.3", "1.2.3", 0},
		{"1.2.10", "1.2.9", 1},
		{"v0.1.0", "v0.2.0", -1},
		{"v1.2.3-rc.1", "v1.2.3", -1},
		{"v1.2.3", "v1.2.3-rc.2", 1},
		{"v1.2.3-rc.2", "v1.2.3-rc.10", -1},
		{"v1.2.3-alpha", "v1.2.3-beta", -1},
		{"1.2", "1.2.0", 0},
	}
	for _, tc := range cases {
		got, err := CompareVersions(tc.a, tc.b)
		if err != nil {
			t.Fatalf("CompareVersions(%q,%q) err: %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Fatalf("CompareVersions(%q,%q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	if _, err := CompareVersions("dev", "1.0.0"); err == nil {
		t.Fatal("dev should fail strict semver comparison")
	}
}

func TestIsUpdateAvailable(t *testing.T) {
	if !IsUpdateAvailable("dev", "v0.1.0") {
		t.Fatal("dev build should allow updating to a release")
	}
	if !IsUpdateAvailable("0.1.0", "v0.2.0") {
		t.Fatal("0.1.0 should update to v0.2.0")
	}
	if IsUpdateAvailable("v0.2.0", "v0.2.0") || IsUpdateAvailable("0.3.0", "v0.2.0") {
		t.Fatal("same or newer local version must not update")
	}
}

func TestFetchLatestRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing User-Agent header")
		}
		switch r.URL.Path {
		case "/ok":
			_, _ = w.Write([]byte(`{"tag_name":"v0.2.0","html_url":"https://example.com/rel","assets":[]}`))
		case "/404":
			w.WriteHeader(http.StatusNotFound)
		case "/403":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()

	rel, err := fetchLatestReleaseFrom(context.Background(), srv.Client(), srv.URL+"/ok")
	if err != nil || rel.TagName != "v0.2.0" {
		t.Fatalf("unexpected rel=%+v err=%v", rel, err)
	}
	if _, err := fetchLatestReleaseFrom(context.Background(), srv.Client(), srv.URL+"/404"); !errors.Is(err, ErrNoRelease) {
		t.Fatalf("expected ErrNoRelease, got %v", err)
	}
	if _, err := fetchLatestReleaseFrom(context.Background(), srv.Client(), srv.URL+"/403"); err == nil || (!strings.Contains(err.Error(), "频率") && !strings.Contains(err.Error(), "rate limit")) {
		t.Fatalf("expected rate-limit error, got %v", err)
	}
	if err := validateTransferURL("http://evil.example.com/a.zip"); err == nil {
		t.Fatal("non-HTTPS external URL must be rejected")
	}
}

func TestSelectUpdateAssetsAndSums(t *testing.T) {
	rel := &ReleaseInfo{
		TagName: "v0.2.0",
		Assets: []ReleaseAsset{
			{Name: "ntfy-tray_v0.2.0_windows_386.zip", BrowserDownloadURL: "https://example.com/386.zip"},
			{Name: "ntfy-tray_v0.2.0_windows_amd64.zip", BrowserDownloadURL: "https://example.com/amd64.zip", Size: 12345},
			{Name: "SHA256SUMS.txt", BrowserDownloadURL: "https://example.com/SHA256SUMS.txt"},
		},
	}
	z, s, err := SelectUpdateAssets(rel, "amd64")
	if err != nil || z.Name != "ntfy-tray_v0.2.0_windows_amd64.zip" || s.Name != "SHA256SUMS.txt" {
		t.Fatalf("amd64 asset selection failed: z=%+v s=%+v err=%v", z, s, err)
	}
	_, _, err = SelectUpdateAssets(&ReleaseInfo{TagName: "v0.2.0", Assets: rel.Assets[:2]}, "amd64")
	if err == nil {
		t.Fatal("missing SHA256SUMS must abort update")
	}

	shaHex := strings.Repeat("ab", 32)
	sums := ParseSHA256Sums(shaHex + " *./ntfy-tray_v0.2.0_windows_amd64.zip\n" + shaHex + "  other.zip\n")
	got, err := ExpectedSHA256(sums, "ntfy-tray_v0.2.0_windows_amd64.zip")
	if err != nil || got != shaHex {
		t.Fatalf("ExpectedSHA256 got=%q err=%v", got, err)
	}
}

func TestDownloadVerifyAndExtractZip(t *testing.T) {
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w, err := zw.Create("ntfy-tray.exe")
	if err != nil {
		t.Fatal(err)
	}
	exePayload := []byte("MZ-fake-exe-payload-for-test")
	_, _ = w.Write(exePayload)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipBytes := zipBuf.Bytes()
	sum := sha256.Sum256(zipBytes)
	sumHex := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	dir := t.TempDir()
	zipPath := filepath.Join(dir, "pkg.zip")
	var progressCalls int
	err = DownloadFile(context.Background(), srv.Client(), srv.URL+"/pkg.zip", zipPath, int64(len(zipBytes)), func(done, total int64) {
		progressCalls++
		if done > total {
			t.Errorf("done %d > total %d", done, total)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if progressCalls == 0 {
		t.Fatal("progress callback never called")
	}
	if err := VerifyFileSHA256(zipPath, sumHex); err != nil {
		t.Fatalf("SHA256 verify failed: %v", err)
	}
	if err := VerifyFileSHA256(zipPath, strings.Repeat("0", 64)); err == nil {
		t.Fatal("corrupted expected hash must fail verification")
	}

	exePath := filepath.Join(dir, "out", "ntfy-tray.exe")
	if err := ExtractExeFromZip(zipPath, exePath, 1<<20); err != nil {
		t.Fatalf("ExtractExeFromZip: %v", err)
	}
	got, err := os.ReadFile(exePath)
	if err != nil || !bytes.Equal(got, exePayload) {
		t.Fatalf("extracted content mismatch: %v", err)
	}
}
