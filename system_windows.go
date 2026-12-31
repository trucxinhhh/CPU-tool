package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func memory() (used, total uint64) {
	m := memoryStatus{Length: uint32(unsafe.Sizeof(memoryStatus{}))}
	call(pMemoryStatus, uintptr(unsafe.Pointer(&m)))
	return m.TotalPhys - m.AvailPhys, m.TotalPhys
}

var procBuf = make([]byte, 512<<10)

// processes lists every process with one system call, so nothing has to be opened.
func processes() []proc {
	for {
		var need uint32
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&procBuf[0]), uint32(len(procBuf)), &need)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) || len(procBuf) > 64<<20 {
			return nil
		}
		procBuf = make([]byte, max(int(need)+64<<10, len(procBuf)*2))
	}
	var out []proc
	var whole []uint64 // working sets including shared pages
	private := false
	for off := 0; ; {
		p := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&procBuf[off]))
		out = append(out, proc{
			PID: uint32(p.UniqueProcessID), PPID: uint32(p.InheritedFromUniqueProcessID), Session: p.SessionID,
			Created: p.CreateTime, Name: p.ImageName.String(), Private: uint64(p.WorkingSetPrivateSize),
		})
		whole = append(whole, uint64(p.WorkingSetSize))
		private = private || p.WorkingSetPrivateSize != 0
		if p.NextEntryOffset == 0 {
			break
		}
		off += int(p.NextEntryOffset)
	}
	if !private { // Wine does not report private working sets
		for i := range out {
			out[i].Private = whole[i]
		}
	}
	return out
}

type diskPerformance struct {
	BytesRead, BytesWritten, ReadTime, WriteTime, IdleTime int64
	ReadCount, WriteCount, QueueDepth, SplitCount          uint32
	QueryTime                                              int64
	DeviceNumber                                           uint32
	Manager                                                [8]uint16
}

var lastPerf = map[string]diskPerformance{}

