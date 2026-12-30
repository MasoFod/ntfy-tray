//go:build windows

package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/assets"
	"github.com/MasoFod/ntfy-tray/internal/core"
	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

// Windows 11 对 unpackaged 桌面应用的自定义 AUMID 有严格要求：
// 若 CreateToastNotifier(appID) 使用的 appID 没有对应开始菜单快捷方式（IShellLink 的 System.AppUserModel.ID），
// WinRT Show() 仍会返回 S_OK 并把通知放进通知中心，但外壳不会显示通知横幅（静默吞横幅）。
// 因此在启动 Toast 服务前先确保开始菜单快捷方式与 AUMID 注册信息就绪。

var (
	pCoCreateInstance = syscall.NewLazyDLL("ole32.dll").NewProc("CoCreateInstance")
	pCoInitializeEx   = syscall.NewLazyDLL("ole32.dll").NewProc("CoInitializeEx")
	pCoUninitialize   = syscall.NewLazyDLL("ole32.dll").NewProc("CoUninitialize")
	pSHChangeNotify   = syscall.NewLazyDLL("shell32.dll").NewProc("SHChangeNotify")
)

var (
	clsidShellLink     = core.MustGUID("00021401-0000-0000-C000-000000000046")
	iidIShellLinkW     = core.MustGUID("000214f9-0000-0000-C000-000000000046")
	iidIPersistFile    = core.MustGUID("0000010b-0000-0000-C000-000000000046")
	iidIPropertyStore  = core.MustGUID("886d8eeb-8cf2-4446-8d02-cdba1dbdcf99")
	pkeyAppUserModelID = propertyKey{
		Fmtid: core.MustGUID("726778cd-f60a-4eda-82de-e47610cd78aa"),
		Pid:   5,
	}
)

const (
	clsctxInprocServer = 1
	vtLPWSTR           = 19

	shcneCreate     = 0x00000002
	shcneUpdateItem = 0x00002000
	shcnfPathW      = 0x0005
)

type propertyKey struct {
	Fmtid core.GUID
	Pid   uint32
}

// 64 位 PROPVARIANT：vt(2)+保留(6) = 8 字节头部，联合值指针从偏移 8 开始。
type propVariantStr struct {
	vt uint16
	_  [3]uint16
	p  uintptr
	_  [2]uintptr
}

func makePropVariantStr(s string) (propVariantStr, []uint16, error) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil || len(u16) == 0 {
		u16 = []uint16{0}
	}
	pv := propVariantStr{vt: vtLPWSTR, p: uintptr(unsafe.Pointer(&u16[0]))}
	return pv, u16, nil
}

func setShellLinkStringProp(store uintptr, key *propertyKey, val string) error {
	pv, u16, err := makePropVariantStr(val)
	if err != nil {
		return err
	}
	hr := comCall(store, 6, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&pv))) // IPropertyStore::SetValue (slot 6)
	runtime.KeepAlive(u16)
	if !hrOK(hr) {
		return fmt.Errorf(i18n.T("lnk.err_set_prop"), uint32(hr))
	}
	return nil
}

func toastShortcutPath(cfgDir string) string {
	return filepath.Join(cfgDir, "Microsoft", "Windows", "Start Menu", "Programs", "ntfy-tray.lnk")
}

// ensureToastLogoPNGInDir 把内嵌的软件 Logo PNG 落盘，供 Toast XML 的 appLogoOverride 引用。
func ensureToastLogoPNGInDir(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, "icon.png")
	if st, err := os.Stat(p); err == nil && st.Size() == int64(len(assets.IconPNG)) {
		return p, nil
	}
	if err := os.WriteFile(p, assets.IconPNG, 0o644); err != nil {
		return "", err
	}
	return p, nil
}

func ensureToastLogoPNG() (string, error) {
	return ensureToastLogoPNGInDir(core.AppDataDir())
}

// newShellLink 创建一个全新的未加载 ShellLink 对象。
func newShellLink() (slw uintptr, pf uintptr, err error) {
	hr, _, _ := pCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)),
		0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIShellLinkW)),
		uintptr(unsafe.Pointer(&slw)),
	)
	if !hrOK(hr) || slw == 0 {
		return 0, 0, fmt.Errorf(i18n.T("lnk.err_create"), uint32(hr))
	}
	pf, ok := comQueryInterface(slw, &iidIPersistFile)
	if !ok {
		comRelease(slw)
		return 0, 0, errors.New(i18n.T("lnk.err_query_pf"))
	}
	return slw, pf, nil
}

// initCOMForShellLink 确保当前线程已初始化 COM；若由本调用新初始化则在返回的闭包里平衡释放。
func initCOMForShellLink() func() {
	hr, _, _ := pCoInitializeEx.Call(0, 0) // COINIT_MULTITHREADED = 0
	if hrOK(hr) {                          // S_OK(0) 或 S_FALSE(1) 都需对应一次 CoUninitialize
		return func() { pCoUninitialize.Call() }
	}
	return func() {} // 例如 RPC_E_CHANGED_MODE (0x80010106)：线程已是 STA，可直接使用
}

