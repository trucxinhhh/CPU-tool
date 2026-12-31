package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"
)

func TestMemoryAndDrives(t *testing.T) {
	used, total := memory()
	if used == 0 || used >= total {
		t.Fatalf("memory: %d of %d", used, total)
	}
	drives(true, true)
	time.Sleep(1200 * time.Millisecond)
	ds := drives(true, true)
	if len(ds) == 0 {
		t.Fatal("no drives")
	}
	for _, d := range ds {
		t.Logf("%+v", d)
		if d.Free > d.Total || d.Busy > 100 {
			t.Errorf("bad drive %+v", d)
		}
	}
	if one := drives(false, false); len(one) != 1 {
		t.Errorf("system drive only: %+v", one)
	}
}

func TestProcesses(t *testing.T) {
	block := make([]byte, 300<<20)
	for i := 0; i < len(block); i += 4096 {
		block[i] = 1
	}
	self := uint32(os.Getpid())
	for _, p := range processes() {
		if p.PID == self {
			t.Logf("%+v", p)
			if p.Private < 300<<20 || p.Private > 600<<20 || !strings.HasSuffix(p.Name, ".exe") || p.Created == 0 {
				t.Errorf("own process looks wrong: %+v", p)
			}
			_ = block[len(block)-1]
			return
		}
	}
	t.Fatal("own process not listed")
}

func TestNames(t *testing.T) {
	for i, a := range groupApps(processes()) {
		if i < 8 {
			t.Logf("%-30s %-40s %s x%d", a.Key, fullName(a), size(a.RAM), len(a.Procs))
		}
	}
	if d := fileDescription(os.Getenv("SystemRoot") + `\System32\notepad.exe`); !strings.Contains(d, "Notepad") {
		t.Errorf("notepad description = %q", d)
	}
}

func start(t *testing.T, name string, args ...string) app {
	c := exec.Command(name, args...)
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	for i := 0; i < 50; i++ {
		time.Sleep(200 * time.Millisecond)
		for _, p := range processes() {
			if p.PID == uint32(c.Process.Pid) {
				a := app{Key: strings.ToLower(p.Name), Procs: []proc{p}}
				if len(windowsOf(a)) > 0 || i > 20 {
					return a
				}
			}
		}
	}
	t.Skip("did not start")
	return app{}
}

func alive(a app) bool {
	for _, p := range processes() {
		if p.PID == a.Procs[0].PID && p.Created == a.Procs[0].Created {
			return true
		}
	}
	return false
}

func waitGone(a app) bool {
	for i := 0; i < 25; i++ {
		if !alive(a) {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

func TestAskToClose(t *testing.T) {
	a := start(t, "charmap.exe")
	if askToClose(a) == 0 {
		t.Fatal("no window took the request")
	}
	if !waitGone(a) {
		t.Fatal("still running")
	}
}

func TestKill(t *testing.T) {
	a := start(t, "ping.exe", "-n", "60", "127.0.0.1")
	stale := a
	stale.Procs = []proc{a.Procs[0]}
	stale.Procs[0].Created++
	if n, _ := kill(stale); n != 0 || !alive(a) {
		t.Fatal("a reused PID must not be killed")
	}
	if n, failed := kill(a); n != 1 || failed != 0 || !waitGone(a) {
		t.Fatalf("killed %d, failed %d", n, failed)
	}
	if n, _ := kill(app{Key: "explorer.exe", Procs: a.Procs}); n != 0 {
		t.Fatal("protected app killed")
	}
}

func TestAutostartAndConfig(t *testing.T) {
	was := autostart()
	if err := setAutostart(true); err != nil || !autostart() {
		t.Fatal("on", err)
	}
	sid, err := userSID()
	if err != nil {
		t.Fatal(err)
	}
	if err := schtasks("/Query", "/TN", taskName(sid)); err != nil {
		t.Error("no sign-in task", err)
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if err := k.SetBinaryValue(runName, []byte{3, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}); err != nil || autostart() {
		t.Error("switched off in Windows but reported as on", err)
	}
	if err := setAutostart(true); err != nil || !autostart() {
		t.Error("switching on again", err)
	}
	for range 2 { // the second time there is nothing left to remove
		if err := setAutostart(false); err != nil || autostart() {
			t.Fatal("off", err)
		}
	}
	if schtasks("/Query", "/TN", taskName(sid)) == nil {
		t.Error("sign-in task left behind")
	}
	if was {
		setAutostart(true)
	}
	t.Setenv("AppData", t.TempDir())
	if _, first := loadConfig(); !first {
		t.Error("expected first run")
	}
	c := defaults()
	c.Bg, c.Vertical = 2, true
	if err := saveConfig(c); err != nil {
		t.Fatal(err)
	}
	if got, first := loadConfig(); first || got != c {
		t.Errorf("%+v", got)
	}
}
