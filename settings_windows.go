package main

import (
	"fmt"
	"math"
	"runtime/debug"
	"strconv"
	"unsafe"
)

const (
	ink    = 0x17191c
	grey   = 0x5a6068
	hair   = 0xdfe2e6
	accent = 0x0b5cab
	deep   = 0x083f77
	tint   = 0xdbe8f5
	side   = 0xf1f3f5
	edge   = 0x9aa1a9
	danger = 0xa3231a

	setW, setH = 900.0, 600.0
	rowsShown  = 5
)

// hit is something that can be clicked or reached with Tab.
type hit struct {
	id         string
	x, y, w, h float64
	do         func()
	step       func(d int) // left and right arrow keys
}

type dialog struct {
	title, body, ok string
	danger          bool
	do              func()
}

// ui is a window that is drawn by hand: its bitmap, its controls and the keyboard focus.
type ui struct {
	hwnd     uintptr
	cv       *canvas
	scale    float64
	hits     []hit
	focus    string
	keyboard bool
	mouseX   float64
}

// paint answers WM_PAINT.
func (s *ui) paint(draw func()) {
	var ps paintStruct
	dc := call(pBeginPaint, s.hwnd, uintptr(unsafe.Pointer(&ps)))
	var r rect
	call(pGetClientRect, s.hwnd, uintptr(unsafe.Pointer(&r)))
	if s.cv == nil || s.cv.w != int(r.R) || s.cv.h != int(r.B) {
		s.cv.free()
		s.cv = nil
		if r.R > 0 && r.B > 0 {
			s.cv = newCanvas(int(r.R), int(r.B))
		}
	}
	if s.cv != nil {
		s.hits = s.hits[:0]
		draw()
		call(pBitBlt, dc, 0, 0, uintptr(r.R), uintptr(r.B), s.cv.dc, 0, 0, 0x00CC0020)
	}
	call(pEndPaint, s.hwnd, uintptr(unsafe.Pointer(&ps)))
}

// click runs the control under the mouse.
func (s *ui) click(lparam uintptr) {
	s.keyboard = false
	x, y := float64(int16(lparam))/s.scale, float64(int16(lparam>>16))/s.scale
	s.mouseX = x
	for i := len(s.hits) - 1; i >= 0; i-- {
		if h := s.hits[i]; x >= h.x && x < h.x+h.w && y >= h.y && y < h.y+h.h {
			s.focus = h.id
			h.do()
			break
		}
	}
}

func (s *ui) focused() int {
	for i, h := range s.hits {
		if h.id == s.focus {
			return i
		}
	}
	return -1
}

// tab moves the keyboard focus, backwards with Shift.
func (s *ui) tab() {
	if len(s.hits) == 0 {
		return
	}
	at, step := s.focused(), 1
	if int16(call(pGetKeyState, 16)) < 0 {
		at, step = max(at, 0), len(s.hits)-1
	}
	s.focus = s.hits[(at+step)%len(s.hits)].id
}

// settings is the settings window. It is drawn from scratch on every change and
// destroyed when closed, so it costs no RAM while hidden.
type settings struct {
	ui
	page     int
	selected string
	scroll   int
	status   string
	ask      *dialog
	after    func()

	// A slider being dragged.
	value   int
	drag    func(x float64)
	release func()
}

const timerAfter = 2

func (p *program) openSettings() {
	if p.set != nil {
		call(pShowWindow, p.set.hwnd, 9)
		call(pSetForeground, p.set.hwnd)
		return
	}
	var pt point
	call(pGetCursorPos, uintptr(unsafe.Pointer(&pt)))
	a := monitorAt(int(pt.X), int(pt.Y))
	s := &settings{}
	p.set = s
	const style = 0x00C00000 | 0x00080000 | 0x00020000 // caption, system menu, minimise box
	s.hwnd = call(pCreateWindowEx, 0, uintptr(unsafe.Pointer(utf16(setClass))), uintptr(unsafe.Pointer(utf16("CPU-tool · Cài đặt"))),
		style, uintptr(a.L+20), uintptr(a.T+20), 400, 300, 0, 0, call(pGetModule, 0), 0)
	if s.hwnd == 0 {
		p.set = nil
		return
	}
	s.fit(a)
	call(pShowWindow, s.hwnd, 5)
	call(pSetForeground, s.hwnd)
}

