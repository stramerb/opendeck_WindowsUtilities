//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	powrprof = windows.NewLazySystemDLL("powrprof.dll")

	pLockWorkStation          = user32.NewProc("LockWorkStation")
	pExitWindowsEx            = user32.NewProc("ExitWindowsEx")
	pKeybdEvent               = user32.NewProc("keybd_event")
	pGetKeyState              = user32.NewProc("GetKeyState")
	pGetLastInputInfo         = user32.NewProc("GetLastInputInfo")
	pGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	pGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	pOpenClipboard            = user32.NewProc("OpenClipboard")
	pEmptyClipboard           = user32.NewProc("EmptyClipboard")
	pCloseClipboard           = user32.NewProc("CloseClipboard")

	pSetThreadExecutionState = kernel32.NewProc("SetThreadExecutionState")
	pGetTickCount64          = kernel32.NewProc("GetTickCount64")
	pGetTickCount            = kernel32.NewProc("GetTickCount")
	pGlobalMemoryStatusEx    = kernel32.NewProc("GlobalMemoryStatusEx")
	pGetSystemPowerStatus    = kernel32.NewProc("GetSystemPowerStatus")
	pGetDiskFreeSpaceExW     = kernel32.NewProc("GetDiskFreeSpaceExW")
	pGetVolumeInformationW   = kernel32.NewProc("GetVolumeInformationW")

	pShellExecuteW      = shell32.NewProc("ShellExecuteW")
	pSHQueryRecycleBinW = shell32.NewProc("SHQueryRecycleBinW")
	pSHEmptyRecycleBinW = shell32.NewProc("SHEmptyRecycleBinW")

	pPowerEnumerate        = powrprof.NewProc("PowerEnumerate")
	pPowerReadFriendlyName = powrprof.NewProc("PowerReadFriendlyName")
	pPowerGetActiveScheme  = powrprof.NewProc("PowerGetActiveScheme")
	pPowerSetActiveScheme  = powrprof.NewProc("PowerSetActiveScheme")
)

func u16(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s)
	return p
}

// ---------- processes ----------

// runHidden runs a console program without flashing a window.
func runHidden(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func powershell(timeout time.Duration, script string) (string, error) {
	script = "[Console]::OutputEncoding=[Text.Encoding]::UTF8;$ProgressPreference='SilentlyContinue';" + script
	return runHidden(timeout, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
}

func system32(exe string) string {
	return filepath.Join(os.Getenv("SystemRoot"), "System32", exe)
}

// shellOpen opens a file, program or URI (ms-settings:, ms-screenclip:) like Explorer would.
func shellOpen(target, args string) error {
	var a *uint16
	if args != "" {
		a = u16(args)
	}
	r, _, _ := pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(target))), uintptr(unsafe.Pointer(a)), 0, 1)
	if r <= 32 {
		return fmt.Errorf("ShellExecute %s: code %d", target, r)
	}
	return nil
}

// ---------- session / power ----------

func lockWorkstation() error {
	r, _, err := pLockWorkStation.Call()
	if r == 0 {
		return err
	}
	return nil
}

func logoff() error {
	const ewxLogoff = 0
	r, _, err := pExitWindowsEx.Call(ewxLogoff, 0)
	if r == 0 {
		return err
	}
	return nil
}

func shutdownCmd(args ...string) error {
	out, err := runHidden(10*time.Second, system32("shutdown.exe"), args...)
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
	}
	return nil
}

// ---------- keyboard ----------

const (
	vkCapital   = 0x14
	vkNumLock   = 0x90
	vkScroll    = 0x91
	vkSnapshot  = 0x2C
	vkLWin      = 0x5B
	vkMenu      = 0x12
	vkMediaNext = 0xB0
	vkMediaPrev = 0xB1
	vkMediaStop = 0xB2
	vkMediaPlay = 0xB3

	keyExtended = 0x1
	keyUp       = 0x2
)

func keyEvent(vk byte, flags uint32) {
	pKeybdEvent.Call(uintptr(vk), 0, uintptr(flags), 0)
}

func pressKey(vk byte, extended bool) {
	var f uint32
	if extended {
		f = keyExtended
	}
	keyEvent(vk, f)
	keyEvent(vk, f|keyUp)
}

func keyCombo(mod byte, vk byte) {
	keyEvent(mod, 0)
	keyEvent(vk, 0)
	keyEvent(vk, keyUp)
	keyEvent(mod, keyUp)
}

func keyToggled(vk byte) bool {
	r, _, _ := pGetKeyState.Call(uintptr(vk))
	return r&1 == 1
}

// ---------- time ----------

func uptime() time.Duration {
	r, _, _ := pGetTickCount64.Call()
	return time.Duration(r) * time.Millisecond
}

func idleTime() time.Duration {
	var lii struct{ size, time uint32 }
	lii.size = 8
	if r, _, _ := pGetLastInputInfo.Call(uintptr(unsafe.Pointer(&lii))); r == 0 {
		return 0
	}
	now, _, _ := pGetTickCount.Call()
	return time.Duration(uint32(now)-lii.time) * time.Millisecond
}

