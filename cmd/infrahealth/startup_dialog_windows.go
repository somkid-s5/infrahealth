//go:build wails && windows

package main

import (
	"syscall"
	"unsafe"
)

func showDesktopStartupError(err error) {
	message := webView2StartupMessage(err)
	title, titleErr := syscall.UTF16PtrFromString("Infra Health Desktop")
	text, textErr := syscall.UTF16PtrFromString(message)
	if titleErr != nil || textErr != nil {
		return
	}
	messageBox := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
	_, _, _ = messageBox.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), 0x10)
}
