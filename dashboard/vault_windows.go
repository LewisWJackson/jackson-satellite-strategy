package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

func hide(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

type dataBlob struct {
	Size  uint32
	Bytes *byte
}

func protect(data []byte, method string) ([]byte, error) {
	if len(data) == 0 || len(data) > 65536 {
		return nil, errVault
	}
	in := dataBlob{uint32(len(data)), &data[0]}
	var out dataBlob
	ok, _, _ := syscall.NewLazyDLL("crypt32.dll").NewProc(method).Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	runtime.KeepAlive(in)
	if ok == 0 || out.Bytes == nil {
		return nil, errVault
	}
	defer syscall.LocalFree(syscall.Handle(uintptr(unsafe.Pointer(out.Bytes))))
	return append([]byte(nil), unsafe.Slice(out.Bytes, int(out.Size))...), nil
}
func vaultRead(dir string) ([]byte, error) {
	b, e := os.ReadFile(filepath.Join(dir, "account.dpapi"))
	if e != nil {
		return nil, errVault
	}
	return protect(b, "CryptUnprotectData")
}
func vaultWrite(dir string, v []byte) error {
	b, e := protect(v, "CryptProtectData")
	if e != nil {
		return e
	}
	return atomicWrite(filepath.Join(dir, "account.dpapi"), b)
}
func vaultDelete(dir string) error {
	if e := os.Remove(filepath.Join(dir, "account.dpapi")); e != nil && !os.IsNotExist(e) {
		return errVault
	}
	return nil
}
