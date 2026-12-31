package main

import (
	"fmt"
	"math"
	"unsafe"
)

// theme is how the bar is drawn. Colours are 0xRRGGBB, alphas 0..1.
type theme struct {
	card                bool
	bg                  uint32
	bgA                 float64
	line                uint32
	lineA               float64
	text, muted         uint32
	yellow, red         uint32
	outline             float64 // strength of the edge around letters
	light               int     // weight of labels
	pad, padY, gap, row float64
	minW                float64
}

var themes = [3]theme{
	{text: white, muted: white, outline: 1, yellow: yellow, red: red, light: 600, pad: 12, padY: 4, gap: 20, row: 22, minW: 192},
	{card: true, bg: 0x181a1f, bgA: .90, line: 0xffffff, lineA: .18, text: white, muted: 0xc3c8d0, yellow: yellow, red: red, light: 400, pad: 16, padY: 8, gap: 29, row: 24, minW: 208},
	{card: true, bg: 0xffffff, bgA: .95, line: 0x000000, lineA: .16, text: 0x17191c, muted: 0x4d545c, yellow: 0x8a5200, red: 0xb3261e, light: 400, pad: 16, padY: 8, gap: 29, row: 24, minW: 208},
}

type run struct {
	x, y, w, h int
	s          string
	weight     int
	color      uint32
}

// overlay is the click-through bar at the top of the screen.
type overlay struct {
	hwnd     uintptr
	cv       *canvas
	mask     []uint8
	unlocked bool
	last     string
	margin   int
	w, h     int
}

func (o *overlay) setUnlocked(on bool) {
	o.unlocked = on
	ex := call(pGetWindowLong, o.hwnd, gwlExStyle)
	if on {
		ex &^= exTransparent
	} else {
		ex |= exTransparent
	}
	call(pSetWindowLong, o.hwnd, gwlExStyle, ex)
	o.last = ""
}

func (o *overlay) raise() {
	const noSizeNoMoveNoActivate = 0x1 | 0x2 | 0x10
	call(pSetWindowPos, o.hwnd, ^uintptr(0), 0, 0, 0, 0, noSizeNoMoveNoActivate) // HWND_TOPMOST
}

func (o *overlay) color(t theme, c, normal uint32) uint32 {
	switch c {
	case yellow:
		return t.yellow
	case red:
		return t.red
	}
	return normal
}

// layout places the text and returns the size of the bar without its margin.
func (o *overlay) layout(cv *canvas, items []item, drives int, t theme, vertical bool, k float64) (runs []run, lines []rect, w, h int) {
	px := func(v float64) int { return int(math.Round(v * k)) }
	fs := px(14)
	width := func(s string, weight int) int {
		if s == "" {
			return 0
		}
		cv.font(fs, weight, 4)
		n, _ := cv.measure(s)
		return n
	}
	cv.font(fs, 700, 4)
	_, th := cv.measure("Ổg")
	inner := px(6)
	add := func(x, y int, s string, weight int, c uint32) int {
		if s == "" {
			return x
		}
		n := width(s, weight)
		runs = append(runs, run{x, y, n, th, s, weight, c})
		return x + n + inner
	}
	if !vertical {
		h = px(28)
		if t.card {
			h = px(36)
		}
		x, y := px(t.pad), (h-th)/2
		for i, it := range items {
			if i > 0 {
				if t.card {
					cx := x + px(t.gap)/2 - inner
					lines = append(lines, rect{int32(cx), int32(px(10)), int32(cx + max(1, px(1))), int32(h - px(10))})
				}
				x += px(t.gap) - inner
			}
			x = add(x, y, it.Label, t.light, o.color(t, it.Color, t.muted))
			x = add(x, y, it.Value, 700, o.color(t, it.Color, t.text))
			x = add(x, y, it.Extra, t.light, o.color(t, it.Color, t.muted))
		}
		// Steps of 8 px keep a centred bar from shifting on every small change.
		w = (x - inner + px(t.pad) + 7) / 8 * 8
		return
	}
	content := px(t.minW)
	right := func(it item) int {
		n := width(it.Value, 700)
		if it.Extra != "" {
			n += inner + width(it.Extra, t.light)
		}
		return n
	}
	for _, it := range items {
		content = max(content, width(it.Label, t.light)+px(18)+right(it))
	}
	w = content + 2*px(t.pad)
	y := px(t.padY + 4)
	for i, it := range items {
		if t.card && i == drives+1 {
			lines = append(lines, rect{int32(px(t.pad)), int32(y + px(7)), int32(w - px(t.pad)), int32(y + px(7) + max(1, px(1)))})
			y += px(15)
		}
		ty := y + (px(t.row)-th)/2
		add(px(t.pad), ty, it.Label, t.light, o.color(t, it.Color, t.muted))
		x := add(w-px(t.pad)-right(it), ty, it.Value, 700, o.color(t, it.Color, t.text))
		add(x, ty, it.Extra, t.light, o.color(t, it.Color, t.muted))
		y += px(t.row)
	}
	h = y + px(t.padY+4)
	return
}

