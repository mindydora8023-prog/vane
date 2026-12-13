//go:build windows

package win32shell

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed vane_icon_64.png
var embeddedVaneIcon64 []byte

const (
	trayWindowClassName = "VaneNativeTrayMsgWndV2"

	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmSettingChange = 0x001A
	wmCommand       = 0x0111
	wmNull          = 0x0000
	wmApp           = 0x8000
	wmTrayCallback  = wmApp + 1
	wmTrayRefresh   = wmApp + 2
	wmTrayShutdown  = wmApp + 3

	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	wmContextMenu = 0x007B

	wsPopup        = 0x80000000
	wsExToolWindow = 0x00000080

	nimAdd        = 0x00000000
	nimModify     = 0x00000001
	nimDelete     = 0x00000002
	nimSetVersion = 0x00000004
	nifMessage    = 0x00000001
	nifIcon       = 0x00000002
	nifTip        = 0x00000004

	mfString     = 0x00000000
	mfSeparator  = 0x00000800
	mfPopup      = 0x00000010
	mfChecked    = 0x00000008
	mfGrayed     = 0x00000001
	mfDisabled   = 0x00000002
	mftRadioChk  = 0x00000200
	tpmRightBtn  = 0x0002
	tpmReturnCmd = 0x0100
	tpmBottomAlg = 0x0020

	idmHeaderStatus    = 1001
	idmToggleTakeover  = 1002
	idmMethodSysProxy  = 1003
	idmMethodTUN       = 1004
	idmModeRule        = 1010
	idmModeGlobal      = 1011
	idmModeDirect      = 1012
	idmCopyPowerShell  = 1020
	idmCopyCMD         = 1021
	idmCopyBash        = 1022
	idmOpenMainWindow  = 1030
	idmQuitApp         = 1031
	idmMainTargetStart = 2000
	idmMainTargetLimit = 2499

	smCxSmIcon = 49
)

var (
	procRegisterClassExW       = moduser32.NewProc("RegisterClassExW")
	procCreateWindowExW        = moduser32.NewProc("CreateWindowExW")
	procDefWindowProcW         = moduser32.NewProc("DefWindowProcW")
	procDestroyWindow          = moduser32.NewProc("DestroyWindow")
	procGetMessageW            = moduser32.NewProc("GetMessageW")
	procTranslateMessage       = moduser32.NewProc("TranslateMessage")
	procDispatchMessageW       = moduser32.NewProc("DispatchMessageW")
	procPostMessageW           = moduser32.NewProc("PostMessageW")
	procPostQuitMessage        = moduser32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW = moduser32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu        = moduser32.NewProc("CreatePopupMenu")
	procDestroyMenu            = moduser32.NewProc("DestroyMenu")
	procAppendMenuW            = moduser32.NewProc("AppendMenuW")
	procTrackPopupMenu         = moduser32.NewProc("TrackPopupMenu")
	procGetCursorPos           = moduser32.NewProc("GetCursorPos")
	procGetSystemMetrics       = moduser32.NewProc("GetSystemMetrics")
	procCreateIconIndirect     = moduser32.NewProc("CreateIconIndirect")
	procDestroyIcon            = moduser32.NewProc("DestroyIcon")
	procShellNotifyIconW       = modshell32.NewProc("Shell_NotifyIconW")
	procCreateDIBSection       = modgdi32.NewProc("CreateDIBSection")
	procCreateBitmap           = modgdi32.NewProc("CreateBitmap")
	procDeleteObject           = modgdi32.NewProc("DeleteObject")
	procGetModuleHandleW       = modkernel32.NewProc("GetModuleHandleW")
)

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type point struct {
	X int32
	Y int32
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         windows.GUID
	HBalloonIcon     uintptr
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

// Tray implements a zero-WebView2 native Win32 system tray icon and popup menu.
type Tray struct {
	cb TrayCallbacks

	mu             sync.RWMutex
	state          TrayState
	hwnd           uintptr
	iconActive     uintptr
	iconIdle       uintptr
	msgTaskbarInit uint32
	readyCh        chan error
	doneCh         chan struct{}
	closeOnce      sync.Once
}

var (
	activeTrayMu sync.RWMutex
	activeTray   *Tray
)

// NewTray starts the dedicated Win32 tray message pump and registers the tray icon.
func NewTray(initial TrayState, cb TrayCallbacks) (*Tray, error) {
	t := &Tray{
		cb:      cb,
		state:   initial,
		readyCh: make(chan error, 1),
		doneCh:  make(chan struct{}),
	}
	activeTrayMu.Lock()
	activeTray = t
	activeTrayMu.Unlock()

	go t.loop()
	if err := <-t.readyCh; err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateState updates the tray tooltip, active/idle icon, and checkmark state.
func (t *Tray) UpdateState(next TrayState) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.state = next
	hwnd := t.hwnd
	t.mu.Unlock()

	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmTrayRefresh, 0, 0)
	}
}

