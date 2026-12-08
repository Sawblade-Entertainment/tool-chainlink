//go:build windows

package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	kernel32                  = windows.NewLazySystemDLL("kernel32.dll")
	user32                    = windows.NewLazySystemDLL("user32.dll")
	procGetConsoleProcessList = kernel32.NewProc("GetConsoleProcessList")
	procSendMessageTimeoutW   = user32.NewProc("SendMessageTimeoutW")
)

// readUserPath returns the user PATH from HKCU\Environment, the value the
// "Environment Variables" dialog edits, with its registry type.
func readUserPath(k registry.Key) (string, uint32, error) {
	val, typ, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return "", registry.EXPAND_SZ, nil
	}
	return val, typ, err
}

// addToUserPath appends dir to the user PATH and tells running programs, so
// terminals opened from now on find chainlink. It reports whether it changed
// anything.
func addToUserPath(dir string) (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, fmt.Errorf("failed to open HKCU\\Environment: %w", err)
	}
	defer k.Close()
	cur, typ, err := readUserPath(k)
	if err != nil {
		return false, fmt.Errorf("failed to read the user PATH: %w", err)
	}
	if windowsPathContains(cur, dir, os.Getenv) {
		return false, nil
	}
	next := appendWindowsPath(cur, dir)
	if typ == registry.SZ {
		err = k.SetStringValue("Path", next)
	} else {
		// Keep %VARS% in other entries unexpanded.
		err = k.SetExpandStringValue("Path", next)
	}
	if err != nil {
		return false, fmt.Errorf("failed to write the user PATH: %w", err)
	}
	broadcastEnvironmentChange()
	return true, nil
}

// userPathHas reports whether dir is on the user PATH in the registry, which
// a terminal started before it was added doesn't see yet.
func userPathHas(dir string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	cur, _, err := readUserPath(k)
	return err == nil && windowsPathContains(cur, dir, os.Getenv)
}

// broadcastEnvironmentChange sends WM_SETTINGCHANGE "Environment" so Explorer
// reloads the environment it gives new terminals. Without it the new PATH only
// shows up after signing out.
func broadcastEnvironmentChange() {
	const (
		hwndBroadcast    = 0xffff
		wmSettingChange  = 0x001A
		smtoAbortIfHung  = 0x0002
		broadcastTimeout = 5000 // ms
	)
	env, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	procSendMessageTimeoutW.Call(hwndBroadcast, wmSettingChange, 0,
		uintptr(unsafe.Pointer(env)), smtoAbortIfHung, broadcastTimeout,
		uintptr(unsafe.Pointer(&result)))
}

// ownsConsole reports whether this process is alone on its console: Windows
// made the console for it, as when the exe is double-clicked in Explorer, and
// the window closes the moment it exits.
func ownsConsole() bool {
	if procGetConsoleProcessList.Find() != nil {
		return false
	}
	var pids [2]uint32
	n, _, _ := procGetConsoleProcessList.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n == 1
}

// keepConsoleOpen waits for Enter when the console closes on exit, so someone
// who double-clicked the exe can read what it did.
func keepConsoleOpen() {
	if !ownsConsole() {
		return
	}
	fmt.Print("\nPress Enter to close this window...")
	bufio.NewReader(os.Stdin).ReadString('\n')
}