// fit sizes the window for the monitor, shrinking it when the screen is small.
func (s *settings) fit(a rect) {
	d := dpiScale(s.hwnd)
	s.scale = min(d, float64(a.R-a.L)/(setW+20), float64(a.B-a.T)/(setH+50))
	r := rect{0, 0, int32(setW * s.scale), int32(setH * s.scale)}
	call(pAdjustWindowRect, uintptr(unsafe.Pointer(&r)), 0x00CA0000, 0, 0, uintptr(d*96))
	w, h := r.R-r.L, r.B-r.T
	call(pSetWindowPos, s.hwnd, 0, uintptr(a.L+(a.R-a.L-w)/2), uintptr(a.T+(a.B-a.T-h)/2), uintptr(w), uintptr(h), 0x14)
	s.cv.free()
	s.cv = nil
	s.refresh()
}

func (s *ui) refresh() { call(pInvalidateRect, s.hwnd, 0, 0) }

// later runs f once, after Windows had time to act on a request.
func (s *settings) later(ms int, f func()) {
	s.after = f
	call(pSetTimer, s.hwnd, timerAfter, uintptr(ms), 0)
}

func (s *settings) handle(message uint32, wparam, lparam uintptr) (uintptr, bool) {
	switch message {
	case wmEraseBkgnd:
		return 1, true
	case wmPaint:
		s.paint(s.draw)
	case wmLButtonDown:
		s.click(lparam)
		s.refresh()
	case wmMouseMove:
		if s.drag != nil {
			s.drag(float64(int16(lparam)) / s.scale)
			s.refresh()
		}
	case wmLButtonUp:
		if s.drag != nil {
			call(pReleaseCapture)
		}
	case wmCaptureChanged: // let go, or another window took over
		if s.drag != nil {
			s.drag = nil
			s.release()
			s.refresh()
		}
	case wmMouseWheel:
		if s.page == 0 && s.ask == nil {
			if int16(wparam>>16) < 0 {
				s.scroll++
			} else {
				s.scroll--
			}
			s.refresh()
		}
	case wmKeyDown:
		s.key(wparam)
	case wmTimer:
		if wparam == timerAfter {
			call(pKillTimer, s.hwnd, timerAfter)
			if f := s.after; f != nil {
				s.after = nil
				f()
			}
			s.refresh()
		}
	case wmDpiChanged, wmDisplayChange:
		var r rect
		call(pGetWindowRect, s.hwnd, uintptr(unsafe.Pointer(&r)))
		s.fit(monitorAt(int(r.L+r.R)/2, int(r.T+r.B)/2))
	case wmDestroy:
		s.cv.free()
		prog.set = nil
		if prog.bar.unlocked {
			prog.bar.setUnlocked(false)
			prog.applyBar()
		}
		debug.FreeOSMemory()
	default:
		return 0, false
	}
	return 0, true
}

func (s *settings) key(k uintptr) {
	const tabKey, enter, esc, space, leftKey, up, rightKey, down = 9, 13, 27, 32, 37, 38, 39, 40
	at := s.focused()
	switch k {
	case tabKey:
		s.tab()
	case enter, space:
		s.keyboard = true
		if at >= 0 {
			s.hits[at].do()
		}
	case esc:
		if s.ask != nil {
			s.ask = nil
		} else {
			call(pPostMessage, s.hwnd, wmClose, 0, 0)
		}
	case leftKey, rightKey:
		if at < 0 || s.hits[at].step == nil {
			return
		}
		if k == leftKey {
			s.hits[at].step(-1)
		} else {
			s.hits[at].step(1)
		}
	case up, down:
		if s.page != 0 || s.ask != nil {
			return
		}
		for i, a := range prog.now.Apps {
			if a.Key != s.selected {
				continue
			}
			n := i + 1
			if k == up {
				n = i - 1
			}
			if n >= 0 && n < len(prog.now.Apps) {
				s.pick(prog.now.Apps[n].Key)
				s.scroll = max(min(s.scroll, n), n-rowsShown+1)
			}
			break
		}
	default:
		return
	}
	s.keyboard = true
	s.refresh()
}

func (s *settings) pick(key string) {
	if key != s.selected {
		s.selected, s.status = key, ""
	}
}

// Drawing. All coordinates are in design units and scaled here.

