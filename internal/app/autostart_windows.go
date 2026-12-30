//go:build windows

package app

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/core"
	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

var (
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	pRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	pRegCreateKeyExW  = advapi32.NewProc("RegCreateKeyExW")
	pRegCloseKey      = advapi32.NewProc("RegCloseKey")
	pRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	pRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
	pRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
)

const (
	hkeyCurrentUser uintptr = 0x80000001

	regKeyQueryValue uint32 = 0x0001
	regKeySetValue   uint32 = 0x0002

	regTypeSZ       uint32 = 1
	regTypeExpandSZ uint32 = 2
	regTypeBinary   uint32 = 3

	regErrorFileNotFound = uintptr(2)

	autoStartRunKeyPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
	autoStartApprovedKeyPath = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	autoStartValueName       = "ntfy-tray"
)

func regStatusError(status uintptr) error {
	if status == 0 {
		return nil
	}
	return syscall.Errno(status)
}

func isRegNotFound(err error) bool {
	var errno syscall.Errno
	return errors.As(err, &errno) && errno == syscall.Errno(regErrorFileNotFound)
}

func openRunKey(subKey string, access uint32) (uintptr, error) {
	u, err := syscall.UTF16FromString(subKey)
	if err != nil {
		return 0, err
	}
	var hKey uintptr
	r, _, _ := pRegOpenKeyExW.Call(hkeyCurrentUser, uintptr(unsafe.Pointer(&u[0])), 0, uintptr(access), uintptr(unsafe.Pointer(&hKey)))
	runtime.KeepAlive(u)
	if err := regStatusError(r); err != nil {
		return 0, err
	}
	return hKey, nil
}

func createRunKey(subKey string, access uint32) (uintptr, error) {
	u, err := syscall.UTF16FromString(subKey)
	if err != nil {
		return 0, err
	}
	var hKey, disp uintptr
	r, _, _ := pRegCreateKeyExW.Call(
		hkeyCurrentUser, uintptr(unsafe.Pointer(&u[0])), 0, 0, 0,
		uintptr(access), 0,
		uintptr(unsafe.Pointer(&hKey)), uintptr(unsafe.Pointer(&disp)),
	)
	runtime.KeepAlive(u)
	if err := regStatusError(r); err != nil {
		return 0, err
	}
	return hKey, nil
}

func closeRegKey(h uintptr) {
	if h != 0 {
		pRegCloseKey.Call(h)
	}
}

func encodeUTF16NullBytes(s string) ([]byte, error) {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return nil, err
	}
	b := make([]byte, len(u)*2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[i*2:], c)
	}
	return b, nil
}

func decodeUTF16NullBytes(b []byte) string {
	n := len(b) / 2
	u := make([]uint16, n)
	for i := 0; i < n; i++ {
		u[i] = binary.LittleEndian.Uint16(b[i*2:])
	}
	return syscall.UTF16ToString(u)
}

func formatStartupCommand(exePath string) string {
	return `"` + strings.TrimSpace(exePath) + `"`
}

// startupApprovedEnabled 判断 StartupApproved\Run 的二进制状态：Windows 用首字节 02 表示启用、03 表示禁用。
func startupApprovedEnabled(b []byte) bool {
	if len(b) == 0 {
		return true
	}
	return b[0]&0x01 == 0
}

func regReadValueBytes(hKey uintptr, name string) ([]byte, uint32, bool, error) {
	nameU, err := syscall.UTF16FromString(name)
	if err != nil {
		return nil, 0, false, err
	}
	var typ, size uint32
	r, _, _ := pRegQueryValueExW.Call(hKey, uintptr(unsafe.Pointer(&nameU[0])), 0, uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&size)))
	runtime.KeepAlive(nameU)
	if r == regErrorFileNotFound {
		return nil, 0, false, nil
	}
	if err := regStatusError(r); err != nil {
		return nil, 0, false, err
	}
	if size > 1<<20 {
		return nil, 0, false, errors.New(i18n.T("reg.size_abnormal"))
	}
	if size == 0 {
		return []byte{}, typ, true, nil
	}
	buf := make([]byte, size)
	r, _, _ = pRegQueryValueExW.Call(hKey, uintptr(unsafe.Pointer(&nameU[0])), 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	runtime.KeepAlive(nameU)
	if err := regStatusError(r); err != nil {
		return nil, 0, false, err
	}
	return buf[:size], typ, true, nil
}

func regWriteValueBytes(hKey uintptr, name string, typ uint32, data []byte) error {
	nameU, err := syscall.UTF16FromString(name)
	if err != nil {
		return err
	}
	var dataPtr uintptr
	if len(data) > 0 {
		dataPtr = uintptr(unsafe.Pointer(&data[0]))
	}
	r, _, _ := pRegSetValueExW.Call(hKey, uintptr(unsafe.Pointer(&nameU[0])), 0, uintptr(typ), dataPtr, uintptr(len(data)))
	runtime.KeepAlive(nameU)
	runtime.KeepAlive(data)
	return regStatusError(r)
}

func regDeleteValue(hKey uintptr, name string) error {
	nameU, err := syscall.UTF16FromString(name)
	if err != nil {
		return err
	}
	r, _, _ := pRegDeleteValueW.Call(hKey, uintptr(unsafe.Pointer(&nameU[0])))
	runtime.KeepAlive(nameU)
	err = regStatusError(r)
	if isRegNotFound(err) {
		return nil
	}
	return err
}

