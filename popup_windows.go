package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const updatedArg = "--updated"

// updater looks for new versions and holds the popup in the corner of the screen.
type updater struct {
	popup    *popup
	rel      release
	checking bool
	next     time.Time // earliest time of the next automatic check
	cancel   context.CancelFunc
}

// onUI carries work from goroutines to the window thread.
var onUI = make(chan func(), 64)

func runOnUI(f func()) {
	onUI <- f
	call(pPostMessage, prog.bar.hwnd, wmRun, 0, 0)
}

func (p *program) autoCheck(now time.Time) {
	if !p.cfg.Update || p.upd.popup != nil {
		return
	}
	if p.upd.next.IsZero() { // leave Windows alone while it is still starting
		p.upd.next = now.Add(20 * time.Second)
		if last := time.Unix(p.cfg.LastCheck, 0); last.Before(now) && now.Sub(last) < 24*time.Hour {
			p.upd.next = last.Add(24 * time.Hour)
		}
	}
	if now.After(p.upd.next) {
		p.upd.next = now.Add(time.Hour) // when there is no answer
		p.checkUpdate(false)
	}
}

// checkUpdate asks GitHub. asked is true when the person pressed the button and wants an answer.
func (p *program) checkUpdate(asked bool) {
	say := func(s string) {
		if asked && p.set != nil {
			p.set.status = s
			p.set.refresh()
		}
	}
	say("Đang kiểm tra…")
	if p.upd.checking {
		return
	}
	p.upd.checking = true
	go func() {
		r, err := latest(context.Background(), releaseURL)
		runOnUI(func() {
			p.upd.checking = false
			if err != nil {
				say("Không kiểm tra được bản mới. Bạn kiểm tra mạng rồi thử lại.")
				return
			}
			now := time.Now()
			p.cfg.LastCheck, p.upd.next = now.Unix(), now.Add(24*time.Hour)
			saveConfig(p.cfg)
			if !newer(r.Version, version) {
				say("Bạn đang dùng bản mới nhất.")
				return
			}
			say("")
			if p.upd.cancel == nil { // not while an update is being installed
				p.upd.rel = r
				p.showPopup(stateOffer)
			}
		})
	}()
}