func (s *ui) box(x, y, w, h, r float64, c uint32) {
	call(pGdiFlush)
	k := s.scale
	// Snap to whole pixels so straight edges stay sharp.
	x0, y0, x1, y1 := math.Round(x*k), math.Round(y*k), math.Round((x+w)*k), math.Round((y+h)*k)
	x1, y1 = max(x1, x0+1), max(y1, y0+1)
	cv := s.cv
	for yy := max(0, int(y0)); yy < min(cv.h, int(y1)); yy++ {
		row := cv.px[yy*cv.w : (yy+1)*cv.w]
		for xx := max(0, int(x0)); xx < min(cv.w, int(x1)); xx++ {
			a := 1.0
			if r > 0 {
				a = clamp(.5 - roundDist(float64(xx)+.5, float64(yy)+.5, x0, y0, x1-x0, y1-y0, r*k))
			}
			if a >= 1 {
				row[xx] = c
			} else if a > 0 {
				row[xx] = mix(row[xx], c, a)
			}
		}
	}
}

func mix(a, b uint32, t float64) uint32 {
	ch := func(s uint) uint32 {
		x, y := float64(a>>s&255), float64(b>>s&255)
		return uint32(x+(y-x)*t+.5) << s
	}
	return ch(16) | ch(8) | ch(0)
}

func (s *ui) frame(x, y, w, h, r float64, border, fill uint32) {
	s.box(x, y, w, h, r, border)
	b := math.Max(1, math.Round(s.scale)) / s.scale
	s.box(x+b, y+b, w-2*b, h-2*b, r-b, fill)
}

const (
	left   = 0
	center = 1
	right  = 2
)

// text draws one line, vertically centred in h. It returns the width.
func (s *ui) text(x, y, w, h float64, str string, px float64, weight int, c uint32, align int) float64 {
	s.cv.font(int(math.Round(px*s.scale)), weight, 5)
	tw, th := s.cv.measure(str)
	for tw > int(w*s.scale)+1 && len([]rune(str)) > 2 {
		str = shorten(str, len([]rune(str))-1)
		tw, th = s.cv.measure(str)
	}
	tx := x * s.scale
	switch align {
	case center:
		tx += (w*s.scale - float64(tw)) / 2
	case right:
		tx += w*s.scale - float64(tw)
	}
	s.cv.textOut(int(math.Round(tx)), int(math.Round((y+h/2)*s.scale-float64(th)/2)), str, c)
	return float64(tw) / s.scale
}

func (s *ui) para(x, y, w, h float64, str string, px float64, c uint32) {
	s.cv.font(int(math.Round(px*s.scale)), 400, 5)
	call(pSetTextColor, s.cv.dc, colorRef(c))
	k := s.scale
	r := rect{int32(x * k), int32(y * k), int32((x + w) * k), int32((y + h) * k)}
	const wordBreakNoPrefixEllipsis = 0x10 | 0x800 | 0x8000 | 0x2000
	call(pDrawText, s.cv.dc, uintptr(unsafe.Pointer(utf16(str))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), wordBreakNoPrefixEllipsis)
}

func (s *ui) width(str string, px float64, weight int) float64 {
	s.cv.font(int(math.Round(px*s.scale)), weight, 5)
	w, _ := s.cv.measure(str)
	return float64(w) / s.scale
}

// spot registers a control and draws the keyboard focus ring behind it.
func (s *ui) spot(id string, x, y, w, h, r float64, do func()) {
	s.hits = append(s.hits, hit{id: id, x: x, y: y, w: w, h: h, do: do})
	if s.keyboard && s.focus == id {
		s.frame(x-4, y-4, w+8, h+8, r+4, ink, s.under(x-4, y-4))
	}
}

func (s *ui) under(x, y float64) uint32 {
	xx, yy := int(x*s.scale), int(y*s.scale)
	if xx < 0 || yy < 0 || xx >= s.cv.w || yy >= s.cv.h {
		return white
	}
	return s.cv.px[yy*s.cv.w+xx] & 0xffffff
}

type look int

const (
	plain look = iota
	primary
	dangerous
	disabled
)

