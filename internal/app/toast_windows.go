//go:build windows

package app

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/MasoFod/ntfy-tray/internal/core"
	"github.com/MasoFod/ntfy-tray/internal/i18n"
)

// 以下 IID 与 vtable 槽位均直接取自系统 C:\Windows\System32\WinMetadata 元数据。
// 所有接口均仅继承 IInspectable（vtable 槽位 0..5：QI/AddRef/Release/GetIids/GetRuntimeClassName/GetTrustLevel）。
var (
	iidToastNotificationManagerStatics = core.MustGUID("50ac103f-d235-4598-bbef-98fe4d1a3ad4")
	iidToastNotificationFactory        = core.MustGUID("04124b20-82c6-4229-b109-fd9ed4662b53")
	iidXmlDocument                     = core.MustGUID("f7f3a506-1e87-42d6-bcfb-b8c809fa5494")
	iidXmlDocumentIO                   = core.MustGUID("6cd0e74e-ee65-4489-9ebf-ca43e87ba637")
)

var (
	pRoGetActivationFactory = combase.NewProc("RoGetActivationFactory")
	pRoActivateInstance     = combase.NewProc("RoActivateInstance")
	pRoInitialize           = combase.NewProc("RoInitialize")
	pRoUninitialize         = combase.NewProc("RoUninitialize")
	pWindowsCreateString    = combase.NewProc("WindowsCreateString")
	pWindowsDeleteString    = combase.NewProc("WindowsDeleteString")
)

const (
	roInitMultithreaded = 1
	// 内置的 Windows PowerShell 在开始菜单已有注册快捷方式，作为旧系统未注册自定义 AUMID 时的备用宿主。
	fallbackToastAUMID = "{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\\WindowsPowerShell\\v1.0\\powershell.exe"
)

func hrOK(r1 uintptr) bool {
	return int32(uint32(r1)) >= 0
}

