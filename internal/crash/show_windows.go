//go:build windows

package crash

import (
	"syscall"
	"unsafe"
)

var procMessageBox = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")

const (
	mbOK         = 0x0
	mbIconError  = 0x10
	mbSetFore    = 0x10000
	mbTopMost    = 0x40000
	mbDefaultDes = mbOK | mbIconError | mbSetFore | mbTopMost
)

// show — системное окно с сообщением; без cgo.
func show(title, text string) {
	t, err1 := syscall.UTF16PtrFromString(text)
	c, err2 := syscall.UTF16PtrFromString(title)
	if err1 != nil || err2 != nil {
		return
	}
	procMessageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), mbDefaultDes)
}