func (s *ui) button(id string, x, y, h float64, label string, l look, do func()) float64 {
	w := s.width(label, 14, 600) + 34
	border, fill, text := uint32(edge), uint32(white), uint32(ink)
	switch l {
	case primary:
		border, fill, text = accent, accent, white
	case dangerous:
		border, text = 0xc9746d, danger
	case disabled:
		border, fill, text = hair, side, 0x7b828a
	}
	if l != disabled {
		s.spot(id, x, y, w, h, 6, do)
	}
	s.frame(x, y, w, h, 6, border, fill)
	s.text(x, y, w, h, label, 14, 600, text, center)
	return w
}

func (s *settings) draw() {
	s.box(0, 0, setW+4, setH+4, 0, white)
	s.box(0, 0, 212, setH+4, 0, side)
	for i, t := range []string{"Giải phóng RAM", "Thanh hiển thị", "Cảnh báo, khởi động"} {
		y := 16 + float64(i)*48
		s.spot("nav"+t, 12, y, 188, 44, 6, func() { s.page, s.status = i, "" })
		if i == s.page {
			s.box(12, y, 188, 44, 6, tint)
			s.text(26, y, 170, 44, t, 15, 600, deep, left)
		} else {
			s.text(26, y, 170, 44, t, 15, 400, ink, left)
		}
	}
	switch s.page {
	case 0:
		s.pageRAM()
	case 1:
		s.pageBar()
	case 2:
		s.pageAlert()
	}
	if s.ask != nil {
		s.drawDialog()
	}
}

const px0, px1 = 240.0, 872.0 // left and right edge of the page content

func (s *settings) title(t string) { s.text(px0, 22, 420, 32, t, 24, 700, ink, left) }

func (s *settings) pageRAM() {
	n := prog.now
	s.title("Giải phóng RAM")
	v := number(n.Used) + "/" + number(n.Total) + " GB"
	vw := s.text(px0, 26, px1-px0, 28, v, 15, 700, ink, right)
	s.text(px0, 26, px1-px0-vw-6, 28, "Đang dùng", 15, 400, grey, right)

	const c1 = 555.0
	y := 70.0
	s.text(px0+12, y, 200, 34, "Ứng dụng", 13, 600, grey, left)
	s.text(c1, y, 100, 34, "RAM", 13, 600, grey, left)
	s.text(px1-112, y, 100, 34, "Tiến trình", 13, 600, grey, right)
	y += 34
	s.box(px0, y-1, px1-px0, 1, 0, hair)

	total := min(len(n.Apps), 30)
	s.scroll = max(0, min(s.scroll, total-rowsShown))
	var sel *app
	for i := range n.Apps {
		if n.Apps[i].Key == s.selected {
			sel = &n.Apps[i]
		}
	}
	if sel == nil && total > 0 {
		sel = &n.Apps[0]
		s.selected = sel.Key
	}
	for i := s.scroll; i < min(total, s.scroll+rowsShown); i++ {
		a := n.Apps[i]
		s.spot("row"+a.Key, px0, y, px1-px0, 44, 0, func() { s.pick(a.Key) })
		weight := 400
		if a.Key == s.selected {
			s.box(px0, y, px1-px0, 44, 0, tint)
			weight = 600
		}
		s.text(px0+12, y, c1-px0-24, 44, fullName(a), 14, weight, ink, left)
		s.text(c1, y, 62, 44, size(a.RAM), 14, 600, ink, left)
		s.box(c1+70, y+18, max(3, 110*float64(a.RAM)/float64(max(1, n.Apps[0].RAM))), 8, 2, accent)
		s.text(px1-112, y, 100, 44, strconv.Itoa(len(a.Procs)), 14, 400, ink, right)
		s.box(px0, y+43, px1-px0, 1, 0, hair)
		y += 44
	}
	if total > rowsShown { // scroll bar
		track := 44.0 * rowsShown
		s.box(px1+6, 104+track*float64(s.scroll)/float64(total), 4, track*rowsShown/float64(total), 2, edge)
	}

	y = 340
	hint := "Đóng ứng dụng là cách giải phóng RAM thật sự. Nút Buộc tắt chỉ dùng khi ứng dụng bị treo, vì sẽ mất phần chưa lưu."
	if sel != nil {
		name, key := fullName(*sel), sel.Key
		l1, l2 := primary, dangerous
		if protected(key) {
			l1, l2 = disabled, disabled
			hint = name + " là một phần của Windows nên không đóng được ở đây."
			if key == selfKey {
				hint = "Muốn thoát CPU-tool, bấm chuột phải vào biểu tượng của nó cạnh đồng hồ rồi chọn Thoát."
			}
		}
		w := s.button("close", px0, y, 44, "Đóng "+shorten(name, 28)+"…", l1, func() { s.askClose(key, name) })
		s.button("kill", px0+w+10, y, 44, "Buộc tắt…", l2, func() { s.askKill(key, name) })
	}
	color := uint32(grey)
	if s.status != "" {
		hint, color = s.status, ink
	}
	s.para(px0, y+54, px1-px0, 40, hint, 13, color)

	y = 458
	s.box(px0, y, px1-px0, 1, 0, hair)
	bw := s.width("Thu gọn ngay", 14, 600) + 34
	s.text(px0, y+16, 400, 20, "Thu gọn app chạy nền", 14, 700, ink, left)
	s.para(px0, y+39, px1-px0-bw-24, 60, "Không đóng gì cả. RAM giảm tạm thời rồi tăng lại khi bạn mở lại app, và app có thể chậm vài giây.", 13, grey)
	s.button("trim", px1-bw, y+28, 44, "Thu gọn ngay", plain, s.trim)
}

