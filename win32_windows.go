package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")

	pRegisterClassEx     = user32.NewProc("RegisterClassExW")
	pCreateWindowEx      = user32.NewProc("CreateWindowExW")
	pDefWindowProc       = user32.NewProc("DefWindowProcW")
	pDestroyWindow       = user32.NewProc("DestroyWindow")
	pShowWindow          = user32.NewProc("ShowWindow")
	pSetWindowPos        = user32.NewProc("SetWindowPos")
	pGetWindowRect       = user32.NewProc("GetWindowRect")
	pGetClientRect       = user32.NewProc("GetClientRect")
	pAdjustWindowRect    = user32.NewProc("AdjustWindowRectExForDpi")
	pGetMessage          = user32.NewProc("GetMessageW")
	pDispatchMessage     = user32.NewProc("DispatchMessageW")
	pPostMessage         = user32.NewProc("PostMessageW")
	pPostQuitMessage     = user32.NewProc("PostQuitMessage")
	pRegisterMessage     = user32.NewProc("RegisterWindowMessageW")
	pFindWindow          = user32.NewProc("FindWindowW")
	pSetTimer            = user32.NewProc("SetTimer")
	pKillTimer           = user32.NewProc("KillTimer")
	pUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	pGetWindowLong       = user32.NewProc("GetWindowLongPtrW")
	pSetWindowLong       = user32.NewProc("SetWindowLongPtrW")
	pGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	pMonitorFromPoint    = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfo      = user32.NewProc("GetMonitorInfoW")
	pInvalidateRect      = user32.NewProc("InvalidateRect")
	pBeginPaint          = user32.NewProc("BeginPaint")
	pEndPaint            = user32.NewProc("EndPaint")
	pLoadCursor          = user32.NewProc("LoadCursorW")
	pLoadImage           = user32.NewProc("LoadImageW")
	pSetForeground       = user32.NewProc("SetForegroundWindow")
	pAllowForeground     = user32.NewProc("AllowSetForegroundWindow")
	pGetForeground       = user32.NewProc("GetForegroundWindow")
	pGetKeyState         = user32.NewProc("GetKeyState")
	pCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	pAppendMenu          = user32.NewProc("AppendMenuW")
	pTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	pDestroyMenu         = user32.NewProc("DestroyMenu")
	pGetCursorPos        = user32.NewProc("GetCursorPos")
	pSetWinEventHook     = user32.NewProc("SetWinEventHook")
	pEnumWindows         = user32.NewProc("EnumWindows")
	pIsWindowVisible     = user32.NewProc("IsWindowVisible")
	pGetWindow           = user32.NewProc("GetWindow")
	pGetWindowPID        = user32.NewProc("GetWindowThreadProcessId")
	pSetCapture          = user32.NewProc("SetCapture")
	pReleaseCapture      = user32.NewProc("ReleaseCapture")
	pDrawText            = user32.NewProc("DrawTextW")

	pDwmSetAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

	pCreateDC     = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC     = gdi32.NewProc("DeleteDC")
	pCreateDIB    = gdi32.NewProc("CreateDIBSection")
	pSelectObject = gdi32.NewProc("SelectObject")
	pDeleteObject = gdi32.NewProc("DeleteObject")
	pCreateFont   = gdi32.NewProc("CreateFontW")
	pSetTextColor = gdi32.NewProc("SetTextColor")
	pSetBkMode    = gdi32.NewProc("SetBkMode")
	pTextOut      = gdi32.NewProc("TextOutW")
	pTextExtent   = gdi32.NewProc("GetTextExtentPoint32W")
	pGdiFlush     = gdi32.NewProc("GdiFlush")
	pBitBlt       = gdi32.NewProc("BitBlt")
	pMemoryStatus = kernel32.NewProc("GlobalMemoryStatusEx")
	pEmptyWS      = kernel32.NewProc("K32EmptyWorkingSet")
	pGetModule    = kernel32.NewProc("GetModuleHandleW")
	pNotifyIcon   = shell32.NewProc("Shell_NotifyIconW")
	pShellExecute = shell32.NewProc("ShellExecuteW")
)

const (
	wmDestroy        = 0x0002
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmDisplayChange  = 0x007E
	wmNCHitTest      = 0x0084
	wmKeyDown        = 0x0100
	wmTimer          = 0x0113
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmRButtonUp      = 0x0205
	wmMouseMove      = 0x0200
	wmCaptureChanged = 0x0215
	wmMouseWheel     = 0x020A
	wmExitSizeMove   = 0x0232
	wmDpiChanged     = 0x02E0
	wmEraseBkgnd     = 0x0014
	wmSettingChange  = 0x001A
	wmTray           = 0x8001
	wmOpenSettings   = 0x8002
	wmRun            = 0x8003

	exTopmost     = 0x00000008
	exTransparent = 0x00000020
	exToolWindow  = 0x00000080
	exLayered     = 0x00080000
	exNoActivate  = 0x08000000
	gwlExStyle    = ^uintptr(19) // -20
)