// diskBusy is the share of time a drive was working since the last call, or -1.
func diskBusy(letter string) int {
	h, err := windows.CreateFile(utf16(`\\.\`+letter+":"), 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return -1
	}
	defer windows.CloseHandle(h)
	var p diskPerformance
	var n uint32
	const ioctlDiskPerformance = 0x70020
	if windows.DeviceIoControl(h, ioctlDiskPerformance, nil, 0, (*byte)(unsafe.Pointer(&p)), uint32(unsafe.Sizeof(p)), &n, nil) != nil {
		return -1
	}
	old, ok := lastPerf[letter]
	lastPerf[letter] = p
	if !ok || p.QueryTime <= old.QueryTime {
		return -1
	}
	idle := float64(p.IdleTime-old.IdleTime) / float64(p.QueryTime-old.QueryTime)
	return min(100, max(0, int(100-idle*100+0.5)))
}

func drives(all, busy bool) []drive {
	system := strings.ToUpper(strings.TrimSuffix(os.Getenv("SystemDrive"), ":"))
	if system == "" {
		system = "C"
	}
	mask, _ := windows.GetLogicalDrives()
	var out []drive
	for i := 0; i < 26; i++ {
		l := string(rune('A' + i))
		if mask&(1<<i) == 0 || (!all && l != system) {
			continue
		}
		root := utf16(l + `:\`)
		if windows.GetDriveType(root) != windows.DRIVE_FIXED {
			continue
		}
		d := drive{Letter: l, Busy: -1}
		if windows.GetDiskFreeSpaceEx(root, nil, &d.Total, &d.Free) != nil || d.Total == 0 {
			continue
		}
		if busy {
			d.Busy = diskBusy(l)
		}
		out = append(out, d)
	}
	return out
}

var names = map[string]string{}

// fullName is the product name in the program's version information, e.g. "Google Chrome".
func fullName(a app) string {
	if n, ok := names[a.Key]; ok {
		return n
	}
	n := shortNames[a.Key]
	if d := describe(a); d != "" && !protected(a.Key) {
		n = d
	}
	if n == "" {
		n = strings.TrimSuffix(a.Key, ".exe")
		for _, p := range a.Procs {
			if strings.EqualFold(p.Name, a.Key) {
				n = strings.TrimSuffix(p.Name, filepath.Ext(p.Name))
			}
		}
	}
	names[a.Key] = n
	return n
}

func shortName(a app) string {
	if n := shortNames[a.Key]; n != "" {
		return n
	}
	return shorten(fullName(a), 18)
}

func describe(a app) string {
	for _, p := range a.Procs {
		if !strings.EqualFold(p.Name, a.Key) {
			continue
		}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID)
		if err != nil {
			return ""
		}
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		err = windows.QueryFullProcessImageName(h, 0, &buf[0], &n)
		windows.CloseHandle(h)
		if err != nil {
			return ""
		}
		return fileDescription(windows.UTF16ToString(buf[:n]))
	}
	return ""
}

func fileDescription(path string) string {
	size, err := windows.GetFileVersionInfoSize(path, nil)
	if err != nil || size == 0 {
		return ""
	}
	data := make([]byte, size)
	if windows.GetFileVersionInfo(path, 0, size, unsafe.Pointer(&data[0])) != nil {
		return ""
	}
	var tr *[2]uint16
	var n uint32
	if windows.VerQueryValue(unsafe.Pointer(&data[0]), `\VarFileInfo\Translation`, unsafe.Pointer(&tr), &n) != nil || n < 4 {
		return ""
	}
	const hex = "0123456789abcdef"
	code := ""
	for _, v := range tr {
		for s := 12; s >= 0; s -= 4 {
			code += string(hex[v>>s&15])
		}
	}
	var text *uint16
	if windows.VerQueryValue(unsafe.Pointer(&data[0]), `\StringFileInfo\`+code+`\FileDescription`, unsafe.Pointer(&text), &n) != nil || n == 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16PtrToString(text))
}

func sample(c config) stats {
	s := stats{Drives: drives(c.AllDisks, c.DiskBusy), Apps: groupApps(processes())}
	s.Used, s.Total = memory()
	for _, a := range s.Apps[:min(2, len(s.Apps))] {
		s.Names = append(s.Names, shortName(a))
	}
	return s
}

// find takes a fresh look at one app, so an action never hits a PID that was reused.
func find(key string) (app, bool) {
	for _, a := range groupApps(processes()) {
		if a.Key == key {
			return a, true
		}
	}
	return app{}, false
}

var (
	enumPIDs  map[uint32]bool
	enumFound []uintptr
	enumProc  = windows.NewCallback(func(hwnd, _ uintptr) uintptr {
		var pid uint32
		call(pGetWindowPID, hwnd, uintptr(unsafe.Pointer(&pid)))
		const gwOwner = 4
		if enumPIDs[pid] && call(pIsWindowVisible, hwnd) != 0 && call(pGetWindow, hwnd, gwOwner) == 0 {
			enumFound = append(enumFound, hwnd)
		}
		return 1
	})
)

func windowsOf(a app) []uintptr {
	enumPIDs, enumFound = map[uint32]bool{}, nil
	for _, p := range a.Procs {
		enumPIDs[p.PID] = true
	}
	call(pEnumWindows, enumProc, 0)
	return enumFound
}

// askToClose does what the X button does, so the app can still ask to save.
// It returns how many windows took the request.
func askToClose(a app) (sent int) {
	if protected(a.Key) {
		return 0
	}
	for _, w := range windowsOf(a) {
		if call(pPostMessage, w, wmClose, 0, 0) != 0 {
			sent++
		}
	}
	return sent
}

func kill(a app) (killed, failed int) {
	if protected(a.Key) {
		return 0, len(a.Procs)
	}
	for _, p := range a.Procs {
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID)
		if err != nil {
			// A child may already be gone because its parent was ended first.
			if !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
				failed++
			}
			continue
		}
		if createdAt(h) == p.Created {
			if windows.TerminateProcess(h, 1) == nil {
				killed++
			} else if s, _ := windows.WaitForSingleObject(h, 0); s != windows.WAIT_OBJECT_0 {
				failed++
			}
		}
		windows.CloseHandle(h)
	}
	return
}

func createdAt(h windows.Handle) int64 {
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &u) != nil {
		return 0
	}
	return int64(c.HighDateTime)<<32 | int64(c.LowDateTime)
}

// trimBackground moves idle memory of background apps out of RAM without closing anything.
func trimBackground() (count int) {
	var front, session uint32
	call(pGetWindowPID, call(pGetForeground), uintptr(unsafe.Pointer(&front)))
	self := uint32(os.Getpid())
	windows.ProcessIdToSessionId(self, &session)
	for _, a := range groupApps(processes()) {
		skip := protected(a.Key)
		for _, p := range a.Procs {
			skip = skip || p.PID == front && front != self
		}
		if skip {
			continue
		}
		for _, p := range a.Procs {
			if p.PID == self || p.Session != session {
				continue
			}
			h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.PID)
			if err != nil {
				continue
			}
			if createdAt(h) == p.Created && call(pEmptyWS, uintptr(h)) != 0 {
				count++
			}
			windows.CloseHandle(h)
		}
	}
	return count
}

func openURI(uri string) {
	call(pShellExecute, 0, uintptr(unsafe.Pointer(utf16("open"))), uintptr(unsafe.Pointer(utf16(uri))), 0, 0, 1)
}

const runKey, runName = `Software\Microsoft\Windows\CurrentVersion\Run`, "CPU-tool"

func autostart() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(runName)
	return err == nil
}

func setAutostart(on bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if !on {
		return k.DeleteValue(runName)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return k.SetStringValue(runName, `"`+exe+`"`)
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "CPU-tool", "config.json")
}

func loadConfig() (c config, first bool) {
	c = defaults()
	b, err := os.ReadFile(configPath())
	if err != nil {
		return c, true
	}
	if json.Unmarshal(b, &c) != nil {
		c = defaults()
	}
	c.clean()
	return c, false
}

func saveConfig(c config) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	if err := os.MkdirAll(filepath.Dir(configPath()), 0o755); err != nil {
		return err
	}
	tmp := configPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, configPath())
}
