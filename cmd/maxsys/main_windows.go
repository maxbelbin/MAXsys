package main

import (
	"syscall"
	"unsafe"

	"maxsys/internal/ui"
)

func main() {
	entries, bundle, err := loadBundle()
	if err == nil {
		err = ui.Run(entries, bundle)
	}
	if err != nil {
		message, _ := syscall.UTF16PtrFromString(err.Error())
		title, _ := syscall.UTF16PtrFromString("MAXsys")
		syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(
			0, uintptr(unsafe.Pointer(message)), uintptr(unsafe.Pointer(title)), 0x10)
	}
}