// Close removes the Shell_NotifyIconW icon and terminates the Win32 message thread.
func (t *Tray) Close() {
	if t == nil {
		return
	}
	t.closeOnce.Do(func() {
		t.mu.RLock()
		hwnd := t.hwnd
		t.mu.RUnlock()
		if hwnd != 0 {
			_, _, _ = procPostMessageW.Call(hwnd, wmTrayShutdown, 0, 0)
			<-t.doneCh
		}
		activeTrayMu.Lock()
		if activeTray == t {
			activeTray = nil
		}
		activeTrayMu.Unlock()
	})
}

func (t *Tray) loop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.doneCh)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	clsPtr, _ := windows.UTF16PtrFromString(trayWindowClassName)
	taskbarStr, _ := windows.UTF16PtrFromString("TaskbarCreated")
	taskbarMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(taskbarStr)))
	t.msgTaskbarInit = uint32(taskbarMsg)

	wc := wndClassExW{
		Size:      uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:   syscall.NewCallback(trayWndProc),
		Instance:  hInst,
		ClassName: clsPtr,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, callErr := procCreateWindowExW.Call(
		wsExToolWindow,
		uintptr(unsafe.Pointer(clsPtr)),
		uintptr(unsafe.Pointer(clsPtr)),
		wsPopup,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		t.readyCh <- fmt.Errorf("win32tray: CreateWindowExW failed: %w", callErr)
		return
	}

	t.iconActive = createVaneTrayIcon(true)
	t.iconIdle = createVaneTrayIcon(false)

	t.mu.Lock()
	t.hwnd = hwnd
	t.mu.Unlock()

	t.addOrUpdateNotifyIcon(true)
	t.readyCh <- nil

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	t.deleteNotifyIcon()
	if t.iconActive != 0 {
		_, _, _ = procDestroyIcon.Call(t.iconActive)
	}
	if t.iconIdle != 0 {
		_, _, _ = procDestroyIcon.Call(t.iconIdle)
	}
}

func trayWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	activeTrayMu.RLock()
	t := activeTray
	activeTrayMu.RUnlock()

	if t != nil {
		if t.msgTaskbarInit != 0 && msg == t.msgTaskbarInit {
			t.addOrUpdateNotifyIcon(true)
			return 0
		}
		switch msg {
		case wmTrayCallback:
			ev := uint32(lParam & 0xFFFF)
			switch ev {
			case wmLButtonUp:
				if t.cb.OnToggleWindow != nil {
					go t.cb.OnToggleWindow()
				}
			case wmRButtonUp, wmContextMenu:
				t.showPopupMenu(hwnd)
			}
			return 0
		case wmTrayRefresh:
			t.addOrUpdateNotifyIcon(false)
			return 0
		case wmSettingChange:
			if t.cb.OnSystemThemeChanged != nil {
				light := ReadSystemLightTheme()
				go t.cb.OnSystemThemeChanged(light)
			}
			return 0
		case wmTrayShutdown:
			t.deleteNotifyIcon()
			_, _, _ = procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			_, _, _ = procPostQuitMessage.Call(0)
			return 0
		}
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func (t *Tray) addOrUpdateNotifyIcon(add bool) {
	t.mu.RLock()
	st := t.state
	hwnd := t.hwnd
	t.mu.RUnlock()
	if hwnd == 0 {
		return
	}

	icon := t.iconIdle
	if st.Connected && st.TakeoverEnabled {
		icon = t.iconActive
	}

	tip := strings.TrimSpace(st.Tooltip)
	if tip == "" {
		if !st.Connected {
			tip = "Vane 2.0 · 本地核心未连接"
		} else if st.TakeoverEnabled {
			methodLabel := "系统代理"
			if st.TakeoverMethod == "tun" {
				methodLabel = "TUN"
			}
			tip = fmt.Sprintf("Vane 2.0 · %s已启用 (:%d)", methodLabel, st.MixedPort)
		} else {
			tip = fmt.Sprintf("Vane 2.0 · 待命 (:%d)", st.MixedPort)
		}
	}

	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmTrayCallback
	nid.HIcon = icon

	tipUTF16, _ := windows.UTF16FromString(tip)
	if len(tipUTF16) >= len(nid.SzTip) {
		copy(nid.SzTip[:len(nid.SzTip)-1], tipUTF16[:len(nid.SzTip)-1])
	} else {
		copy(nid.SzTip[:], tipUTF16)
	}

	action := uintptr(nimModify)
	if add {
		action = nimAdd
	}
	ok, _, _ := procShellNotifyIconW.Call(action, uintptr(unsafe.Pointer(&nid)))
	if ok == 0 && !add {
		_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	}
}

func (t *Tray) deleteNotifyIcon() {
	t.mu.RLock()
	hwnd := t.hwnd
	t.mu.RUnlock()
	if hwnd == 0 {
		return
	}
	var nid notifyIconDataW
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = hwnd
	nid.UID = 1
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func appendMenuText(hMenu uintptr, flags uint32, id uintptr, label string) {
	ptr, err := windows.UTF16PtrFromString(label)
	if err != nil {
		return
	}
	_, _, _ = procAppendMenuW.Call(hMenu, uintptr(flags), id, uintptr(unsafe.Pointer(ptr)))
}

func appendMenuSep(hMenu uintptr) {
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
}

func (t *Tray) showPopupMenu(hwnd uintptr) {
	t.mu.RLock()
	st := t.state
	t.mu.RUnlock()

	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	// 1. Live status header
	statusLabel := "Vane 2.0 · 本地核心未连接"
	if st.Connected {
		if st.TakeoverEnabled {
			statusLabel = fmt.Sprintf("Vane 2.0 · 运行中 (127.0.0.1:%d)", st.MixedPort)
		} else {
			statusLabel = fmt.Sprintf("Vane 2.0 · 已就绪 (127.0.0.1:%d)", st.MixedPort)
		}
	}
	appendMenuText(hMenu, mfString|mfDisabled|mfGrayed, idmHeaderStatus, statusLabel)
	appendMenuSep(hMenu)

	disabledIfOffline := uint32(0)
	if !st.Connected {
		disabledIfOffline = mfGrayed | mfDisabled
	}

	// 2. Master takeover switch & method
	takeoverFlags := mfString | disabledIfOffline
	if st.TakeoverEnabled {
		takeoverFlags |= mfChecked
	}
	appendMenuText(hMenu, takeoverFlags, idmToggleTakeover, "启用代理接管")

	sysFlags := mfString | disabledIfOffline
	if st.TakeoverMethod != "tun" {
		sysFlags |= mfChecked | mftRadioChk
	}
	appendMenuText(hMenu, sysFlags, idmMethodSysProxy, "系统代理 (WinINet)")

	tunFlags := mfString | disabledIfOffline
	if st.TakeoverMethod == "tun" {
		tunFlags |= mfChecked | mftRadioChk
	}
	appendMenuText(hMenu, tunFlags, idmMethodTUN, "TUN 虚拟网卡")
	appendMenuSep(hMenu)

	// 3. Routing mode: Rule / Global / Direct
	for _, item := range []struct {
		id    uintptr
		mode  string
		label string
	}{
		{idmModeRule, "rule", "规则分流"},
		{idmModeGlobal, "global", "全局代理"},
		{idmModeDirect, "direct", "全局直连"},
	} {
		fl := mfString | disabledIfOffline
		if st.Mode == item.mode || (st.Mode == "" && item.mode == "rule") {
			fl |= mfChecked | mftRadioChk
		}
		appendMenuText(hMenu, fl, item.id, item.label)
	}
	appendMenuSep(hMenu)

	// 4. Main outbound quick switch submenu (自动选择 + available custom groups)
	targets := st.MainTargets
	if len(targets) == 0 {
		targets = []MainTargetOption{{ID: "auto", Label: "自动选择"}}
	}
	if len(targets) > (idmMainTargetLimit - idmMainTargetStart) {
		targets = targets[:idmMainTargetLimit-idmMainTargetStart]
	}
	hSubOutbound, _, _ := procCreatePopupMenu.Call()
	if hSubOutbound != 0 {
		selected := st.MainSelected
		if selected == "" {
			selected = "auto"
		}
		for idx, opt := range targets {
			fl := mfString | disabledIfOffline
			if opt.ID == selected {
				fl |= mfChecked | mftRadioChk
			}
			appendMenuText(hSubOutbound, fl, uintptr(idmMainTargetStart+idx), opt.Label)
		}
		appendMenuText(hMenu, mfPopup|disabledIfOffline, hSubOutbound, "主出口切换")
	}

	// 5. Copy terminal proxy command submenu (PowerShell / CMD / Bash)
	hSubCopy, _, _ := procCreatePopupMenu.Call()
	if hSubCopy != 0 {
		appendMenuText(hSubCopy, mfString, idmCopyPowerShell, "PowerShell")
		appendMenuText(hSubCopy, mfString, idmCopyCMD, "CMD")
		appendMenuText(hSubCopy, mfString, idmCopyBash, "Bash")
		appendMenuText(hMenu, mfPopup, hSubCopy, "复制终端代理命令")
	}

	appendMenuSep(hMenu)
	appendMenuText(hMenu, mfString, idmOpenMainWindow, "打开主窗口")
	appendMenuText(hMenu, mfString, idmQuitApp, "彻底退出")

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(hwnd)

	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmRightBtn|tpmReturnCmd|tpmBottomAlg,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		hwnd,
		0,
	)
	_, _, _ = procPostMessageW.Call(hwnd, wmNull, 0, 0)

	t.dispatchMenuCommand(uint32(cmd), st, targets)
}

func (t *Tray) dispatchMenuCommand(cmd uint32, st TrayState, targets []MainTargetOption) {
	if cmd == 0 {
		return
	}
	switch {
	case cmd == idmToggleTakeover:
		if t.cb.OnToggleTakeover != nil {
			go t.cb.OnToggleTakeover(!st.TakeoverEnabled)
		}
	case cmd == idmMethodSysProxy:
		if t.cb.OnSetMethod != nil {
			go t.cb.OnSetMethod("system-proxy")
		}
	case cmd == idmMethodTUN:
		if t.cb.OnSetMethod != nil {
			go t.cb.OnSetMethod("tun")
		}
	case cmd == idmModeRule:
		if t.cb.OnSetMode != nil {
			go t.cb.OnSetMode("rule")
		}
	case cmd == idmModeGlobal:
		if t.cb.OnSetMode != nil {
			go t.cb.OnSetMode("global")
		}
	case cmd == idmModeDirect:
		if t.cb.OnSetMode != nil {
			go t.cb.OnSetMode("direct")
		}
	case cmd == idmCopyPowerShell:
		if t.cb.OnCopyTerminalCmd != nil {
			go t.cb.OnCopyTerminalCmd("powershell")
		}
	case cmd == idmCopyCMD:
		if t.cb.OnCopyTerminalCmd != nil {
			go t.cb.OnCopyTerminalCmd("cmd")
		}
	case cmd == idmCopyBash:
		if t.cb.OnCopyTerminalCmd != nil {
			go t.cb.OnCopyTerminalCmd("bash")
		}
	case cmd == idmOpenMainWindow:
		if t.cb.OnOpenWindow != nil {
			go t.cb.OnOpenWindow()
		}
	case cmd == idmQuitApp:
		if t.cb.OnQuit != nil {
			go t.cb.OnQuit()
		}
	case cmd >= idmMainTargetStart && int(cmd-idmMainTargetStart) < len(targets):
		targetID := targets[cmd-idmMainTargetStart].ID
		if t.cb.OnSelectMainOutbound != nil {
			go t.cb.OnSelectMainOutbound(targetID)
		}
	}
}

var (
	trayBaseIconOnce sync.Once
	trayBaseIconRGBA *image.RGBA
)

func loadEmbeddedTrayBaseRGBA() *image.RGBA {
	trayBaseIconOnce.Do(func() {
		if len(embeddedVaneIcon64) == 0 {
			return
		}
		img, err := png.Decode(bytes.NewReader(embeddedVaneIcon64))
		if err != nil || img == nil {
			return
		}
		b := img.Bounds()
		if b.Dx() <= 0 || b.Dy() <= 0 {
			return
		}
		rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
		trayBaseIconRGBA = rgba
	})
	return trayBaseIconRGBA
}

func resolveSmallTrayIconSize() int {
	if procGetSystemMetrics.Find() == nil {
		if v, _, _ := procGetSystemMetrics.Call(smCxSmIcon); v >= 16 && v <= 64 {
			return int(v)
		}
	}
	return 24
}

// createVaneTrayIcon decodes the embedded Vane 2.0 interlocking-rings squircle
// PNG and scales/composites it to SM_CXSMICON (e.g. 24x24 at 150% DPI) into a
// 32-bit top-down premultiplied BGRA HICON, overlaying a crisp #34C759 emerald
// live dot at bottom-right when active == true.
func createVaneTrayIcon(active bool) uintptr {
	size := resolveSmallTrayIconSize()
	base := loadEmbeddedTrayBaseRGBA()
	pixelBuf := renderTrayIconPixels(base, size, active)
	if len(pixelBuf) != size*size {
		return 0
	}

	hdr := bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:       int32(size),
		BiHeight:      -int32(size), // top-down DIB
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: 0, // BI_RGB
	}
	var bits unsafe.Pointer
	hColor, _, _ := procCreateDIBSection.Call(
		0,
		uintptr(unsafe.Pointer(&hdr)),
		0,
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if hColor == 0 || bits == nil {
		return 0
	}
	defer procDeleteObject.Call(hColor)

	dst := unsafe.Slice((*uint32)(bits), size*size)
	copy(dst, pixelBuf)

	// Win32 CreateBitmap requires 1bpp monochrome scanlines to be WORD/DWORD aligned.
	maskRowBytes := ((size + 31) / 32) * 4
	maskBytes := make([]byte, maskRowBytes*size)
	hMask, _, _ := procCreateBitmap.Call(
		uintptr(size),
		uintptr(size),
		1,
		1,
		uintptr(unsafe.Pointer(&maskBytes[0])),
	)
	if hMask == 0 {
		return 0
	}
	defer procDeleteObject.Call(hMask)

	ii := iconInfo{
		FIcon:    1,
		HbmMask:  hMask,
		HbmColor: hColor,
	}
	hIcon, _, _ := procCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	return hIcon
}

func renderTrayIconPixels(base *image.RGBA, size int, active bool) []uint32 {
	if size <= 0 {
		return nil
	}
	out := make([]uint32, size*size)
	fSize := float64(size)

	// Bottom-right #34C759 emerald status badge geometry (in output pixel coordinates).
	dotCX := 0.79 * fSize
	dotCY := 0.79 * fSize
	rDot := math.Max(2.6, 0.165*fSize)
	rRing := rDot + math.Max(0.85, 0.048*fSize)

	const grid = 4
	const invSamples = 1.0 / float64(grid*grid)

	var sw, sh float64
	if base != nil {
		sw = float64(base.Bounds().Dx())
		sh = float64(base.Bounds().Dy())
	}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var sumR, sumG, sumB, sumA float64
			for sy := 0; sy < grid; sy++ {
				py := float64(y) + (float64(sy)+0.5)/float64(grid)
				v := py / fSize
				for sx := 0; sx < grid; sx++ {
					px := float64(x) + (float64(sx)+0.5)/float64(grid)
					u := px / fSize

					var pr, pg, pb, pa float64
					if base != nil && sw > 0 && sh > 0 {
						pr, pg, pb, pa = samplePremulRGBA(base, u*sw-0.5, v*sh-0.5)
					} else if insideRoundedRect(u, v, 0.06, 0.06, 0.88, 0.88, 0.22) {
						pr, pg, pb, pa = 245, 247, 250, 255
					}

					if !active {
						// Softened calm porcelain state when takeover is OFF.
						lum := 0.299*pr + 0.587*pg + 0.114*pb
						pr = (0.62*pr + 0.38*lum) * 0.88
						pg = (0.62*pg + 0.38*lum) * 0.88
						pb = (0.62*pb + 0.38*lum) * 0.88
						pa *= 0.88
					} else {
						dist := math.Hypot(px-dotCX, py-dotCY)
						if dist <= rDot {
							// Solid #34C759 (R=52, G=199, B=89) emerald indicator dot.
							pr, pg, pb, pa = 52, 199, 89, 255
						} else if dist <= rRing {
							// Crisp white separator rim around emerald dot.
							pr, pg, pb, pa = 255, 255, 255, 255
						}
					}

					sumR += pr
					sumG += pg
					sumB += pb
					sumA += pa
				}
			}

			a := clampByte(sumA * invSamples)
			if a == 0 {
				out[y*size+x] = 0
				continue
			}
			r := minUint32(clampByte(sumR*invSamples), a)
			g := minUint32(clampByte(sumG*invSamples), a)
			b := minUint32(clampByte(sumB*invSamples), a)
			out[y*size+x] = (a << 24) | (r << 16) | (g << 8) | b
		}
	}
	return out
}