// ---------- memory / battery / disks ----------

type memStatus struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys, AvailPhys uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func memory() memStatus {
	var m memStatus
	m.Length = uint32(unsafe.Sizeof(m))
	pGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m)))
	return m
}

type powerStatus struct {
	ACLine, Flag, Percent, SaverStatus byte
	LifeTime, FullLifeTime             uint32
}

func power() powerStatus {
	var p powerStatus
	pGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&p)))
	return p
}

func diskFree(root string) (free, total uint64, err error) {
	var avail, tot, totFree uint64
	r, _, e := pGetDiskFreeSpaceExW.Call(uintptr(unsafe.Pointer(u16(root))), uintptr(unsafe.Pointer(&avail)), uintptr(unsafe.Pointer(&tot)), uintptr(unsafe.Pointer(&totFree)))
	if r == 0 {
		return 0, 0, e
	}
	return avail, tot, nil
}

type driveInfo struct {
	Letter, Label string
	Type          uint32
}

func drives() []driveInfo {
	mask, _ := windows.GetLogicalDrives()
	var out []driveInfo
	for i := 0; i < 26; i++ {
		if mask&(1<<uint(i)) == 0 {
			continue
		}
		l := string(rune('A'+i)) + ":"
		t := windows.GetDriveType(u16(l + `\`))
		if t != windows.DRIVE_FIXED && t != windows.DRIVE_REMOVABLE {
			continue
		}
		name := make([]uint16, 261)
		pGetVolumeInformationW.Call(uintptr(unsafe.Pointer(u16(l+`\`))), uintptr(unsafe.Pointer(&name[0])), 261, 0, 0, 0, 0, 0)
		out = append(out, driveInfo{Letter: l, Label: windows.UTF16ToString(name), Type: t})
	}
	return out
}

func recycleBin() (size, items int64, err error) {
	var info struct {
		size        uint32
		_           uint32
		bytes, nums int64
	}
	info.size = uint32(unsafe.Sizeof(info))
	r, _, _ := pSHQueryRecycleBinW.Call(0, uintptr(unsafe.Pointer(&info)))
	if int32(r) < 0 {
		return 0, 0, fmt.Errorf("SHQueryRecycleBin 0x%x", uint32(r))
	}
	return info.bytes, info.nums, nil
}

func emptyRecycleBin() error {
	const flags = 0x1 | 0x2 | 0x4 // no confirmation, no progress UI, no sound
	r, _, _ := pSHEmptyRecycleBinW.Call(0, 0, flags)
	if int32(r) < 0 && uint32(r) != 0x8000FFFF { // E_UNEXPECTED = already empty
		return fmt.Errorf("SHEmptyRecycleBin 0x%x", uint32(r))
	}
	return nil
}

func clearClipboard() error {
	for i := 0; i < 5; i++ {
		if r, _, _ := pOpenClipboard.Call(0); r != 0 {
			pEmptyClipboard.Call()
			pCloseClipboard.Call()
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("clipboard busy")
}

// ---------- keep awake ----------

const (
	esContinuous      = 0x80000000
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002
)

var awakeCh = make(chan uint32, 8)

// SetThreadExecutionState is per thread, so one locked OS thread owns it.
func startAwakeThread() {
	go func() {
		runtime.LockOSThread()
		for flags := range awakeCh {
			pSetThreadExecutionState.Call(uintptr(esContinuous | flags))
		}
	}()
}

// ---------- power plans ----------

type powerPlan struct {
	GUID windows.GUID
	Name string
}

func powerPlans() []powerPlan {
	var out []powerPlan
	for i := 0; i < 64; i++ {
		var g windows.GUID
		size := uint32(unsafe.Sizeof(g))
		r, _, _ := pPowerEnumerate.Call(0, 0, 0, 16 /*ACCESS_SCHEME*/, uintptr(i), uintptr(unsafe.Pointer(&g)), uintptr(unsafe.Pointer(&size)))
		if r != 0 {
			break
		}
		out = append(out, powerPlan{GUID: g, Name: planName(g)})
	}
	return out
}

func planName(g windows.GUID) string {
	var size uint32
	pPowerReadFriendlyName.Call(0, uintptr(unsafe.Pointer(&g)), 0, 0, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return g.String()
	}
	buf := make([]uint16, size/2+1)
	pPowerReadFriendlyName.Call(0, uintptr(unsafe.Pointer(&g)), 0, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	return windows.UTF16ToString(buf)
}

func activePlan() (windows.GUID, error) {
	var p *windows.GUID
	r, _, _ := pPowerGetActiveScheme.Call(0, uintptr(unsafe.Pointer(&p)))
	if r != 0 || p == nil {
		return windows.GUID{}, fmt.Errorf("PowerGetActiveScheme %d", r)
	}
	g := *p
	windows.LocalFree(windows.Handle(unsafe.Pointer(p)))
	return g, nil
}

func setPlan(g windows.GUID) error {
	r, _, _ := pPowerSetActiveScheme.Call(0, uintptr(unsafe.Pointer(&g)))
	if r != 0 {
		return fmt.Errorf("PowerSetActiveScheme %d", r)
	}
	return nil
}

// ---------- windows / processes ----------

func processNames() map[string]bool {
	out := map[string]bool{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		out[strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))] = true
	}
	return out
}

var protectedExe = map[string]bool{"explorer.exe": true, "opendeck.exe": true, "winutils.exe": true, "dwm.exe": true, "csrss.exe": true, "winlogon.exe": true}

// killForeground terminates the process owning the foreground window.
func killForeground() (string, error) {
	hwnd, _, _ := pGetForegroundWindow.Call()
	if hwnd == 0 {
		return "", errors.New("no window")
	}
	var pid uint32
	pGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == uint32(os.Getpid()) {
		return "", errors.New("no window")
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	name := ""
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
		name = filepath.Base(windows.UTF16ToString(buf[:n]))
	}
	if protectedExe[strings.ToLower(name)] {
		return name, errors.New("protected")
	}
	return name, windows.TerminateProcess(h, 1)
}

func restartExplorer() error {
	runHidden(10*time.Second, system32("taskkill.exe"), "/f", "/im", "explorer.exe")
	time.Sleep(2500 * time.Millisecond)
	if processNames()["explorer.exe"] { // Windows restarted the shell itself
		return nil
	}
	return exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe")).Start()
}

// ---------- registry ----------

func rebootPending() bool {
	for _, p := range []string{
		`SOFTWARE\Microsoft\Windows\CurrentVersion\WindowsUpdate\Auto Update\RebootRequired`,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\Component Based Servicing\RebootPending`,
	} {
		if k, err := registry.OpenKey(registry.LOCAL_MACHINE, p, registry.QUERY_VALUE); err == nil {
			k.Close()
			return true
		}
	}
	return false
}

// ---------- process usage (plugin / OpenDeck process tree) ----------

var pGetProcessMemoryInfo = kernel32.NewProc("K32GetProcessMemoryInfo")

type procUsage struct {
	cpu  time.Duration // total CPU time so far
	priv uint64        // private bytes (commit), comparable to Task Manager
}

func procInfo(pid uint32) (procUsage, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, pid)
	if err != nil {
		if h, err = windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err != nil {
			return procUsage{}, false
		}
	}
	defer windows.CloseHandle(h)
	var u procUsage
	var c, e, k, us windows.Filetime
	if windows.GetProcessTimes(h, &c, &e, &k, &us) == nil {
		ft := func(f windows.Filetime) int64 { return int64(f.HighDateTime)<<32 | int64(f.LowDateTime) }
		u.cpu = time.Duration((ft(k) + ft(us)) * 100)
	}
	var mc [80]byte // PROCESS_MEMORY_COUNTERS_EX
	*(*uint32)(unsafe.Pointer(&mc[0])) = 80
	if r, _, _ := pGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&mc[0])), 80); r != 0 {
		u.priv = uint64(*(*uintptr)(unsafe.Pointer(&mc[72]))) // PrivateUsage
	}
	return u, true
}

