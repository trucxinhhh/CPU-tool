package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// proc is one process in a snapshot.
type proc struct {
	PID, PPID, Session uint32
	Created            int64
	Name               string // image name, e.g. chrome.exe
	Private            uint64 // private working set, the number Task Manager shows as "Memory"
}

// app is every process that belongs to one application.
type app struct {
	Key   string // lower-case image name
	RAM   uint64
	Procs []proc
}

func set(names string) map[string]bool {
	m := map[string]bool{}
	for _, n := range strings.Split(names, "|") {
		m[n] = true
	}
	return m
}

// hidden processes are parts of Windows that nobody would call an app.
var hidden = set("|idle|system|secure system|registry|memory compression|svchost.exe|csrss.exe|smss.exe|wininit.exe|winlogon.exe|services.exe|lsass.exe|lsaiso.exe|dwm.exe|fontdrvhost.exe|sihost.exe|ctfmon.exe|taskhostw.exe|runtimebroker.exe|shellexperiencehost.exe|startmenuexperiencehost.exe|searchhost.exe|searchindexer.exe|searchapp.exe|textinputhost.exe|applicationframehost.exe|logonui.exe|conhost.exe|dllhost.exe|wmiprvse.exe|audiodg.exe|spoolsv.exe|useroobebroker.exe|shellhost.exe|systemsettingsbroker.exe|crossdeviceservice.exe|backgroundtaskhost.exe|lockapp.exe|dashost.exe|wudfhost.exe|userinit.exe")

// shownOnly processes are listed because they use RAM, but must never be closed from here.
var shownOnly = set("explorer.exe|msmpeng.exe|securityhealthservice.exe|securityhealthsystray.exe|vmmem|vmmemwsl|vmmemws|vmwp.exe")

func protected(key string) bool { return hidden[key] || shownOnly[key] }

const webview = "msedgewebview2.exe"

