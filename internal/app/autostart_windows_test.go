//go:build windows

package app

import (
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestFormatStartupCommand(t *testing.T) {
	got := formatStartupCommand(`C:\Tools With Space\ntfy-tray.exe`)
	want := `"C:\Tools With Space\ntfy-tray.exe"`
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestUTF16RegBytesRoundtrip(t *testing.T) {
	s := `C:\工具目录\ntfy-tray.exe`
	b, err := encodeUTF16NullBytes(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(b)%2 != 0 || b[len(b)-1] != 0 || b[len(b)-2] != 0 {
		t.Fatalf("UTF16 buffer not null-terminated uint16 array: %x", b)
	}
	if got := decodeUTF16NullBytes(b); got != s {
		t.Fatalf("roundtrip mismatch: got %q want %q", got, s)
	}
}

func TestStartupApprovedEnabled(t *testing.T) {
	if !startupApprovedEnabled(nil) {
		t.Fatal("missing StartupApproved value should mean enabled")
	}
	if !startupApprovedEnabled([]byte{0x02, 0, 0, 0}) {
		t.Fatal("0x02 should mean enabled")
	}
	if startupApprovedEnabled([]byte{0x03, 0, 0, 0}) {
		t.Fatal("0x03 should mean disabled by Task Manager")
	}
}

func TestStartupCommandContainsNoPlainTrailingSpace(t *testing.T) {
	cmd := formatStartupCommand(`D:\apps\ntfy-tray.exe`)
	if strings.HasPrefix(cmd, `"`) == false || strings.HasSuffix(cmd, `"`) == false || strings.Contains(cmd, `" `) {
		t.Fatalf("unexpected startup command format: %q", cmd)
	}
}

// TestRegistryAPIsOnIsolatedTempKey 在 HKCU\Software 下独立的临时测试子键上验证注册表 API 调用与 UTF-16 编解码，
// 不读写真实的 Run 自启动项，测试结束后删除整个临时键。
func TestRegistryAPIsOnIsolatedTempKey(t *testing.T) {
	pDeleteKey := advapi32.NewProc("RegDeleteKeyW")
	subKey := `Software\NtfyTrayUnitTestTemp`
	cleanupSubKey := func() {
		u, err := syscall.UTF16FromString(subKey)
		if err == nil {
			pDeleteKey.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(&u[0])))
		}
	}
	cleanupSubKey() // 清理可能存在的同名残留
	t.Cleanup(cleanupSubKey)

	h, err := createRunKey(subKey, regKeyQueryValue|regKeySetValue)
	if err != nil {
		t.Fatalf("RegCreateKeyExW failed: %v", err)
	}
	origCmd := formatStartupCommand(`C:\Test Space\ntfy-tray.exe`)
	data, err := encodeUTF16NullBytes(origCmd)
	if err != nil {
		t.Fatal(err)
	}
	if err := regWriteValueBytes(h, "sample", regTypeSZ, data); err != nil {
		t.Fatalf("RegSetValueExW failed: %v", err)
	}
	closeRegKey(h)

	h2, err := openRunKey(subKey, regKeyQueryValue|regKeySetValue)
	if err != nil {
		t.Fatalf("RegOpenKeyExW failed: %v", err)
	}
	defer closeRegKey(h2)

	gotData, gotTyp, found, err := regReadValueBytes(h2, "sample")
	if err != nil || !found {
		t.Fatalf("RegQueryValueExW failed: found=%v err=%v", found, err)
	}
	if gotTyp != regTypeSZ {
		t.Fatalf("registry type = %d, want REG_SZ", gotTyp)
	}
	if got := decodeUTF16NullBytes(gotData); got != origCmd {
		t.Fatalf("decoded registry value = %q, want %q", got, origCmd)
	}
	// 同步 StartupApproved 二进制读写验证。
	blob := []byte{0x02, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	if err := regWriteValueBytes(h2, "approved", regTypeBinary, blob); err != nil {
		t.Fatalf("write binary failed: %v", err)
	}
	bdata, btyp, bfound, err := regReadValueBytes(h2, "approved")
	if err != nil || !bfound || btyp != regTypeBinary || !startupApprovedEnabled(bdata) {
		t.Fatalf("binary value mismatch: data=%v typ=%d found=%v err=%v", bdata, btyp, bfound, err)
	}

	if err := regDeleteValue(h2, "sample"); err != nil {
		t.Fatalf("RegDeleteValueW failed: %v", err)
	}
	if _, _, found, err := regReadValueBytes(h2, "sample"); err != nil || found {
		t.Fatalf("value still present after delete: found=%v err=%v", found, err)
	}
	// 删除不存在的值应当视为成功。
	if err := regDeleteValue(h2, "missing"); err != nil {
		t.Fatalf("deleting non-existent value should succeed: %v", err)
	}
}