type (
	point struct{ X, Y int32 }
	rect  struct{ L, T, R, B int32 }
	msg   struct {
		Hwnd           uintptr
		Message        uint32
		WParam, LParam uintptr
		Time           uint32
		Pt             point
		_              uint32
	}
	wndClassEx struct {
		Size, Style                        uint32
		WndProc                            uintptr
		ClsExtra, WndExtra                 int32
		Instance, Icon, Cursor, Background uintptr
		MenuName, ClassName                *uint16
		IconSm                             uintptr
	}
	paintStruct struct {
		DC              uintptr
		Erase           int32
		Paint           rect
		Restore, Update int32
		Reserved        [32]byte
	}
	monitorInfo struct {
		Size          uint32
		Monitor, Work rect
		Flags         uint32
	}
	bitmapInfo struct {
		Size                         uint32
		Width, Height                int32
		Planes, BitCount             uint16
		Compression, SizeImage       uint32
		XPels, YPels                 int32
		ClrUsed, ClrImportant, Color uint32
	}
	blend          struct{ Op, Flags, Alpha, Format byte }
	notifyIconData struct {
		Size                uint32
		Hwnd                uintptr
		ID, Flags, Callback uint32
		Icon                uintptr
		Tip                 [128]uint16
		State, StateMask    uint32
		Info                [256]uint16
		Version             uint32
		InfoTitle           [64]uint16
		InfoFlags           uint32
		GUID                windows.GUID
		BalloonIcon         uintptr
	}
	memoryStatus struct {
		Length, Load                                                                uint32
		TotalPhys, AvailPhys, TotalPage, AvailPage, TotalVirtual, AvailVirtual, Ext uint64
	}
)

// call invokes a Win32 function. The directive keeps pointers passed as uintptr alive.
//
//go:uintptrescapes
func call(p *windows.LazyProc, a ...uintptr) uintptr {
	r, _, _ := p.Call(a...)
	return r
}

func ptr[T any](p *T) uintptr { return uintptr(unsafe.Pointer(p)) }

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		p, _ = windows.UTF16PtrFromString("?")
	}
	return p
}

func dpiScale(hwnd uintptr) float64 {
	if d := call(pGetDpiForWindow, hwnd); d != 0 {
		return float64(d) / 96
	}
	return 1
}

// monitorAt returns the work area of the monitor nearest to a point.
func monitorAt(x, y int) rect {
	h := call(pMonitorFromPoint, uintptr(uint32(int32(x)))|uintptr(uint32(int32(y)))<<32, 2)
	mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	call(pGetMonitorInfo, h, uintptr(unsafe.Pointer(&mi)))
	return mi.Work
}

func colorRef(c uint32) uintptr { return uintptr(c>>16&0xff | c&0xff00 | c&0xff<<16) }

// canvas is a 32-bit bitmap drawn on both by GDI (text) and directly (shapes).
type canvas struct {
	dc, bmp, old uintptr
	px           []uint32
	w, h         int
	fonts        map[[3]int]uintptr
}

func newCanvas(w, h int) *canvas {
	c := &canvas{w: w, h: h, fonts: map[[3]int]uintptr{}}
	c.dc = call(pCreateDC, 0)
	bi := bitmapInfo{Size: 40, Width: int32(w), Height: int32(-h), Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	c.bmp = call(pCreateDIB, c.dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if c.bmp == 0 || bits == nil {
		call(pDeleteDC, c.dc)
		return nil
	}
	c.old = call(pSelectObject, c.dc, c.bmp)
	c.px = unsafe.Slice((*uint32)(bits), w*h)
	call(pSetBkMode, c.dc, 1)
	return c
}

func (c *canvas) free() {
	if c == nil {
		return
	}
	call(pSelectObject, c.dc, c.old)
	call(pDeleteObject, c.bmp)
	call(pDeleteDC, c.dc)
	for _, f := range c.fonts {
		call(pDeleteObject, f)
	}
	c.px = nil
}

// font selects Segoe UI at a pixel height. quality 4 is greyscale antialiasing, 5 is ClearType.
func (c *canvas) font(px, weight, quality int) {
	k := [3]int{px, weight, quality}
	f := c.fonts[k]
	if f == 0 {
		f = call(pCreateFont, uintptr(-px), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, uintptr(quality), 0, uintptr(unsafe.Pointer(utf16("Segoe UI"))))
		c.fonts[k] = f
	}
	call(pSelectObject, c.dc, f)
}

func (c *canvas) measure(s string) (int, int) {
	u, _ := windows.UTF16FromString(s)
	var sz point
	call(pTextExtent, c.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	return int(sz.X), int(sz.Y)
}

func (c *canvas) textOut(x, y int, s string, color uint32) {
	u, _ := windows.UTF16FromString(s)
	call(pSetTextColor, c.dc, colorRef(color))
	call(pTextOut, c.dc, uintptr(x), uintptr(y), uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1))
}