func (p *program) install() {
	exe, err := os.Executable()
	if err != nil {
		p.failed(err)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.upd.cancel = cancel
	p.showPopup(stateLoading)
	r, fresh := p.upd.rel, exe+".new"
	go func() {
		var shown time.Time
		err := download(ctx, r, fresh, func(done int64) {
			if time.Since(shown) < 100*time.Millisecond {
				return
			}
			shown = time.Now()
			runOnUI(func() {
				if w := p.upd.popup; w != nil && w.state == stateLoading {
					w.done = done
					w.refresh()
				}
			})
		})
		runOnUI(func() {
			stopped := ctx.Err() != nil
			cancel()
			p.upd.cancel = nil
			switch {
			case stopped:
				os.Remove(fresh)
			case err != nil:
				p.failed(err)
			default:
				p.restart(exe, fresh)
			}
		})
	}()
}

// restart replaces the program file and starts it again.
func (p *program) restart(exe, fresh string) {
	if err := swap(exe, fresh); err != nil {
		os.Remove(fresh)
		p.failed(err)
		return
	}
	windows.CloseHandle(p.mutex) // the new copy must not think we are still running
	if err := exec.Command(exe, updatedArg).Start(); err != nil {
		os.Remove(exe)
		err = errors.Join(err, os.Rename(exe+".old", exe))
		p.mutex, _ = windows.CreateMutex(nil, false, utf16(mutexName))
		p.failed(err)
		return
	}
	p.quit()
}

func (p *program) failed(err error) {
	p.showPopup(stateFailed)
	p.upd.popup.problem = "Không tải được bản mới. Bạn kiểm tra mạng rồi thử lại."
	if errors.Is(err, fs.ErrPermission) {
		p.upd.popup.problem = "Windows không cho thay file trong thư mục này. Bạn chuyển CPU-tool sang thư mục khác, như Downloads, rồi thử lại."
	}
	p.upd.popup.refresh()
}

// removeLeftovers deletes the previous version once it has stopped running.
func removeLeftovers() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	os.Remove(exe + ".new")
	for i := 0; i < 20; i++ {
		if err := os.Remove(exe + ".old"); err == nil || errors.Is(err, fs.ErrNotExist) {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

type popupState int

const (
	stateOffer popupState = iota
	stateLoading
	stateDone
	stateFailed
)

type popup struct {
	ui
	state   popupState
	done    int64
	problem string
}

const popW = 420.0

func (p *program) closePopup() {
	if w := p.upd.popup; w != nil {
		call(pDestroyWindow, w.hwnd)
	}
}

func (p *program) showPopup(state popupState) {
	w := p.upd.popup
	if w == nil {
		w = &popup{}
		const wsPopup = 0x80000000
		p.upd.popup = w
		w.hwnd = call(pCreateWindowEx, exTopmost|exToolWindow, uintptr(unsafe.Pointer(utf16(popClass))), uintptr(unsafe.Pointer(utf16("Cập nhật CPU-tool"))),
			wsPopup, 0, 0, 10, 10, 0, 0, call(pGetModule, 0), 0)
		round := int32(2) // rounded corners on Windows 11, ignored before
		if pDwmSetAttribute.Find() == nil {
			call(pDwmSetAttribute, w.hwnd, 33, uintptr(unsafe.Pointer(&round)), 4)
		}
	}
	w.state, w.done, w.focus = state, 0, ""
	w.place()
	call(pShowWindow, w.hwnd, 4) // without taking focus from what the person is doing
}

func (w *popup) body() []string {
	switch w.state {
	case stateOffer:
		if len(prog.upd.rel.Notes) == 0 {
			return []string{"Bạn đang dùng " + version + "."}
		}
		lines := []string{"Bạn đang dùng " + version + ". Bản mới có:"}
		for _, n := range prog.upd.rel.Notes {
			lines = append(lines, "• "+n)
		}
		return lines
	case stateLoading:
		mb := func(n int64) string { return strings.Replace(fmt.Sprintf("%.1f", float64(n)/(1<<20)), ".", ",", 1) }
		return []string{fmt.Sprintf("Đang tải %s/%s MB. App sẽ tự mở lại sau vài giây.", mb(w.done), mb(prog.upd.rel.Size))}
	case stateDone:
		return []string{"Cài đặt của bạn vẫn được giữ nguyên."}
	}
	return nil
}

func (w *popup) height() float64 {
	h := 22 + 24 + 14 + 14 + 44 + 22 + 21*float64(len(w.body()))
	switch w.state {
	case stateLoading:
		h += 22
	case stateFailed:
		h += 63
	}
	return h
}

// place puts the popup next to the clock.
func (w *popup) place() {
	a := monitorAt(0, 0)
	w.scale = dpiScale(w.hwnd)
	pw, ph := int32(popW*w.scale), int32(w.height()*w.scale)
	gap := int32(12 * w.scale)
	call(pSetWindowPos, w.hwnd, ^uintptr(0), uintptr(a.R-pw-gap), uintptr(a.B-ph-gap), uintptr(pw), uintptr(ph), 0x10)
	w.refresh()
}

func (w *popup) handle(message uint32, wparam, lparam uintptr) (uintptr, bool) {
	switch message {
	case wmEraseBkgnd:
		return 1, true
	case wmPaint:
		w.paint(w.draw)
	case wmLButtonDown:
		w.click(lparam)
		w.refresh()
	case wmKeyDown:
		const tabKey, enter, space = 9, 13, 32
		switch wparam {
		case tabKey:
			w.tab()
		case enter, space:
			if i := w.focused(); i >= 0 {
				w.hits[i].do()
			}
		}
		w.keyboard = true
		w.refresh()
	case wmDpiChanged, wmDisplayChange, wmSettingChange:
		w.place()
	case wmClose:
		w.dismiss()
	case wmDestroy:
		w.cv.free()
		prog.upd.popup = nil
	default:
		return 0, false
	}
	return 0, true
}

func (w *popup) dismiss() {
	if prog.upd.cancel != nil {
		prog.upd.cancel()
	}
	prog.closePopup()
}

func (w *popup) draw() {
	h := w.height()
	w.box(0, 0, popW+4, h+4, 0, 0xb9bfc6)
	b := 1 / w.scale
	w.box(b, b, float64(w.cv.w)/w.scale-2*b, float64(w.cv.h)/w.scale-2*b, 0, white)
	v := prog.upd.rel.Version
	title := [...]string{"Có bản mới: CPU-tool " + v, "Đang cập nhật lên " + v, "Đã cập nhật lên " + version, "Chưa cập nhật được"}[w.state]
	const pad = 24.0
	w.text(pad, 22, popW-2*pad, 24, title, 18, 700, ink, left)
	y := 22.0 + 24 + 14
	for _, l := range w.body() {
		w.text(pad, y, popW-2*pad, 21, l, 14, 400, ink, left)
		y += 21
	}
	switch w.state {
	case stateLoading:
		full := popW - 2*pad
		w.box(pad, y+14, full, 8, 4, hair)
		if part := float64(w.done) / float64(max(1, prog.upd.rel.Size)); part > 0 {
			w.box(pad, y+14, max(8, full*min(1, part)), 8, 4, accent)
		}
	case stateFailed:
		w.para(pad, y, popW-2*pad, 63, w.problem+" Bản "+version+" vẫn chạy bình thường.", 14, ink)
	}
	second, first, do := "", "", func() {}
	switch w.state {
	case stateOffer:
		second, first, do = "Để sau", "OK, cập nhật", prog.install
	case stateLoading:
		second = "Huỷ"
	case stateDone:
		second = "Đóng"
	case stateFailed:
		second, first, do = "Để sau", "Thử lại", prog.install
	}
	x := popW - pad
	if first != "" {
		x -= w.width(first, 14, 600) + 34
		w.button("ok", x, h-66, 44, first, primary, do)
		x -= 10
	}
	x -= w.width(second, 14, 600) + 34
	w.button("later", x, h-66, 44, second, plain, w.dismiss)
}