func (s *settings) askClose(key, name string) {
	s.ask = &dialog{"Đóng " + name + "?", "CPU-tool sẽ yêu cầu app đóng, giống như bạn bấm nút X. Nếu có phần chưa lưu, hãy lưu trước hoặc trả lời khi app hỏi.", "Đóng ứng dụng", false, func() {
		a, ok := find(key)
		if !ok {
			s.status = name + " đã tắt rồi."
			return
		}
		before, _ := memory()
		if askToClose(a) == 0 {
			s.status = name + " không có cửa sổ nào đóng được. App có thể đang ẩn ở khay cạnh đồng hồ hoặc chạy bằng quyền quản trị."
			return
		}
		s.status = "Đã yêu cầu " + name + " đóng…"
		s.later(4000, func() { s.report(key, name, before) })
	}}
	s.focus = "cancel"
}

func (s *settings) askKill(key, name string) {
	s.ask = &dialog{"Buộc tắt " + name + "?", "Mọi thứ chưa lưu trong app này sẽ mất. Chỉ nên dùng khi app bị treo và không đóng được bằng cách thường.", "Buộc tắt", true, func() {
		a, ok := find(key)
		if !ok {
			s.status = name + " đã tắt rồi."
			return
		}
		before, _ := memory()
		if _, failed := kill(a); failed > 0 {
			s.status = fmt.Sprintf("Windows không cho tắt %d tiến trình của %s. App có thể đang chạy bằng quyền quản trị.", failed, name)
			return
		}
		s.status = "Đang tắt " + name + "…"
		s.later(2000, func() { s.report(key, name, before) })
	}}
	s.focus = "cancel"
}

func (s *settings) report(key, name string, before uint64) {
	if a, ok := find(key); ok {
		s.status = fmt.Sprintf("%s vẫn còn chạy (%s). App có thể đang hỏi lưu file, hoặc tiếp tục chạy ngầm.", name, size(a.RAM))
	} else {
		after, _ := memory()
		s.status = fmt.Sprintf("Đã đóng %s. RAM đang dùng: trước %s GB, giờ %s GB.", name, number(before), number(after))
	}
	prog.tick()
}

func (s *settings) trim() {
	before, _ := memory()
	n := trimBackground()
	s.status = "Đang thu gọn…"
	s.later(1500, func() {
		after, _ := memory()
		s.status = fmt.Sprintf("Đã thu gọn %d tiến trình. RAM đang dùng: trước %s GB, giờ %s GB. Số này sẽ tăng lại khi bạn dùng các app đó.", n, number(before), number(after))
		prog.tick()
	})
}

// option starts a settings row and returns the y of the next one.
func (s *settings) option(y float64, label, sub string, control float64) float64 {
	const h = 52.0
	if sub == "" {
		s.text(px0, y, px1-px0-control-16, h, label, 15, 400, ink, left)
	} else {
		s.text(px0, y+5, px1-px0-control-16, 22, label, 15, 400, ink, left)
		s.text(px0, y+27, px1-px0-control-16, 20, sub, 13, 400, grey, left)
	}
	s.box(px0, y+h-1, px1-px0, 1, 0, hair)
	return y + h
}

