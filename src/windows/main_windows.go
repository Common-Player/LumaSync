package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	appName      = "轻同步 LumaSync"
	windowClass  = "LumaSync.Desktop.v1"
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	wmTray       = 0x8001
	wmService    = 0x8002
	wmOpen       = 0x8003
	wmSize       = 0x0005
	wmFocus      = 0x0007
	wmClose      = 0x0010
	wmEndSession = 0x0016
	wmTimer      = 0x0113
	wmLButtonUp  = 0x0202
	wmRButtonUp  = 0x0205
	swHide       = 0
	swShow       = 5
	swRestore    = 9
)

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	shellNotify         = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	show                = user32.NewProc("ShowWindow")
	post                = user32.NewProc("PostMessageW")
	setForeground       = user32.NewProc("SetForegroundWindow")
	defWindow           = user32.NewProc("DefWindowProcW")
	taskbarCreated      uintptr
	icon, window        uintptr
	web                 *edge.Chromium
	page                *url.URL
	engine              *service
	background, hasTray bool
	exitError           error
)

type wndClassEx struct {
	size, style                   uint32
	proc                          uintptr
	classExtra, windowExtra       int32
	instance, icon, cursor, brush uintptr
	menuName, className           *uint16
	smallIcon                     uintptr
}

type point struct{ x, y int32 }
type message struct {
	hwnd    uintptr
	msg     uint32
	w, l    uintptr
	time    uint32
	pt      point
	private uint32
}

type notifyIconData struct {
	size                uint32
	hwnd                uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, mask         uint32
	info                [256]uint16
	version             uint32
	title               [64]uint16
	infoFlags           uint32
	guid                windows.GUID
	balloonIcon         uintptr
}

func wide(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return p
}

func alert(msg string) {
	_, _ = windows.MessageBox(0, wide(msg), wide(appName), windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}

func tray(op uintptr) bool {
	data := notifyIconData{hwnd: window, id: 1, flags: 1 | 2 | 4, callback: wmTray, icon: icon}
	data.size = uint32(unsafe.Sizeof(data))
	tip, _ := windows.UTF16FromString("轻同步 LumaSync · 单击打开，右键管理")
	copy(data.tip[:], tip)
	ok, _, _ := shellNotify.Call(op, uintptr(unsafe.Pointer(&data)))
	return ok != 0
}

func openWindow() {
	background = false
	if web != nil {
		_ = web.Show()
		minimized, _, _ := user32.NewProc("IsIconic").Call(window)
		if minimized != 0 {
			show.Call(window, swRestore)
		} else {
			show.Call(window, swShow)
		}
		setForeground.Call(window)
		web.Resize()
	} else if page != nil {
		if err := windows.ShellExecute(0, wide("open"), wide(page.String()), nil, nil, windows.SW_SHOWNORMAL); err != nil {
			alert("无法打开系统浏览器。请检查默认浏览器或安装 Microsoft Edge WebView2。")
		}
	}
}

func autoStart() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue("LumaSync")
	return err == nil
}

func toggleStart() error {
	active := autoStart()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if active {
		return k.DeleteValue("LumaSync")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue("LumaSync", `"`+exe+`" --background`)
}

func quit() { user32.NewProc("PostQuitMessage").Call(0) }

func fail(err error) {
	// Return through the normal cleanup path before displaying a modal dialog.
	// Nested Windows message loops can otherwise report the same exit twice.
	if exitError == nil {
		exitError = err
	}
	quit()
}

func menu() {
	m, _, _ := user32.NewProc("CreatePopupMenu").Call()
	if m == 0 {
		return
	}
	defer user32.NewProc("DestroyMenu").Call(m)
	add := user32.NewProc("AppendMenuW")
	add.Call(m, 0, 1, uintptr(unsafe.Pointer(wide("打开轻同步"))))
	var mark uintptr
	if autoStart() {
		mark = 8
	}
	add.Call(m, mark, 2, uintptr(unsafe.Pointer(wide("登录 Windows 时启动"))))
	add.Call(m, 0x800, 0, 0)
	add.Call(m, 0, 3, uintptr(unsafe.Pointer(wide("退出并停止同步"))))
	var pt point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pt)))
	setForeground.Call(window)
	action, _, _ := user32.NewProc("TrackPopupMenu").Call(m, 0x100|2, uintptr(pt.x), uintptr(pt.y), 0, window, 0)
	post.Call(window, 0, 0, 0)
	switch action {
	case 1:
		openWindow()
	case 2:
		if err := toggleStart(); err != nil {
			alert("无法更改登录启动设置。" + err.Error())
		}
	case 3:
		quit()
	}
}

func serviceEvent() {
	if engine == nil {
		return
	}
	select {
	case r := <-engine.ready:
		user32.NewProc("KillTimer").Call(window, 1)
		if r.err != nil {
			fail(r.err)
			return
		}
		page = r.address
		if web != nil {
			web.Navigate(page.String())
		} else if !background {
			openWindow()
		}
	default:
		select {
		case <-engine.done:
			fail(fmt.Errorf("本机同步服务已停止。请重新打开轻同步。"))
		default:
		}
	}
}

func windowProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmSize:
		if web != nil && wp != 1 {
			web.Resize()
		}
	case wmFocus:
		if web != nil && !background {
			web.Focus()
		}
	case wmOpen:
		openWindow()
	case wmTray:
		switch lp {
		case wmLButtonUp:
			openWindow()
		case wmRButtonUp:
			menu()
		}
	case wmClose:
		if !hasTray {
			quit()
			return 0
		}
		background = true
		show.Call(hwnd, swHide)
		if web != nil {
			_ = web.Hide()
		}
	case wmEndSession:
		if wp != 0 {
			quit()
		}
	case wmTimer:
		if wp == 1 && page == nil {
			user32.NewProc("KillTimer").Call(hwnd, 1)
			fail(fmt.Errorf("同步服务启动超时。请稍后重新打开轻同步。"))
		}
	case wmService:
		serviceEvent()
	case taskbarCreated:
		if taskbarCreated != 0 && window != 0 {
			hasTray = tray(0)
			if !hasTray && background {
				openWindow()
			}
		}
	default:
		r, _, _ := defWindow.Call(hwnd, msg, wp, lp)
		return r
	}
	return 0
}

