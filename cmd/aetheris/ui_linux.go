//go:build linux

package main

/*
#cgo LDFLAGS: -ldl
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include "ui_linux_gtk.h"
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"aetheris-launcher/internal/app"
	"aetheris-launcher/internal/store"
	"aetheris-launcher/src/renderer"
)

var (
	linuxAppMu   sync.RWMutex
	linuxAppCtrl *app.App

	reqSeq    atomic.Int32
	dialogMu  sync.Mutex
	dialogMap = map[int]chan string{}
)

//export goLinuxTrayMode
func goLinuxTrayMode() C.int {
	linuxAppMu.RLock()
	defer linuxAppMu.RUnlock()
	if linuxAppCtrl != nil && linuxAppCtrl.TrayMode() {
		return 1
	}
	return 0
}

//export goLinuxPlay
func goLinuxPlay() {
	linuxAppMu.RLock()
	defer linuxAppMu.RUnlock()
	if linuxAppCtrl != nil {
		linuxAppCtrl.Emit("launcher:play", true)
	}
}

//export goOnLinuxDialogResult
func goOnLinuxDialogResult(reqID C.int, cPath *C.char) {
	id := int(reqID)
	val := ""
	if cPath != nil {
		val = C.GoString(cPath)
	}
	dialogMu.Lock()
	ch := dialogMap[id]
	delete(dialogMap, id)
	dialogMu.Unlock()
	if ch != nil {
		ch <- val
	}
}

//export goCancelLinuxDialogs
func goCancelLinuxDialogs() {
	dialogMu.Lock()
	pending := dialogMap
	dialogMap = map[int]chan string{}
	dialogMu.Unlock()
	for _, ch := range pending {
		ch <- ""
	}
}

//export goOnLinuxWindowActive
func goOnLinuxWindowActive(active C.int) {
	linuxAppMu.RLock()
	ctrl := linuxAppCtrl
	linuxAppMu.RUnlock()
	if ctrl != nil {
		ctrl.Emit("launcher:windowActive", active != 0)
	}
}

func showFatal(title, message string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, message)
}

func buildPlatformHooks(_ **app.App) app.PlatformHooks {
	return app.PlatformHooks{
		SelectFolder: func() string {
			return pickLinuxDialog(0, "Выберите папку Minecraft")
		},
		SelectJava: func() string {
			return pickLinuxDialog(1, "Выберите исполняемый файл Java")
		},
		SetWindowTheme: func(dark bool) {
			if dark {
				C.aetheris_linux_set_theme(1)
			} else {
				C.aetheris_linux_set_theme(0)
			}
		},
		AfterLaunch: func(action string) {
			switch action {
			case "tray":
				C.aetheris_linux_set_visible(0)
			case "minimize":
				C.aetheris_linux_set_visible(2)
			case "close":
				C.aetheris_linux_quit()
			}
		},
		SetWindowVisible: func(visible bool) {
			if visible {
				C.aetheris_linux_set_visible(1)
			} else {
				C.aetheris_linux_set_visible(0)
			}
		},
		Quit: func() {
			C.aetheris_linux_quit()
		},
	}
}

func pickLinuxDialog(mode int, title string) string {
	id := int(reqSeq.Add(1))
	ch := make(chan string, 1)
	dialogMu.Lock()
	dialogMap[id] = ch
	dialogMu.Unlock()

	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))
	C.aetheris_linux_pick_dialog(C.int(id), C.int(mode), cTitle)
	return <-ch
}

func runUI(controller *app.App, cfgStore *store.Store, baseURL string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	linuxAppMu.Lock()
	linuxAppCtrl = controller
	linuxAppMu.Unlock()
	defer func() {
		linuxAppMu.Lock()
		linuxAppCtrl = nil
		linuxAppMu.Unlock()
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		C.aetheris_linux_quit()
	}()

	iconBytes, _ := fs.ReadFile(renderer.Assets, "assets/aetheris-logo.png")
	var iconPtr *C.uchar
	var iconLen C.int
	if len(iconBytes) > 0 {
		iconPtr = (*C.uchar)(unsafe.Pointer(&iconBytes[0]))
		iconLen = C.int(len(iconBytes))
	}

	cURL := C.CString(baseURL)
	defer C.free(unsafe.Pointer(cURL))

	isDark := 1
	if cfgStore.GetPublicSettings().Theme == "light" {
		isDark = 0
	}

	iconPath := ""
	if file, err := os.CreateTemp("", "aetheris-*.png"); err == nil {
		defer os.Remove(file.Name())
		if _, err = file.Write(iconBytes); err == nil {
			iconPath = file.Name()
		}
		file.Close()
	}
	cIconPath := C.CString(iconPath)
	defer C.free(unsafe.Pointer(cIconPath))
	C.aetheris_linux_run(cIconPath, cURL, iconPtr, iconLen, C.int(isDark))
}