func (o *overlay) render(s stats, c config, force bool) {
	k := dpiScale(o.hwnd) * [3]float64{12, 14, 17}[c.Font] / 14
	t := themes[c.Bg]
	if t.card {
		t.bgA = float64(c.Opacity) / 100
		if t.bgA < .8 { // what is behind shows through, so the text gets stronger
			t.muted, t.outline = t.text, clamp((.9-t.bgA)*2.5)
		}
	}
	area := o.area(c)
	if o.cv == nil {
		o.cv = newCanvas(8, 8)
		if o.cv == nil {
			return
		}
	}
	var runs []run
	var lines []rect
	var w, h int
	key := ""
	for drop := 0; drop <= 2; drop++ {
		items := barItems(s, c, drop)
		runs, lines, w, h = o.layout(o.cv, items, len(s.Drives), t, c.Vertical, k)
		key = ""
		for _, r := range runs {
			key += fmt.Sprintf("%s|%x|", r.s, r.color)
		}
		if w <= int(area.R-area.L) {
			break
		}
	}
	if !force && key == o.last {
		return
	}
	o.last = key
	m := int(math.Ceil(2 * k))
	if t.card {
		m = int(math.Ceil(12 * k))
	}
	W, H := w+2*m, h+2*m
	if o.cv.w != W || o.cv.h != H {
		n := newCanvas(W, H)
		if n == nil {
			o.last = ""
			return
		}
		o.cv.free()
		o.cv, o.mask = n, make([]uint8, W*H)
	}
	o.w, o.h, o.margin = w, h, m
	cv := o.cv
	clear(cv.px)
	for _, r := range runs {
		cv.font(int(math.Round(14*k)), r.weight, 4)
		cv.textOut(m+r.x, m+r.y, r.s, white)
	}
	call(pGdiFlush)
	colors := make([]uint32, W*H)
	for i, p := range cv.px {
		o.mask[i] = uint8(p >> 8)
	}
	// Vietnamese capitals such as Ổ reach above their line, so a second pass colours the
	// pixels around each run that no other run claimed.
	for _, extra := range []int{0, int(math.Ceil(4 * k))} {
		for _, r := range runs {
			for y := max(0, m+r.y-extra); y < min(H, m+r.y+r.h+extra); y++ {
				for x := max(0, m+r.x-1); x < min(W, m+r.x+r.w+2); x++ {
					if colors[y*W+x] == 0 {
						colors[y*W+x] = r.color
					}
				}
			}
		}
	}
	o.paint(t, lines, colors, k)
	o.place(c, area)
}