func comCall(obj uintptr, slot int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(unsafe.Pointer(obj))
	entry := *(*uintptr)(unsafe.Pointer(vtbl + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	callArgs := make([]uintptr, 1, len(args)+1)
	callArgs[0] = obj
	callArgs = append(callArgs, args...)
	r1, _, _ := syscall.SyscallN(entry, callArgs...)
	return r1
}

func comQueryInterface(obj uintptr, iid *core.GUID) (uintptr, bool) {
	var out uintptr
	hr := comCall(obj, 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
	if !hrOK(hr) || out == 0 {
		return 0, false
	}
	return out, true
}

func comRelease(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}

func createHString(s string) (uintptr, error) {
	s = strings.ReplaceAll(s, "\x00", "")
	u16, err := syscall.UTF16FromString(s)
	if err != nil || len(u16) == 0 {
		u16 = []uint16{0}
	}
	n := uint32(len(u16) - 1)
	var hs uintptr
	r1, _, _ := pWindowsCreateString.Call(
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(n),
		uintptr(unsafe.Pointer(&hs)),
	)
	runtime.KeepAlive(u16)
	if !hrOK(r1) {
		return 0, fmt.Errorf(i18n.T("toast.err_create_string"), uint32(r1))
	}
	return hs, nil
}

func freeHString(hs uintptr) {
	if hs != 0 {
		pWindowsDeleteString.Call(hs)
	}
}

func buildToastXML(title, body, attr, logoPath string) string {
	title = core.TruncateRunes(strings.TrimSpace(title), 120)
	body = core.TruncateRunes(body, 3000)
	if title == "" {
		title = core.AppName
	}
	if body == "" {
		body = title
	}
	var b strings.Builder
	b.WriteString(`<toast><visual><binding template="ToastGeneric">`)
	if strings.TrimSpace(logoPath) != "" {
		b.WriteString(`<image placement="appLogoOverride" hint-crop="none" src="`)
		b.WriteString(core.EscapeXML(strings.TrimSpace(logoPath)))
		b.WriteString(`"/>`)
	}
	b.WriteString(`<text>`)
	b.WriteString(core.EscapeXML(title))
	b.WriteString(`</text><text>`)
	b.WriteString(core.EscapeXML(body))
	b.WriteString(`</text>`)
	if strings.TrimSpace(attr) != "" {
		b.WriteString(`<text placement="attribution">`)
		b.WriteString(core.EscapeXML(core.TruncateRunes(attr, 160)))
		b.WriteString(`</text>`)
	}
	b.WriteString(`</binding></visual></toast>`)
	return b.String()
}

type toastJob struct {
	title    string
	body     string
	attr     string
	priority int
	clickURL string
}

// toastService 在独占 OS 线程上串行执行 WinRT COM 调用，避免影响网络订阅与 UI。
type toastService struct {
	jobs     chan toastJob
	stop     chan struct{}
	done     chan struct{}
	once     sync.Once
	stopOnce sync.Once
	onNote   func(string)
}

func newToastService() *toastService {
	return &toastService{
		jobs: make(chan toastJob, 64),
		stop: make(chan struct{}),
		done: make(chan struct{}),
	}
}

func (t *toastService) Start() {
	t.once.Do(func() {
		go t.run()
	})
}

func (t *toastService) Enqueue(j toastJob) {
	t.Start()
	select {
	case t.jobs <- j:
	default:
		// 队列满（极端连续推送）：丢弃弹窗但消息仍保存在历史记录中。
	}
}

func (t *toastService) Close() {
	t.Start()
	t.stopOnce.Do(func() { close(t.stop) })
	<-t.done
}

type winRTToastState struct {
	mgrStatics       uintptr
	toastFactory     uintptr
	notifierPrimary  uintptr
	notifierFallback uintptr
	// skipPrimary 在自定义 AUMID 未成功注册到开始菜单时置 true：
	// 此时 core.AppID 的 Show() 虽返回成功但 Windows 不弹横幅，直接走已注册的兼容 AUMID。
	skipPrimary bool
	logoPath    string
}

func (s *winRTToastState) close() {
	comRelease(s.mgrStatics)
	comRelease(s.toastFactory)
	comRelease(s.notifierPrimary)
	comRelease(s.notifierFallback)
	s.mgrStatics = 0
	s.toastFactory = 0
	s.notifierPrimary = 0
	s.notifierFallback = 0
}

func roGetFactory(className string, iid *core.GUID) (uintptr, error) {
	hs, err := createHString(className)
	if err != nil {
		return 0, err
	}
	defer freeHString(hs)
	var ptr uintptr
	r1, _, _ := pRoGetActivationFactory.Call(
		hs,
		uintptr(unsafe.Pointer(iid)),
		uintptr(unsafe.Pointer(&ptr)),
	)
	if !hrOK(r1) || ptr == 0 {
		return 0, fmt.Errorf(i18n.T("toast.err_activate"), className, uint32(r1))
	}
	return ptr, nil
}

func (s *winRTToastState) init() error {
	if s.mgrStatics != 0 && s.toastFactory != 0 {
		return nil
	}
	mgr, err := roGetFactory("Windows.UI.Notifications.ToastNotificationManager", &iidToastNotificationManagerStatics)
	if err != nil {
		return err
	}
	factory, err := roGetFactory("Windows.UI.Notifications.ToastNotification", &iidToastNotificationFactory)
	if err != nil {
		comRelease(mgr)
		return err
	}
	s.mgrStatics = mgr
	s.toastFactory = factory
	return nil
}

// createToastNotifierWithID 对应 IToastNotificationManagerStatics 第 2 个方法（vtable 槽位 7）。
func (s *winRTToastState) createNotifier(appID string) (uintptr, error) {
	hs, err := createHString(appID)
	if err != nil {
		return 0, err
	}
	defer freeHString(hs)
	var n uintptr
	hr := comCall(s.mgrStatics, 7, hs, uintptr(unsafe.Pointer(&n)))
	if !hrOK(hr) || n == 0 {
		return 0, fmt.Errorf(i18n.T("toast.err_create_notifier"), appID, uint32(hr))
	}
	return n, nil
}

func (s *winRTToastState) show(j toastJob) error {
	if err := s.init(); err != nil {
		return err
	}

	// 1) 创建 XmlDocument 并通过 IXmlDocumentIO.LoadXml (槽位 6) 加载 XML。
	hsCls, err := createHString("Windows.Data.Xml.Dom.XmlDocument")
	if err != nil {
		return err
	}
	defer freeHString(hsCls)

	var xmlInst uintptr
	r1, _, _ := pRoActivateInstance.Call(hsCls, uintptr(unsafe.Pointer(&xmlInst)))
	if !hrOK(r1) || xmlInst == 0 {
		return fmt.Errorf(i18n.T("toast.err_ro_activate"), uint32(r1))
	}
	defer comRelease(xmlInst)

	xmlIO, ok := comQueryInterface(xmlInst, &iidXmlDocumentIO)
	if !ok {
		return errors.New(i18n.T("toast.err_xml_io"))
	}
	defer comRelease(xmlIO)

	xmlDoc, ok := comQueryInterface(xmlInst, &iidXmlDocument)
	if !ok {
		return errors.New(i18n.T("toast.err_xml_doc"))
	}
	defer comRelease(xmlDoc)

	hsXML, err := createHString(buildToastXML(j.title, j.body, j.attr, s.logoPath))
	if err != nil {
		return err
	}
	hrLoad := comCall(xmlIO, 6, hsXML)
	freeHString(hsXML)
	if !hrOK(hrLoad) {
		return fmt.Errorf(i18n.T("toast.err_load_xml"), uint32(hrLoad))
	}

	// 2) IToastNotificationFactory.CreateToastNotification (槽位 6) 创建 Toast 对象。
	var toastObj uintptr
	hrCreate := comCall(s.toastFactory, 6, xmlDoc, uintptr(unsafe.Pointer(&toastObj)))
	if !hrOK(hrCreate) || toastObj == 0 {
		return fmt.Errorf(i18n.T("toast.err_create_toast"), uint32(hrCreate))
	}
	defer comRelease(toastObj)

	// 3) 优先使用客户端自己的 AUMID 弹通知（IToastNotifier.Show 位于槽位 6）。
	var hrPrimary uintptr
	if !s.skipPrimary {
		if s.notifierPrimary == 0 {
			if n, err := s.createNotifier(core.AppID); err == nil {
				s.notifierPrimary = n
			}
		}
		if s.notifierPrimary != 0 {
			hrPrimary = comCall(s.notifierPrimary, 6, toastObj)
			if hrOK(hrPrimary) {
				return nil
			}
		} else {
			hrPrimary = uintptr(0x80070057)
		}
	} else {
		hrPrimary = uintptr(0x80070005)
	}

	// 4) Windows 10 未注册自定义 AUMID 时，使用系统已注册的 PowerShell AUMID 再试一次。
	if s.notifierFallback == 0 {
		if n, err := s.createNotifier(fallbackToastAUMID); err == nil {
			s.notifierFallback = n
		}
	}
	if s.notifierFallback != 0 {
		hrAlt := comCall(s.notifierFallback, 6, toastObj)
		if hrOK(hrAlt) {
			return nil
		}
		return fmt.Errorf(i18n.T("toast.err_show_both"), uint32(hrPrimary), uint32(hrAlt))
	}
	return fmt.Errorf(i18n.T("toast.err_show_one"), uint32(hrPrimary))
}

func (t *toastService) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.done)

	hr, _, _ := pRoInitialize.Call(roInitMultithreaded)
	if hrOK(hr) {
		defer pRoUninitialize.Call()
	}

	state := &winRTToastState{}
	defer state.close()

	// 预置应用 Logo 文件，供通知卡片内 appLogoOverride 显示软件图标。
	if logo, err := ensureToastLogoPNG(); err == nil {
		state.logoPath = logo
	}
	// 确保本应用在开始菜单具备带 AppUserModel.ID 的快捷方式身份，否则 Win11 会静默吞掉横幅。
	if err := ensureToastIdentity(); err != nil {
		state.skipPrimary = true
		if t.onNote != nil {
			t.onNote(i18n.T("toast.identity_note") + core.TruncateRunes(err.Error(), 40))
		}
	}

	for {
		select {
		case <-t.stop:
			return
		case job := <-t.jobs:
			err := state.show(job)
			if err != nil {
				// 最终回退：Shell_NotifyIcon 系统气泡通知（由系统外壳原生弹出）
				showTrayBalloon(job.title, job.body, job.priority)
				if t.onNote != nil {
					t.onNote(i18n.Tf("toast.balloon_note_fmt", core.TruncateRunes(err.Error(), 48)))
				}
			}
		}
	}
}