func (s *settings) toggle(y float64, label, sub string, on bool, do func(on bool)) float64 {
	next := s.option(y, label, sub, 44)
	x := px1 - 44
	s.spot(label, x, y+14, 44, 24, 12, func() { do(!on) })
	s.hits[len(s.hits)-1].y, s.hits[len(s.hits)-1].h = y+4, 44
	track, knob := uint32(0x7b828a), x+3
	if on {
		track, knob = accent, x+23
	}
	s.box(x, y+14, 44, 24, 12, track)
	s.box(knob, y+17, 18, 18, 9, white)
	return next
}

func (s *settings) choice(y float64, label string, opts []string, at int, do func(i int)) float64 {
	ws, total := make([]float64, len(opts)), 0.0
	for i, o := range opts {
		ws[i] = math.Ceil(s.width(o, 14, 600)) + 26
		total += ws[i]
	}
	next := s.option(y, label, "", total)
	x := px1 - total
	s.frame(x, y+7, total, 38, 6, edge, white)
	for i, o := range opts {
		s.spot(label+o, x, y+7, ws[i], 38, 6, func() { do(i) })
		if i == at {
			s.box(x, y+7, ws[i], 38, 6, accent)
			s.text(x, y+7, ws[i], 38, o, 14, 600, white, center)
		} else {
			s.text(x, y+7, ws[i], 38, o, 14, 400, ink, center)
		}
		x += ws[i]
	}
	return next
}

// slider sets a percentage in steps of 5. live runs while dragging, done when let go.
func (s *settings) slider(y float64, label, sub string, v, lo, hi int, live func(v int), done func()) float64 {
	const w = 180.0
	next := s.option(y, label, sub, w+54)
	x := px1 - w - 54
	set := func(v int) {
		if v = max(lo, min(hi, v)); v != s.value {
			s.value = v
			live(v)
		}
	}
	s.spot(label, x-9, y+8, w+18, 36, 6, func() {
		if s.keyboard {
			return
		}
		s.value = v
		s.drag = func(mx float64) { set(lo + int(math.Round((mx-x)/w*float64(hi-lo)/5))*5) }
		s.release = done
		s.drag(s.mouseX)
		call(pSetCapture, s.hwnd)
	})
	s.hits[len(s.hits)-1].step = func(d int) { s.value = v; set(v + 5*d); done() }
	at := x + w*float64(v-lo)/float64(hi-lo)
	s.box(x, y+24, w, 4, 2, 0xc3c8d0)
	s.box(x, y+24, at-x, 4, 2, accent)
	s.box(at-9, y+17, 18, 18, 9, accent)
	s.text(px1-46, y, 46, 52, fmt.Sprintf("%d%%", v), 14, 600, ink, right)
	return next
}

func index(v int, in ...int) int {
	for i, x := range in {
		if x == v {
			return i
		}
	}
	return -1
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *settings) pageBar() {
	c := prog.cfg
	s.title("Thanh hiển thị")
	y := 66.0
	y = s.toggle(y, "Hiện thanh trên màn hình", "", c.Show, func(on bool) { prog.change(func(c *config) { c.Show = on }) })
	y = s.choice(y, "Kiểu", []string{"Một dòng", "Xếp dọc"}, btoi(c.Vertical), func(i int) {
		prog.change(func(c *config) {
			if v := i == 1; v != c.Vertical {
				c.Vertical, c.Custom = v, false
				c.Pos = 1 + i // centre for one line, right for the stack, as designed
			}
		})
	})
	pos := c.Pos
	if c.Custom {
		pos = -1
	}
	y = s.choice(y, "Vị trí ở mép trên", []string{"Trái", "Giữa", "Phải"}, pos, func(i int) {
		prog.change(func(c *config) { c.Pos, c.Custom = i, false })
	})
	y = s.toggle(y, "Mở khoá để kéo thanh", "Khi khoá, chuột bấm xuyên qua thanh nên không vướng app bên dưới.", prog.bar.unlocked, func(on bool) {
		prog.bar.setUnlocked(on)
		prog.applyBar()
	})
	y = s.choice(y, "Cỡ chữ", []string{"Nhỏ", "Vừa", "Lớn"}, c.Font, func(i int) { prog.change(func(c *config) { c.Font = i }) })
	y = s.choice(y, "Nền của thanh", []string{"Trong suốt", "Thẻ tối", "Thẻ sáng"}, c.Bg, func(i int) { prog.change(func(c *config) { c.Bg = i }) })
	if c.Bg != 0 {
		y = s.slider(y, "Độ đậm của thẻ", "Kéo sang trái để trong hơn.", c.Opacity, 10, 100, func(v int) {
			prog.cfg.Opacity = v
			prog.applyBar()
		}, func() { prog.change(func(*config) {}) })
	}
	y = s.choice(y, "Ổ cứng", []string{"Ổ Windows", "Tất cả các ổ"}, btoi(c.AllDisks), func(i int) { prog.change(func(c *config) { c.AllDisks = i == 1 }) })
	y = s.toggle(y, "Hiện thêm mức hoạt động của ổ", "Phần trăm bận đọc và ghi, giống Task Manager.", c.DiskBusy, func(on bool) { prog.change(func(c *config) { c.DiskBusy = on }) })
	s.choice(y, "Cập nhật mỗi", []string{"1 giây", "2 giây", "5 giây"}, index(c.Interval, 1, 2, 5), func(i int) {
		prog.change(func(c *config) { c.Interval = []int{1, 2, 5}[i] })
	})
}

