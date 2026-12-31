// CPU-tool shows RAM, disk space and the two apps that use the most RAM in a bar that
// stays above other windows.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type program struct {
	cfg         config
	bar         overlay
	set         *settings
	now         stats
	alert       alerter
	taskbarMade uint32
	icon        uintptr
	mutex       windows.Handle
	upd         updater
}

var prog program

// selfKey is this program in the app list, whatever its file is called.
var selfKey string

const (
	mutexName   = "CPU-tool-single-instance"
	timerSample = 1
	popClass    = "CPUToolPopup"
	barClass    = "CPUToolBar"
	setClass    = "CPUToolSettings"
)

func init() { runtime.LockOSThread() }

func main() {
	debug.SetGCPercent(50)
	if exe, err := os.Executable(); err == nil {
		selfKey = strings.ToLower(filepath.Base(exe))
		shownOnly[selfKey] = true
	}
	m, err := windows.CreateMutex(nil, false, utf16(mutexName))
	atSignIn := slices.Contains(os.Args[1:], autostartArg)
	if err == windows.ERROR_ALREADY_EXISTS {
		if atSignIn {
			return
		}
		// Starting the app again opens the settings of the copy that is running.
		call(pAllowForeground, uintptr(^uint32(0)))
		for i := 0; i < 30; i++ { // the other copy may still be starting
			if w := call(pFindWindow, uintptr(unsafe.Pointer(utf16(barClass))), 0); w != 0 {
				call(pPostMessage, w, wmOpenSettings, 0, 0)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		return
	}
	if atSignIn && !autostart() {
		return // switched off under Startup apps in Windows
	}
	prog.mutex = m

	var first bool
	prog.cfg, first = loadConfig()
	inst := call(pGetModule, 0)
	prog.icon = call(pLoadImage, inst, 1, 1, 0, 0, 0x8040) // icon resource 1, default size, shared
	proc := windows.NewCallback(wndProc)
	for _, class := range []string{barClass, setClass, popClass} {
		wc := wndClassEx{WndProc: proc, Instance: inst, Icon: prog.icon, Cursor: call(pLoadCursor, 0, 32512), ClassName: utf16(class)}
		wc.Size = uint32(unsafe.Sizeof(wc))
		call(pRegisterClassEx, uintptr(unsafe.Pointer(&wc)))
	}
	name := utf16("TaskbarCreated")
	prog.taskbarMade = uint32(call(pRegisterMessage, uintptr(unsafe.Pointer(name))))
	const wsPopup = 0x80000000
	prog.bar.hwnd = call(pCreateWindowEx, exTopmost|exTransparent|exToolWindow|exLayered|exNoActivate,
		uintptr(unsafe.Pointer(utf16(barClass))), uintptr(unsafe.Pointer(utf16("CPU-tool"))), wsPopup, 0, 0, 8, 8, 0, 0, inst, 0)
	if prog.bar.hwnd == 0 {
		os.Exit(1)
	}
	prog.tray(0)
	prog.tick()
	prog.applyBar()
	prog.setTimer()
	// Windows tells us whenever another window comes to the front, so the bar can go back on top.
	const foreground = 3
	call(pSetWinEventHook, foreground, foreground, 0, windows.NewCallback(func(_, _, _, _, _, _, _ uintptr) uintptr {
		prog.bar.raise()
		return 0
	}), 0, 0, 0)
	if first {
		saveConfig(prog.cfg)
		prog.openSettings()
	}
	refreshAutostart()
	go removeLeftovers()
	if slices.Contains(os.Args[1:], updatedArg) {
		prog.showPopup(stateDone)
	}
	var m2 msg
	for int32(call(pGetMessage, uintptr(unsafe.Pointer(&m2)), 0, 0, 0)) > 0 {
		call(pDispatchMessage, uintptr(unsafe.Pointer(&m2)))
	}
	prog.tray(2)
}

func (p *program) setTimer() {
	call(pSetTimer, p.bar.hwnd, timerSample, uintptr(p.cfg.Interval*1000), 0)
}

func (p *program) tick() {
	p.now = sample(p.cfg)
	if p.cfg.Show {
		p.bar.render(p.now, p.cfg, false)
		p.bar.raise()
	}
	pct := percent(p.now.Used, p.now.Total)
	if p.cfg.Alert && p.alert.check(time.Now(), pct, p.cfg.AlertAt) {
		text := "Mở Cài đặt để xem app nào đang chiếm RAM."
		if len(p.now.Apps) > 0 {
			text = fmt.Sprintf("%s đang dùng nhiều nhất: %s. Bấm để mở Cài đặt.", p.now.Names[0], size(p.now.Apps[0].RAM))
		}
		p.balloon(fmt.Sprintf("RAM đã dùng %d%%", pct), text)
	}
	if p.set != nil {
		p.set.refresh()
	}
	p.autoCheck(time.Now())
}

// applyBar redraws the bar after a setting changed.
func (p *program) applyBar() {
	if p.cfg.Show {
		p.bar.render(p.now, p.cfg, true)
		call(pShowWindow, p.bar.hwnd, 4) // show without taking focus
		p.bar.raise()
	} else {
		call(pShowWindow, p.bar.hwnd, 0)
	}
}

// change edits the settings, saves them and shows the effect at once.
func (p *program) change(f func(c *config)) {
	old := p.cfg
	f(&p.cfg)
	if err := saveConfig(p.cfg); err != nil && p.set != nil {
		p.set.status = "Không lưu được cài đặt: " + err.Error()
	}
	if p.cfg.Interval != old.Interval {
		p.setTimer()
	}
	if p.cfg.AllDisks != old.AllDisks || p.cfg.DiskBusy != old.DiskBusy || p.cfg.Show != old.Show {
		p.now = sample(p.cfg)
	}
	p.applyBar()
}

func (p *program) iconData() notifyIconData {
	n := notifyIconData{Hwnd: p.bar.hwnd, ID: 1, Callback: wmTray, Icon: p.icon}
	n.Size = uint32(unsafe.Sizeof(n))
	return n
}

// tray adds (0) or removes (2) the icon next to the clock.
func (p *program) tray(op uintptr) {
	n := p.iconData()
	n.Flags = 1 | 2 | 4 // message, icon, tip
	copy(n.Tip[:127], windows.StringToUTF16("CPU-tool: bấm để mở Cài đặt"))
	call(pNotifyIcon, op, uintptr(unsafe.Pointer(&n)))
}

func (p *program) balloon(title, text string) {
	n := p.iconData()
	n.Flags = 0x10
	n.InfoFlags = 2 // warning
	copy(n.InfoTitle[:63], windows.StringToUTF16(title))
	copy(n.Info[:255], windows.StringToUTF16(text))
	call(pNotifyIcon, 1, uintptr(unsafe.Pointer(&n)))
}

func (p *program) menu() {
	h := call(pCreatePopupMenu)
	toggle := "Hiện thanh"
	if p.cfg.Show {
		toggle = "Ẩn thanh"
	}
	for i, s := range []string{"Cài đặt", toggle, "", "Thoát"} {
		if s == "" {
			call(pAppendMenu, h, 0x800, 0, 0)
			continue
		}
		call(pAppendMenu, h, 0, uintptr(i+1), uintptr(unsafe.Pointer(utf16(s))))
	}
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	call(pSetForeground, p.bar.hwnd) // otherwise the menu stays open after a click elsewhere
	const returnCmdBottomRight = 0x100 | 0x20 | 0x2
	id := call(pTrackPopupMenu, h, returnCmdBottomRight, uintptr(pt.X), uintptr(pt.Y), 0, p.bar.hwnd, 0)
	call(pDestroyMenu, h)
	switch id {
	case 1:
		p.openSettings()
	case 2:
		p.change(func(c *config) { c.Show = !c.Show })
	case 4:
		p.quit()
	}
}

func (p *program) quit() {
	if p.set != nil {
		call(pDestroyWindow, p.set.hwnd)
	}
	p.closePopup()
	call(pDestroyWindow, p.bar.hwnd)
}

func wndProc(hwnd, message, wparam, lparam uintptr) uintptr {
	if s := prog.set; s != nil && s.hwnd == hwnd {
		if r, done := s.handle(uint32(message), wparam, lparam); done {
			return r
		}
	} else if w := prog.upd.popup; w != nil && w.hwnd == hwnd {
		if r, done := w.handle(uint32(message), wparam, lparam); done {
			return r
		}
	} else if hwnd == prog.bar.hwnd && hwnd != 0 {
		if r, done := prog.handle(uint32(message), wparam, lparam); done {
			return r
		}
	}
	return call(pDefWindowProc, hwnd, message, wparam, lparam)
}

func (p *program) handle(message uint32, wparam, lparam uintptr) (uintptr, bool) {
	switch message {
	case wmTimer:
		p.tick()
	case wmTray:
		const balloonClick = 0x405
		switch uint32(lparam) & 0xffff {
		case wmLButtonUp, balloonClick:
			p.openSettings()
		case wmRButtonUp:
			p.menu()
		}
	case wmRun:
		for {
			select {
			case f := <-onUI:
				f()
				continue
			default:
			}
			break
		}
	case wmOpenSettings:
		p.openSettings()
	case wmNCHitTest:
		if p.bar.unlocked {
			return 2, true // the whole bar acts as a title bar, so it can be dragged
		}
		return ^uintptr(0), true
	case wmExitSizeMove:
		x, y := p.bar.dragged()
		p.change(func(c *config) { c.Custom, c.X, c.Y = true, x, y })
		if p.set != nil {
			p.set.refresh()
		}
	case wmDpiChanged, wmDisplayChange, wmSettingChange:
		if p.cfg.Show {
			p.bar.render(p.now, p.cfg, true)
		}
		return 0, message != wmSettingChange
	case wmDestroy:
		call(pPostQuitMessage, 0)
	case p.taskbarMade:
		p.tray(0) // Explorer restarted
	default:
		return 0, false
	}
	return 0, true
}
