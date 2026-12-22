package launch

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

func shellURL(raw string) error {
	verb, _ := syscall.UTF16PtrFromString("open")
	target, err := syscall.UTF16PtrFromString(raw)
	if err != nil {
		return err
	}
	proc := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	rc, _, _ := proc.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
	runtime.KeepAlive(target)
	runtime.KeepAlive(verb)
	if rc <= 32 {
		return errors.New("Windows could not open the destination")
	}
	return nil
}
func openBrowser(u string) error { return shellURL(u) }

func openChrome(u string) error { return shellURL("google-chrome:" + u) }
