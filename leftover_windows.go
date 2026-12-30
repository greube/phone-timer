package main

import (
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// closeLeftovers ends any browser still using EastTimers' own profile, and says how many there were. While
// one is there, even with no window, a new one hands over to it and closes again at once. It goes by the
// profile on the command line, so nobody's normal browser is touched.
func closeLeftovers(profile string) (ended int) {
	for range 12 { // one that is closing by itself gets 3 seconds
		if len(using(profile)) == 0 {
			return 0
		}
		time.Sleep(250 * time.Millisecond)
	}
	for _, id := range using(profile) {
		h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, id)
		if err != nil {
			continue
		}
		if windows.TerminateProcess(h, 1) == nil {
			windows.WaitForSingleObject(h, 2000)
			ended++
		}
		windows.CloseHandle(h)
	}
	return ended
}

// using lists the browsers that were started with this profile.
func using(profile string) (ids []uint32) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	p := windows.ProcessEntry32{}
	p.Size = uint32(unsafe.Sizeof(p))
	for err = windows.Process32First(snap, &p); err == nil; err = windows.Process32Next(snap, &p) {
		name := strings.ToLower(windows.UTF16ToString(p.ExeFile[:]))
		if name != "msedge.exe" && name != "chrome.exe" {
			continue
		}
		args, err := windows.DecomposeCommandLine(commandLine(p.ProcessID))
		if err == nil && slices.ContainsFunc(args, func(a string) bool { return strings.EqualFold(a, "--user-data-dir="+profile) }) {
			ids = append(ids, p.ProcessID)
		}
	}
	return ids
}

// commandLine asks Windows for it, or else reads it from the program's own memory.
func commandLine(id uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_VM_READ, false, id)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uintptr, 9<<10) // a command line is at most 64 KB
	if windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(len(buf))*uint32(unsafe.Sizeof(buf[0])), nil) == nil {
		return (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String()
	}
	var about windows.PROCESS_BASIC_INFORMATION
	if windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&about), uint32(unsafe.Sizeof(about)), nil) != nil {
		return ""
	}
	read := func(from, to unsafe.Pointer, size uintptr) bool {
		var n uintptr
		return from != nil && windows.ReadProcessMemory(h, uintptr(from), (*byte)(to), size, &n) == nil && n == size
	}
	var peb windows.PEB
	var params windows.RTL_USER_PROCESS_PARAMETERS
	if !read(unsafe.Pointer(about.PebBaseAddress), unsafe.Pointer(&peb), unsafe.Sizeof(peb)) ||
		!read(unsafe.Pointer(peb.ProcessParameters), unsafe.Pointer(&params), unsafe.Sizeof(params)) || params.CommandLine.Length < 2 {
		return ""
	}
	line := make([]uint16, params.CommandLine.Length/2)
	if !read(unsafe.Pointer(params.CommandLine.Buffer), unsafe.Pointer(&line[0]), uintptr(len(line))*2) {
		return ""
	}
	return windows.UTF16ToString(line)
}
