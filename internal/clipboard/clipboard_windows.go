//go:build windows

package clipboard

import (
	"syscall"
	"unsafe"
)

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procOpen         = user32.NewProc("OpenClipboard")
	procClose        = user32.NewProc("CloseClipboard")
	procGetData      = user32.NewProc("GetClipboardData")
	procGlobalLock   = kernel32.NewProc("GlobalLock")
	procGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	procGlobalSize   = kernel32.NewProc("GlobalSize")
	procMove         = kernel32.NewProc("RtlMoveMemory")
)

const cfUnicodeText = 13

func read() string {
	if r, _, _ := procOpen.Call(0); r == 0 {
		return ""
	}
	defer procClose.Call()
	h, _, _ := procGetData.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	size, _, _ := procGlobalSize.Call(h)
	if size < 2 || size > maxBytes {
		return ""
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(h)
	// Копируем из памяти системы без преобразования адреса в указатель Go.
	buf := make([]uint16, size/2)
	procMove.Call(uintptr(unsafe.Pointer(&buf[0])), p, size/2*2)
	return syscall.UTF16ToString(buf)
}