func createWindow() error {
	var module windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &module); err != nil {
		return err
	}
	icon, _, _ = user32.NewProc("LoadIconW").Call(uintptr(module), 101)
	if icon == 0 {
		icon, _, _ = user32.NewProc("LoadIconW").Call(0, 32512)
	}
	cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
	wc := wndClassEx{proc: syscall.NewCallback(windowProc), instance: uintptr(module), icon: icon, smallIcon: icon,
		cursor: cursor, brush: 6, className: wide(windowClass)}
	wc.size = uint32(unsafe.Sizeof(wc))
	r, _, err := user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	if r == 0 {
		return err
	}
	metrics := user32.NewProc("GetSystemMetrics")
	sw, _, _ := metrics.Call(0)
	sh, _, _ := metrics.Call(1)
	dpi := uintptr(96)
	if f := user32.NewProc("GetDpiForSystem"); f.Find() == nil {
		dpi, _, _ = f.Call()
	}
	width, height := min(sw*95/100, 1140*dpi/96), min(sh*90/100, 810*dpi/96)
	window, _, err = user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(wc.className)),
		uintptr(unsafe.Pointer(wide(appName))), 0x00cf0000|0x02000000,
		(sw-width)/2, (sh-height)/2, width, height, 0, 0, uintptr(module), 0)
	if window == 0 {
		return err
	}
	taskbarCreated, _, _ = user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	return nil
}

func createView(local string) {
	version, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	if err != nil || version == "" {
		return
	}
	view := edge.NewChromium()
	view.DataPath = filepath.Join(local, "LumaSync", "WebView")
	view.SetErrorCallback(func(err error) {
		alert("无法加载轻同步界面，请修复 Microsoft Edge WebView2 后重新打开。\n" + err.Error())
		os.Exit(1)
	})
	if !view.Embed(window) {
		return
	}
	web = view
	view.WebResourceRequestedCallback = func(req *edge.ICoreWebView2WebResourceRequest, args *edge.ICoreWebView2WebResourceRequestedEventArgs) {
		raw, err := req.GetUri()
		if err == nil && allowed(page, raw) {
			return
		}
		blocked, err := view.Environment().CreateWebResourceResponse(nil, 403, "Forbidden", "")
		if err == nil {
			defer blocked.Release()
			_ = args.PutResponse(blocked)
		}
	}
	view.AddWebResourceRequestedFilter("*", edge.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL)
	// The app has no external destinations. Keep popups and protocol handlers
	// out of the embedded browser, including links with target="_blank".
	view.Init(`window.open=()=>null; document.addEventListener("click", e=>{
 const a=e.target.closest?.("a");
 if(a && (a.origin!==location.origin||a.target==="_blank")) e.preventDefault()
},true);`)
	// Writing the device ID works on the secure loopback origin on a user
	// gesture. Pasting still requires WebView2's normal permission prompt.
	if settings, err := view.GetSettings(); err == nil {
		_ = settings.PutAreDevToolsEnabled(false)
		_ = settings.PutAreDefaultContextMenusEnabled(false)
	}
	view.Resize()
	view.NavigateToString(`<!doctype html><meta charset=utf-8><style>body{display:grid;min-height:100vh;place-items:center;margin:0;background:#f8f9fb;font:15px "Microsoft YaHei",sans-serif;color:#26334f}</style>正在启动轻同步…`)
}

func run() error {
	lock, err := windows.CreateMutex(nil, false, wide(`Local\LumaSync.Desktop.v1`))
	if err == windows.ERROR_ALREADY_EXISTS {
		hwnd, _, _ := user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(wide(windowClass))), 0)
		if hwnd != 0 {
			post.Call(hwnd, wmOpen, 0, 0)
		}
		if lock != 0 {
			windows.CloseHandle(lock)
		}
		return nil
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(lock)
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	local, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	profile, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if err = createWindow(); err != nil {
		return fmt.Errorf("无法创建应用窗口。%w", err)
	}
	defer user32.NewProc("DestroyWindow").Call(window)
	background = len(os.Args) > 1 && os.Args[1] == "--background"
	createView(local)
	hasTray = tray(0)
	if !hasTray && web == nil {
		return fmt.Errorf("托盘不可用，请先安装 Microsoft Edge WebView2。")
	}
	if hasTray {
		defer tray(2)
	}
	if !background || !hasTray {
		openWindow()
	}
	cmd := bridgeCommand(filepath.Dir(exe), local, profile)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	engine, err = launch(cmd, func() { post.Call(window, wmService, 0, 0) })
	if err != nil {
		return err
	}
	defer engine.stop()
	user32.NewProc("SetTimer").Call(window, 1, 60000, 0)
	get, translate, dispatch := user32.NewProc("GetMessageW"), user32.NewProc("TranslateMessage"), user32.NewProc("DispatchMessageW")
	var m message
	for {
		n, _, _ := get.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(n) <= 0 {
			break
		}
		translate.Call(uintptr(unsafe.Pointer(&m)))
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
	if web != nil {
		web.ShuttingDown()
	}
	show.Call(window, swHide)
	return exitError
}

func main() {
	runtime.LockOSThread()
	if err := run(); err != nil {
		alert(err.Error())
	}
}