// paint turns the text mask into premultiplied pixels with a background or an outline.
func (o *overlay) paint(t theme, lines []rect, colors []uint32, k float64) {
	cv, m := o.cv, o.margin
	W, H := cv.w, cv.h
	out := max(1, int(math.Round(k)))
	fw, fh := float64(o.w), float64(o.h)
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			var r, g, b, a float64 // premultiplied
			over := func(c uint32, ca float64) {
				if ca <= 0 {
					return
				}
				r = float64(c>>16&255)*ca + r*(1-ca)
				g = float64(c>>8&255)*ca + g*(1-ca)
				b = float64(c&255)*ca + b*(1-ca)
				a = ca + a*(1-ca)
			}
			i := y*W + x
			fx, fy := float64(x-m)+.5, float64(y-m)+.5
			d := roundDist(fx, fy, 0, 0, fw, fh, 12*k)
			if t.card {
				if in := clamp(.5 - d); in < 1 {
					sh := clamp(1 - roundDist(fx, fy-3*k, 0, 0, fw, fh, 12*k)/(9*k))
					over(0, .28*t.bgA*sh*sh*(1-in))
				}
				over(t.bg, t.bgA*clamp(.5-d))
				over(t.line, t.lineA*clamp(.5-math.Abs(d+.5)+.5))
				for _, l := range lines {
					if x-m >= int(l.L) && x-m < int(l.R) && y-m >= int(l.T) && y-m < int(l.B) {
						over(t.line, t.lineA)
					}
				}
			} else if o.unlocked {
				over(0, .55*clamp(.5-d))
			}
			if t.outline > 0 {
				var near uint8
				for yy := max(0, y-out); yy <= min(H-1, y+out); yy++ {
					for xx := max(0, x-out); xx <= min(W-1, x+out); xx++ {
						near = max(near, o.mask[yy*W+xx])
					}
				}
				edge := uint32(0x111111)
				if t.text != white {
					edge = white
				}
				over(edge, .9*t.outline*float64(near)/255)
			}
			if o.unlocked && (x+y)/max(1, int(4*k))%2 == 0 {
				over(t.text, clamp(1-math.Abs(d+.5)))
			}
			over(colors[i], float64(o.mask[i])/255)
			cv.px[i] = uint32(a*255+.5)<<24 | uint32(r+.5)<<16 | uint32(g+.5)<<8 | uint32(b+.5)
		}
	}
}

func clamp(v float64) float64 { return max(0, min(1, v)) }

// roundDist is the signed distance from a point to a rounded rectangle, negative inside.
func roundDist(px, py, x, y, w, h, r float64) float64 {
	r = min(r, w/2, h/2)
	qx := math.Abs(px-x-w/2) - w/2 + r
	qy := math.Abs(py-y-h/2) - h/2 + r
	return math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - r
}

func (o *overlay) area(c config) rect {
	if c.Custom {
		return monitorAt(c.X, c.Y)
	}
	return monitorAt(0, 0)
}

func (o *overlay) place(c config, a rect) {
	s := dpiScale(o.hwnd)
	left, right := int(a.L), int(a.R)
	x, y := left+(right-left-o.w)/2, int(a.T)+int(6*s)
	if c.Vertical {
		y = int(a.T) + int(48*s)
	}
	switch c.Pos {
	case 0:
		x = left + int(12*s)
	case 2:
		x = right - o.w - int(12*s)
	}
	if c.Custom {
		x, y = c.X, c.Y
	}
	x = max(left, min(x, right-o.w))
	y = max(int(a.T), min(y, int(a.B)-o.h))
	dst := point{int32(x - o.margin), int32(y - o.margin)}
	size := point{int32(o.cv.w), int32(o.cv.h)}
	var src point
	bl := blend{0, 0, 255, 1}
	const ulwAlpha = 2
	call(pUpdateLayeredWindow, o.hwnd, 0, uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&size)), o.cv.dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&bl)), ulwAlpha)
}

// dragged returns where the bar was dropped.
func (o *overlay) dragged() (x, y int) {
	var r rect
	call(pGetWindowRect, o.hwnd, uintptr(unsafe.Pointer(&r)))
	return int(r.L) + o.margin, int(r.T) + o.margin
}