// openDeckTree returns OpenDeck's process and everything it started (its WebView2 window
// processes and all plugin processes, including this one). WebView2 instances of other
// apps run in their own process trees and are not counted.
func openDeckTree() []uint32 {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	children := map[uint32][]uint32{}
	names := map[uint32]string{}
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		children[e.ParentProcessID] = append(children[e.ParentProcessID], e.ProcessID)
		names[e.ProcessID] = strings.ToLower(windows.UTF16ToString(e.ExeFile[:]))
	}
	root := uint32(os.Getppid())
	if !strings.Contains(names[root], "opendeck") {
		root = 0
		for pid, n := range names {
			if strings.Contains(n, "opendeck") {
				root = pid
				break
			}
		}
	}
	if root == 0 {
		return []uint32{uint32(os.Getpid())}
	}
	out := []uint32{root}
	seen := map[uint32]bool{root: true}
	for i := 0; i < len(out); i++ {
		for _, c := range children[out[i]] {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	return out
}

// ---------- session lock ----------

var (
	wtsapi32                     = windows.NewLazySystemDLL("wtsapi32.dll")
	pWTSQuerySessionInformationW = wtsapi32.NewProc("WTSQuerySessionInformationW")
	pWTSFreeMemory               = wtsapi32.NewProc("WTSFreeMemory")
)

// sessionLocked reports whether the Windows session is locked (WTSSessionInfoEx).
func sessionLocked() bool {
	var buf uintptr
	var n uint32
	r, _, _ := pWTSQuerySessionInformationW.Call(0, 0xFFFFFFFF, 25 /*WTSSessionInfoEx*/, uintptr(unsafe.Pointer(&buf)), uintptr(unsafe.Pointer(&n)))
	if r == 0 || buf == 0 {
		return false
	}
	defer pWTSFreeMemory.Call(buf)
	if *(*uint32)(unsafe.Pointer(buf)) != 1 { // Level
		return false
	}
	flags := *(*int32)(unsafe.Pointer(buf + 16)) // union is 8-byte aligned: SessionId@8, SessionState@12, SessionFlags@16
	return flags == 0                            // WTS_SESSIONSTATE_LOCK
}