func (s *settings) pageAlert() {
	c := prog.cfg
	s.title("Cảnh báo, khởi động")
	y := 66.0
	y = s.toggle(y, "Báo khi RAM gần đầy", "Hiện thông báo Windows kèm tên app đang dùng nhiều RAM nhất.", c.Alert, func(on bool) { prog.change(func(c *config) { c.Alert = on }) })
	y = s.choice(y, "Báo khi RAM vượt", []string{"80%", "85%", "90%", "95%"}, index(c.AlertAt, 80, 85, 90, 95), func(i int) {
		prog.change(func(c *config) { c.AlertAt = 80 + 5*i })
	})
	y = s.toggle(y, "Mở CPU-tool cùng Windows", "", autostart(), func(on bool) {
		if err := setAutostart(on); err != nil {
			s.status = "Không đổi được: " + err.Error()
		}
	})
	link := func(y float64, label, sub, button, uri string) float64 {
		w := s.width(button, 14, 600) + 34
		next := s.option(y, label, sub, w)
		s.button(button, px1-w, y+4, 43, button, plain, func() { openURI(uri) })
		return next
	}
	y = link(y, "App tự chạy khi bật máy", "Tắt bớt app ở đây giúp máy nhẹ RAM lâu dài.", "Mở cài đặt Windows", "ms-settings:startupapps")
	y = link(y, "Dọn ổ cứng", "Xem thứ gì chiếm chỗ và xoá file tạm bằng công cụ của Windows.", "Mở mục Bộ nhớ", "ms-settings:storagesense")
	y = s.toggle(y, "Tự báo khi có bản mới", "Mỗi ngày hỏi GitHub một lần. Chỉ cập nhật khi bạn bấm OK.", c.Update, func(on bool) { prog.change(func(c *config) { c.Update = on }) })
	w := s.width("Kiểm tra ngay", 14, 600) + 34
	next := s.option(y, "Phiên bản "+version, "", w)
	s.button("check", px1-w, y+4, 43, "Kiểm tra ngay", plain, func() { prog.checkUpdate(true) })
	y = next
	if s.status != "" {
		s.para(px0, y+14, px1-px0, 40, s.status, 13, ink)
	}
}

func (s *settings) drawDialog() {
	call(pGdiFlush)
	for i, p := range s.cv.px {
		s.cv.px[i] = mix(p, 0, .45)
	}
	s.hits = s.hits[:0]
	const w, h = 520.0, 226.0
	x, y := (setW-w)/2, (setH-h)/2
	s.box(x, y, w, h, 10, white)
	d := s.ask
	s.text(x+28, y+26, w-56, 30, d.title, 20, 700, ink, left)
	s.para(x+28, y+66, w-56, 72, d.body, 15, ink)
	l := primary
	if d.danger {
		l = dangerous
	}
	okW := s.width(d.ok, 14, 600) + 34
	noW := s.width("Huỷ", 14, 600) + 34
	s.button("cancel", x+w-28-okW-10-noW, y+h-28-44, 44, "Huỷ", plain, func() { s.ask = nil })
	s.button("ok", x+w-28-okW, y+h-28-44, 44, d.ok, l, func() { s.ask = nil; d.do() })
}