// autoStartEnabled 只读查询当前用户开机自启状态（同时尊重任务管理器中 StartupApproved 的禁用标记）。
func autoStartEnabled() (bool, error) {
	h, err := openRunKey(autoStartRunKeyPath, regKeyQueryValue)
	if err != nil {
		if isRegNotFound(err) {
			return false, nil
		}
		return false, err
	}
	defer closeRegKey(h)
	data, typ, found, err := regReadValueBytes(h, autoStartValueName)
	if err != nil || !found {
		return false, err
	}
	if typ != regTypeSZ && typ != regTypeExpandSZ {
		return false, nil
	}
	if strings.TrimSpace(decodeUTF16NullBytes(data)) == "" {
		return false, nil
	}

	ha, err := openRunKey(autoStartApprovedKeyPath, regKeyQueryValue)
	if err != nil {
		if isRegNotFound(err) {
			return true, nil
		}
		return true, nil // Run 项已存在；读不到审批状态时不误报失败
	}
	defer closeRegKey(ha)
	ad, _, afound, err := regReadValueBytes(ha, autoStartValueName)
	if err != nil || !afound {
		return true, nil
	}
	return startupApprovedEnabled(ad), nil
}

// setAutoStart 写入或删除 HKCU Run 项中的开机自启值，并同步任务管理器启动项启用标记。
func setAutoStart(enable bool) error {
	h, err := createRunKey(autoStartRunKeyPath, regKeyQueryValue|regKeySetValue)
	if err != nil {
		return fmt.Errorf(i18n.T("autostart.open_key_fail"), err)
	}
	defer closeRegKey(h)

	if !enable {
		if err := regDeleteValue(h, autoStartValueName); err != nil {
			return fmt.Errorf(i18n.T("autostart.delete_fail"), err)
		}
		if ha, aerr := openRunKey(autoStartApprovedKeyPath, regKeySetValue); aerr == nil {
			_ = regDeleteValue(ha, autoStartValueName)
			closeRegKey(ha)
		}
		return nil
	}

	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		return errors.New(i18n.T("common.no_exe_path"))
	}
	exePath = filepath.Clean(exePath)
	data, err := encodeUTF16NullBytes(formatStartupCommand(exePath))
	if err != nil {
		return err
	}
	if err := regWriteValueBytes(h, autoStartValueName, regTypeSZ, data); err != nil {
		return fmt.Errorf(i18n.T("autostart.write_fail"), err)
	}

	// 将 StartupApproved 同步置为启用（首字节 02，后 11 字节为保留/时间戳字段）。
	ha, err := createRunKey(autoStartApprovedKeyPath, regKeyQueryValue|regKeySetValue)
	if err == nil {
		enabledBlob := []byte{0x02, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
		werr := regWriteValueBytes(ha, autoStartValueName, regTypeBinary, enabledBlob)
		closeRegKey(ha)
		if werr != nil {
			return fmt.Errorf(i18n.T("autostart.approved_fail"), werr)
		}
	}
	return nil
}

// syncAutoStartPathIfEnabled 在程序被移动位置后，若开机自启原本处于开启状态，自动把注册表路径更新为当前路径。
func syncAutoStartPathIfEnabled() {
	enabled, err := autoStartEnabled()
	if err != nil || !enabled {
		return
	}
	h, err := openRunKey(autoStartRunKeyPath, regKeyQueryValue)
	if err != nil {
		return
	}
	data, typ, found, err := regReadValueBytes(h, autoStartValueName)
	closeRegKey(h)
	if err != nil || !found || (typ != regTypeSZ && typ != regTypeExpandSZ) {
		return
	}
	stored := strings.Trim(strings.TrimSpace(decodeUTF16NullBytes(data)), `"`)
	cur, err := os.Executable()
	if err != nil {
		return
	}
	if !strings.EqualFold(filepath.Clean(stored), filepath.Clean(cur)) {
		_ = setAutoStart(true)
	}
}

func (a *guiApp) refreshAutoStartCheckbox() {
	if a.chkAutoStart == 0 {
		return
	}
	enabled, err := autoStartEnabled()
	if err != nil {
		a.setStatus(i18n.T("status.autostart_read_fail") + core.TruncateRunes(err.Error(), 60))
		return
	}
	setCheckbox(a.chkAutoStart, enabled)
}

func (a *guiApp) onToggleAutoStart() {
	if a.chkAutoStart == 0 {
		return
	}
	want := isChecked(a.chkAutoStart)
	if err := setAutoStart(want); err != nil {
		setCheckbox(a.chkAutoStart, !want) // 回滚显示状态
		a.setStatus(i18n.T("status.autostart_set_fail") + core.TruncateRunes(err.Error(), 70))
		messageBox(a.hwnd, fmt.Sprintf(i18n.T("dlg.autostart_fail_body_fmt"), err.Error()), i18n.T("dlg.autostart_title"), mbOK|mbIconWarning)
		return
	}
	if want {
		a.setStatus(i18n.T("status.autostart_enabled"))
	} else {
		a.setStatus(i18n.T("status.autostart_disabled"))
	}
}
