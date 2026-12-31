package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	wide "unicode/utf16"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Windows holds the programs under the Run key back until sign-in has settled, which can take
// a minute. A scheduled task starts at sign-in, so it opens the app first. The Run entry stays:
// it lists the app under Startup apps in Windows, and it still works where tasks are blocked.
// Whichever comes second finds the app running and exits.
const (
	runKey       = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKey  = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	runName      = "CPU-tool"
	autostartArg = "--autostart"
)

func runValue() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(runName)
	return v
}

// autostart is false too when the app was switched off under Startup apps in Windows.
func autostart() bool {
	if runValue() == "" {
		return false
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	b, _, err := k.GetBinaryValue(runName)
	return err != nil || len(b) == 0 || b[0]&1 == 0
}

func runCommand() (exe, command string, err error) {
	exe, err = os.Executable()
	return exe, `"` + exe + `" ` + autostartArg, err
}

func setAutostart(on bool) error {
	exe, command, err := runCommand()
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		deleteTask() // without the Run entry a task that stays behind does nothing
		if err := k.DeleteValue(runName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := k.SetStringValue(runName, command); err != nil {
		return err
	}
	if a, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.SET_VALUE); err == nil {
		a.DeleteValue(runName)
		a.Close()
	}
	createTask(exe) // on failure the Run entry still opens the app, only later
	return nil
}

// refreshAutostart follows the file when it was moved, and upgrades entries of older versions.
func refreshAutostart() {
	if _, command, err := runCommand(); err == nil && autostart() && runValue() != command {
		setAutostart(true)
	}
}

func userSID() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

func schtasks(args ...string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	c := exec.Command(filepath.Join(dir, "schtasks.exe"), args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return c.Run()
}

// taskName differs per user, because all users share one list of tasks.
func taskName(sid string) string { return "CPU-tool " + sid }

func deleteTask() error {
	sid, err := userSID()
	if err != nil {
		return err
	}
	return schtasks("/Delete", "/F", "/TN", taskName(sid))
}

func createTask(exe string) error {
	sid, err := userSID()
	if err != nil {
		return err
	}
	f, err := os.CreateTemp("", "CPU-tool-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(taskXML(exe, sid))
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return schtasks("/Create", "/F", "/TN", taskName(sid), "/XML", f.Name())
}

func taskXML(exe, sid string) []byte {
	var path bytes.Buffer
	xml.EscapeText(&path, []byte(exe))
	// Tasks by default skip battery power, stop after three days and run at low priority.
	text := strings.NewReplacer("{exe}", path.String(), "{sid}", sid, "{arg}", autostartArg).Replace(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>Mở CPU-tool khi đăng nhập Windows</Description></RegistrationInfo>
  <Triggers><LogonTrigger><Enabled>true</Enabled><UserId>{sid}</UserId></LogonTrigger></Triggers>
  <Principals><Principal id="Author"><UserId>{sid}</UserId><LogonType>InteractiveToken</LogonType><RunLevel>LeastPrivilege</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Priority>5</Priority>
  </Settings>
  <Actions Context="Author"><Exec><Command>{exe}</Command><Arguments>{arg}</Arguments></Exec></Actions>
</Task>`)
	var out bytes.Buffer
	binary.Write(&out, binary.LittleEndian, append([]uint16{0xfeff}, wide.Encode([]rune(text))...))
	return out.Bytes()
}