func samplePremulRGBA(img *image.RGBA, fx, fy float64) (r, g, b, a float64) {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	if w <= 0 || h <= 0 {
		return 0, 0, 0, 0
	}
	x0 := int(math.Floor(fx))
	y0 := int(math.Floor(fy))
	tx := fx - float64(x0)
	ty := fy - float64(y0)

	r00, g00, b00, a00 := pixelAtClamped(img, x0, y0, w, h)
	r10, g10, b10, a10 := pixelAtClamped(img, x0+1, y0, w, h)
	r01, g01, b01, a01 := pixelAtClamped(img, x0, y0+1, w, h)
	r11, g11, b11, a11 := pixelAtClamped(img, x0+1, y0+1, w, h)

	w00 := (1 - tx) * (1 - ty)
	w10 := tx * (1 - ty)
	w01 := (1 - tx) * ty
	w11 := tx * ty

	r = w00*r00 + w10*r10 + w01*r01 + w11*r11
	g = w00*g00 + w10*g10 + w01*g01 + w11*g11
	b = w00*b00 + w10*b10 + w01*b01 + w11*b11
	a = w00*a00 + w10*a10 + w01*a01 + w11*a11
	return r, g, b, a
}

func pixelAtClamped(img *image.RGBA, x, y, w, h int) (r, g, b, a float64) {
	if x < 0 || x >= w || y < 0 || y >= h {
		return 0, 0, 0, 0
	}
	off := y*img.Stride + x*4
	pix := img.Pix[off : off+4]
	return float64(pix[0]), float64(pix[1]), float64(pix[2]), float64(pix[3])
}

func clampByte(v float64) uint32 {
	n := int(math.Round(v))
	if n <= 0 {
		return 0
	}
	if n >= 255 {
		return 255
	}
	return uint32(n)
}

func minUint32(a, b uint32) uint32 {
	if a < b {
		return a
	}
	return b
}

func insideRoundedRect(x, y, rx, ry, rw, rh, rad float64) bool {
	if x < rx || x > rx+rw || y < ry || y > ry+rh {
		return false
	}
	cx := math.Max(rx+rad, math.Min(x, rx+rw-rad))
	cy := math.Max(ry+rad, math.Min(y, ry+rh-rad))
	dx := x - cx
	dy := y - cy
	return dx*dx+dy*dy <= rad*rad
}