// groupApps sums processes per application, biggest first. WebView2 processes count
// towards the app that started them.
func groupApps(ps []proc) []app {
	byPID := make(map[uint32]proc, len(ps))
	for _, p := range ps {
		byPID[p.PID] = p
	}
	groups := map[string]*app{}
	for _, p := range ps {
		owner := p
		for i := 0; i < 8 && strings.EqualFold(owner.Name, webview); i++ {
			parent, ok := byPID[owner.PPID]
			// A parent created later than its child is a reused PID.
			if !ok || parent.PID == owner.PID || parent.Created > owner.Created {
				break
			}
			owner = parent
		}
		key := strings.ToLower(owner.Name)
		if hidden[key] {
			continue
		}
		g := groups[key]
		if g == nil {
			g = &app{Key: key}
			groups[key] = g
		}
		g.RAM += p.Private
		g.Procs = append(g.Procs, p)
	}
	out := make([]app, 0, len(groups))
	for _, g := range groups {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].RAM != out[j].RAM {
			return out[i].RAM > out[j].RAM
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func number(bytes uint64) string {
	return strings.Replace(fmt.Sprintf("%.1f", float64(bytes)/(1<<30)), ".", ",", 1)
}

func size(bytes uint64) string {
	switch {
	case bytes >= 100<<30:
		return fmt.Sprintf("%.0f GB", float64(bytes)/(1<<30))
	case bytes >= 1<<30:
		return number(bytes) + " GB"
	}
	return fmt.Sprintf("%d MB", bytes>>20)
}

func percent(used, total uint64) int {
	if total == 0 {
		return 0
	}
	return int(float64(used)*100/float64(total) + 0.5)
}

var shortNames = map[string]string{
	"chrome.exe": "Chrome", "msedge.exe": "Edge", "firefox.exe": "Firefox", "code.exe": "VS Code",
	"devenv.exe": "Visual Studio", "winword.exe": "Word", "excel.exe": "Excel", "powerpnt.exe": "PowerPoint",
	"outlook.exe": "Outlook", "ms-teams.exe": "Teams", "msmpeng.exe": "Windows Defender",
	"vmmem": "Máy ảo / WSL", "vmmemwsl": "WSL", "explorer.exe": "File Explorer",
}

func shorten(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return strings.TrimSpace(string(r[:max-1])) + "…"
}

type drive struct {
	Letter      string
	Total, Free uint64
	Busy        int // -1 when unknown
}

type stats struct {
	Used, Total uint64
	Drives      []drive
	Apps        []app
	Names       []string // display names of the first two apps
}

const (
	white  = 0xffffff
	yellow = 0xffd166
	red    = 0xff9a8f
)

// item is one group of the bar: label, bold value, extra detail.
type item struct {
	Label, Value, Extra string
	Color               uint32
}

func level(p, warn, bad int) uint32 {
	switch {
	case p >= bad:
		return red
	case p >= warn:
		return yellow
	}
	return white
}

// barItems is the content of the bar. Higher detail levels drop more, for narrow screens.
func barItems(s stats, c config, drop int) []item {
	p := percent(s.Used, s.Total)
	ram := item{"RAM", fmt.Sprintf("%d%%", p), number(s.Used) + "/" + number(s.Total) + " GB", level(p, 80, 90)}
	if c.Vertical {
		ram.Extra = number(s.Used) + " GB"
	}
	if drop >= 2 {
		ram.Extra = ""
	}
	items := []item{ram}
	for _, d := range s.Drives {
		p := percent(d.Total-d.Free, d.Total)
		it := item{"Ổ " + d.Letter, fmt.Sprintf("%d%%", p), "còn " + size(d.Free), level(p, 90, 95)}
		if drop >= 1 {
			it.Extra = ""
		}
		if c.DiskBusy && d.Busy >= 0 {
			it.Extra = strings.TrimSpace(it.Extra + fmt.Sprintf(" bận %d%%", d.Busy))
		}
		items = append(items, it)
	}
	for i, n := range s.Names {
		items = append(items, item{n, size(s.Apps[i].RAM), "", white})
	}
	return items
}

type config struct {
	Show     bool `json:"show"`
	Vertical bool `json:"vertical"`
	Pos      int  `json:"pos"` // 0 left, 1 centre, 2 right
	Custom   bool `json:"custom"`
	X        int  `json:"x"`
	Y        int  `json:"y"`
	Font     int  `json:"font"`    // 0..2
	Bg       int  `json:"bg"`      // 0 transparent, 1 dark card, 2 light card
	Opacity  int  `json:"opacity"` // of the card, in percent
	AllDisks bool `json:"allDisks"`
	DiskBusy bool `json:"diskBusy"`
	Interval int  `json:"interval"` // seconds
	Alert    bool `json:"alert"`
	AlertAt  int  `json:"alertAt"`

	Update    bool  `json:"update"`    // look for new versions
	LastCheck int64 `json:"lastCheck"` // Unix time of the last answer from GitHub
}

func defaults() config {
	return config{Show: true, Pos: 1, Font: 1, Bg: 1, Opacity: 60, AllDisks: true, Interval: 2, Alert: true, AlertAt: 90, Update: true}
}

// clean replaces values a hand-edited or damaged file could hold.
func (c *config) clean() {
	d := defaults()
	if c.Pos < 0 || c.Pos > 2 {
		c.Pos = d.Pos
	}
	if c.Font < 0 || c.Font > 2 {
		c.Font = d.Font
	}
	if c.Bg < 0 || c.Bg > 2 {
		c.Bg = d.Bg
	}
	if c.Opacity < 10 || c.Opacity > 100 {
		c.Opacity = d.Opacity
	}
	if c.Interval < 1 || c.Interval > 60 {
		c.Interval = d.Interval
	}
	if c.AlertAt < 50 || c.AlertAt > 99 {
		c.AlertAt = d.AlertAt
	}
}

// alerter fires once RAM has stayed high for 10 seconds, then stays quiet for 15 minutes.
type alerter struct{ since, last time.Time }

func (a *alerter) check(now time.Time, pct, limit int) bool {
	if pct < limit {
		a.since = time.Time{}
		return false
	}
	if a.since.IsZero() {
		a.since = now
	}
	if now.Sub(a.since) < 10*time.Second || (!a.last.IsZero() && now.Sub(a.last) < 15*time.Minute) {
		return false
	}
	a.last = now
	return true
}
