//go:build windows

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/assets"
	"github.com/MasoFod/ntfy-tray/internal/core"
)

func TestToastIdentityStructLayoutsAndPath(t *testing.T) {
	if sz := unsafe.Sizeof(propertyKey{}); sz != 20 {
		t.Fatalf("PROPERTYKEY size = %d, want 20 (GUID 16 + DWORD 4)", sz)
	}
	pv := propVariantStr{}
	if off := unsafe.Offsetof(pv.p); off != 8 {
		t.Fatalf("PROPVARIANT pointer offset = %d, want 8 (VT_LPWSTR alignment on x64)", off)
	}

	p := toastShortcutPath(`C:\Users\test\AppData\Roaming`)
	if !strings.HasSuffix(p, `Start Menu\Programs\ntfy-tray.lnk`) {
		t.Fatalf("unexpected shortcut path: %s", p)
	}
}

func TestEnsureToastIdentityExistingShortcutOverwrite(t *testing.T) {
	tmp := t.TempDir()
	cfgDir := filepath.Join(tmp, "Roaming")
	appDataDir := filepath.Join(tmp, "NtfyTrayData")

	// First write: shortcut does not exist yet
	logo1, err := ensureToastIdentityForPaths(`D:\app\v1\ntfy-tray.exe`, cfgDir, appDataDir)
	if err != nil {
		t.Fatalf("first ensure failed: %v", err)
	}
	lnkPath := toastShortcutPath(cfgDir)
	got, ok := readShortcutTarget(lnkPath)
	if !ok || !strings.EqualFold(got, `D:\app\v1\ntfy-tray.exe`) {
		t.Fatalf("after first write target = %q (ok=%v)", got, ok)
	}
	if b, err := os.ReadFile(logo1); err != nil || len(b) != len(assets.IconPNG) {
		t.Fatalf("logo PNG missing or wrong size: err=%v", err)
	}

	// Second write: shortcut ALREADY exists (previously failed due to Load handle held during Save)
	_, err = ensureToastIdentityForPaths(`D:\app\v2\ntfy-tray.exe`, cfgDir, appDataDir)
	if err != nil {
		t.Fatalf("overwrite of existing shortcut failed: %v", err)
	}
	got, ok = readShortcutTarget(lnkPath)
	if !ok || !strings.EqualFold(got, `D:\app\v2\ntfy-tray.exe`) {
		t.Fatalf("after overwrite target = %q, want D:\\app\\v2\\ntfy-tray.exe", got)
	}
}

func TestBuildToastXMLIncludesLogoAndEscapes(t *testing.T) {
	xmlWithLogo := buildToastXML("标题<1>", "正文&内容", "ntfy-tray", `C:\Data\icon.png`)
	if !strings.Contains(xmlWithLogo, `<image placement="appLogoOverride" hint-crop="none" src="C:\Data\icon.png"/>`) {
		t.Fatalf("missing appLogoOverride image: %s", xmlWithLogo)
	}
	if !strings.Contains(xmlWithLogo, "标题&lt;1&gt;") || !strings.Contains(xmlWithLogo, "正文&amp;内容") {
		t.Fatalf("xml escaping broken: %s", xmlWithLogo)
	}

	xmlNoLogo := buildToastXML("", "", "", "")
	if strings.Contains(xmlNoLogo, "<image") || !strings.Contains(xmlNoLogo, core.AppName) {
		t.Fatalf("unexpected no-logo xml: %s", xmlNoLogo)
	}
}
