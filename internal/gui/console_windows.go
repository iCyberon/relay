//go:build windows && !nogui

package gui

import (
	"syscall"
	"unsafe"
)

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetConsoleProcList = kernel32.NewProc("GetConsoleProcessList")
	procFreeConsole        = kernel32.NewProc("FreeConsole")
)

// detachStandaloneConsole closes the console window Windows creates when a
// console-subsystem binary is launched from Explorer or a Start Menu shortcut.
// When run from an existing terminal, the process list has >= 2 entries and
// the console is left attached.
func detachStandaloneConsole() {
	var pids [2]uint32
	n, _, _ := procGetConsoleProcList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	if n == 1 {
		_, _, _ = procFreeConsole.Call()
	}
}