// readShortcutTarget 在独立的函数作用域内读取快捷方式目标，返回前释放全部 COM 接口。
// 注意：绝不在持有 Load 句柄的同一实例上对原路径调用 Save，否则会因只读存储句柄未释放导致 STG_E_CANTSAVE。
func readShortcutTarget(lnkPath string) (target string, ok bool) {
	defer initCOMForShellLink()()
	slw, pf, err := newShellLink()
	if err != nil {
		return "", false
	}
	defer comRelease(pf)
	defer comRelease(slw)

	hsPath, err := syscall.UTF16PtrFromString(lnkPath)
	if err != nil {
		return "", false
	}
	hrLoad := comCall(pf, 5, uintptr(unsafe.Pointer(hsPath)), 0x10) // IPersistFile::Load (slot 5), STGM_READ
	runtime.KeepAlive(hsPath)
	if !hrOK(hrLoad) {
		return "", false
	}
	buf := make([]uint16, 520)
	hrGet := comCall(slw, 3, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0) // IShellLinkW::GetPath (slot 3)
	if !hrOK(hrGet) {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

// saveToastShortcut 使用全新的 ShellLink 实例写入快捷方式（不带 Load 占用句柄），并写入 AppUserModel.ID。
func saveToastShortcut(lnkPath, exePath string) error {
	defer initCOMForShellLink()()
	if err := os.MkdirAll(filepath.Dir(lnkPath), 0o755); err != nil {
		return err
	}
	slw, pf, err := newShellLink()
	if err != nil {
		return err
	}
	defer comRelease(pf)
	defer comRelease(slw)

	hsTarget, _ := syscall.UTF16PtrFromString(exePath)
	hrSet := comCall(slw, 20, uintptr(unsafe.Pointer(hsTarget))) // IShellLinkW::SetPath (slot 20)
	runtime.KeepAlive(hsTarget)
	if !hrOK(hrSet) {
		return fmt.Errorf(i18n.T("lnk.err_set_path"), uint32(hrSet))
	}

	dirU, _ := syscall.UTF16PtrFromString(filepath.Dir(exePath))
	comCall(slw, 9, uintptr(unsafe.Pointer(dirU))) // SetWorkingDirectory (slot 9)
	descU, _ := syscall.UTF16PtrFromString(i18n.T("app.shortcut_desc"))
	comCall(slw, 7, uintptr(unsafe.Pointer(descU))) // SetDescription (slot 7)
	iconU, _ := syscall.UTF16PtrFromString(exePath)
	comCall(slw, 17, uintptr(unsafe.Pointer(iconU)), 0) // SetIconLocation (slot 17)

	props, ok := comQueryInterface(slw, &iidIPropertyStore)
	if !ok {
		return errors.New(i18n.T("lnk.err_query_props"))
	}
	defer comRelease(props)
	if err := setShellLinkStringProp(props, &pkeyAppUserModelID, core.AppID); err != nil {
		return err
	}
	hrCommit := comCall(props, 7) // IPropertyStore::Commit (slot 7)
	if !hrOK(hrCommit) {
		return fmt.Errorf(i18n.T("lnk.err_commit"), uint32(hrCommit))
	}

	hsLnk, _ := syscall.UTF16PtrFromString(lnkPath)
	hrSave := comCall(pf, 6, uintptr(unsafe.Pointer(hsLnk)), 1) // IPersistFile::Save (slot 6)
	runtime.KeepAlive(hsLnk)
	if !hrOK(hrSave) {
		return fmt.Errorf(i18n.T("lnk.err_save"), uint32(hrSave))
	}

	pLnk, _ := syscall.UTF16PtrFromString(lnkPath)
	pSHChangeNotify.Call(shcneCreate|shcneUpdateItem, shcnfPathW, uintptr(unsafe.Pointer(pLnk)), 0)
	runtime.KeepAlive(pLnk)
	return nil
}

func ensureToastShortcutForExe(exePath, lnkPath string) error {
	exePath = filepath.Clean(exePath)
	if target, ok := readShortcutTarget(lnkPath); ok && strings.EqualFold(target, exePath) {
		return nil
	}
	return saveToastShortcut(lnkPath, exePath)
}

func ensureToastIdentityForPaths(exePath, cfgDir, appDataDir string) (logoPath string, err error) {
	logoPath, logoErr := ensureToastLogoPNGInDir(appDataDir)
	if logoErr != nil {
		return "", logoErr
	}
	if err := ensureToastShortcutForExe(exePath, toastShortcutPath(cfgDir)); err != nil {
		return "", err
	}
	return logoPath, nil
}

// registerAppUserModelID 在 HKCU\Software\Classes\AppUserModelId\<AUMID> 登记显示名称与图标。
func registerAppUserModelID(iconPath string) {
	regSub := `Software\Classes\AppUserModelId\` + core.AppID
	hKey, err := createRunKey(regSub, regKeySetValue)
	if err != nil {
		return
	}
	defer closeRegKey(hKey)
	if b, e := encodeUTF16NullBytes("ntfy-tray"); e == nil {
		_ = regWriteValueBytes(hKey, "DisplayName", regTypeSZ, b)
	}
	if iconPath != "" {
		if b, e := encodeUTF16NullBytes(iconPath); e == nil {
			_ = regWriteValueBytes(hKey, "IconUri", regTypeSZ, b)
		}
	}
}

func ensureToastIdentity() error {
	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		return fmt.Errorf(i18n.T("lnk.err_no_exe"), err)
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		return fmt.Errorf(i18n.T("lnk.err_no_appdata"), err)
	}
	logoPath, err := ensureToastIdentityForPaths(exePath, cfgDir, core.AppDataDir())
	if err != nil {
		return err
	}
	registerAppUserModelID(logoPath)
	return nil
}
