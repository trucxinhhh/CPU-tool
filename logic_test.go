package main

import (
	"testing"
	"time"
)

func TestGroupApps(t *testing.T) {
	apps := groupApps([]proc{
		{PID: 4, Name: "System", Private: 9e9},
		{PID: 10, Name: "chrome.exe", Private: 100, Created: 1},
		{PID: 11, PPID: 10, Name: "Chrome.exe", Private: 200, Created: 2},
		{PID: 20, Name: "Teams.exe", Private: 50, Created: 5},
		{PID: 21, PPID: 20, Name: webview, Private: 60, Created: 6},
		{PID: 22, PPID: 21, Name: webview, Private: 70, Created: 7},
		{PID: 30, PPID: 20, Name: webview, Private: 5, Created: 1}, // reused parent PID
		{PID: 40, Name: "svchost.exe", Private: 9e9},
	})
	if len(apps) != 3 {
		t.Fatalf("got %d apps: %+v", len(apps), apps)
	}
	if apps[0].Key != "chrome.exe" || apps[0].RAM != 300 || len(apps[0].Procs) != 2 {
		t.Errorf("chrome: %+v", apps[0])
	}
	if apps[1].Key != "teams.exe" || apps[1].RAM != 180 {
		t.Errorf("teams: %+v", apps[1])
	}
	if apps[2].Key != webview || apps[2].RAM != 5 {
		t.Errorf("orphan webview: %+v", apps[2])
	}
}

func TestProtected(t *testing.T) {
	for _, k := range []string{"explorer.exe", "csrss.exe", "lsass.exe", "msmpeng.exe", "idle", ""} {
		if !protected(k) {
			t.Errorf("%q must be protected", k)
		}
	}
	if protected("chrome.exe") {
		t.Error("chrome.exe must be closable")
	}
}

func TestFormat(t *testing.T) {
	for in, want := range map[uint64]string{512 << 20: "512 MB", 3435973837: "3,2 GB", 138 << 30: "138 GB"} {
		if got := size(in); got != want {
			t.Errorf("size(%d) = %q, want %q", in, got, want)
		}
	}
	if percent(5, 0) != 0 || percent(2, 3) != 67 {
		t.Error("percent")
	}
	if got := shorten("Một cái tên rất dài", 8); got != "Một cái…" {
		t.Errorf("shorten = %q", got)
	}
}

func TestBarItems(t *testing.T) {
	s := stats{Used: 92, Total: 100, Drives: []drive{{"C", 100 << 30, 29 << 30, 7}}, Apps: []app{{RAM: 1 << 30}}, Names: []string{"Chrome"}}
	c := defaults()
	it := barItems(s, c, 0)
	if len(it) != 3 || it[0].Color != red || it[1].Value != "71%" || it[1].Extra != "còn 29,0 GB" {
		t.Errorf("%+v", it)
	}
	c.DiskBusy = true
	if it = barItems(s, c, 1); it[1].Extra != "bận 7%" {
		t.Errorf("%+v", it[1])
	}
}

func TestAlerter(t *testing.T) {
	var a alerter
	t0 := time.Unix(1000, 0)
	at := func(sec, pct int) bool { return a.check(t0.Add(time.Duration(sec)*time.Second), pct, 90) }
	if at(0, 95) || at(5, 95) || !at(10, 95) || at(20, 95) {
		t.Error("must fire once after 10 s")
	}
	if at(30, 50) || at(1000, 95) || !at(1010, 95) {
		t.Error("must fire again after a drop and the quiet period")
	}
}

func TestClean(t *testing.T) {
	c := config{Pos: 9, Font: -1, Bg: 500, Interval: 0, AlertAt: 0}
	c.clean()
	d := defaults()
	if c.Pos != d.Pos || c.Font != d.Font || c.Bg != d.Bg || c.Opacity != d.Opacity || c.Interval != 2 || c.AlertAt != 90 {
		t.Errorf("%+v", c)
	}
}
