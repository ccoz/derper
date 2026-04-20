//go:build windows

package cmd

import (
	"bufio"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	getConsoleProcessListProc = kernel32.NewProc("GetConsoleProcessList")
)

func maybePauseOnWindowsError() {
	if !hasStandaloneConsole() {
		return
	}

	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "Press Enter to exit...")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}

func hasStandaloneConsole() bool {
	if !isCharacterDevice(os.Stdin) || !isCharacterDevice(os.Stdout) {
		return false
	}

	processes := make([]uint32, 2)
	count, _, _ := getConsoleProcessListProc.Call(
		uintptr(unsafe.Pointer(&processes[0])),
		uintptr(len(processes)),
	)
	if count == 0 {
		return false
	}

	if int(count) > len(processes) {
		processes = make([]uint32, count)
		count, _, _ = getConsoleProcessListProc.Call(
			uintptr(unsafe.Pointer(&processes[0])),
			uintptr(len(processes)),
		)
		if count == 0 {
			return false
		}
	}

	return count == 1
}

func isCharacterDevice(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}

	return info.Mode()&os.ModeCharDevice != 0
}
