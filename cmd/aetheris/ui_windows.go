//go:build windows

package main

import (
	"runtime"
	"sync"

	"github.com/jchv/go-webview2"

	"aetheris-launcher/internal/app"
	"aetheris-launcher/internal/platform"
	"aetheris-launcher/internal/store"
)

var (
	mainWinMu sync.Mutex
	mainWin   webview2.WebView
)

func showFatal(title, message string) {
	platform.ShowErrorBox(title, message)
}

func buildPlatformHooks(_ **app.App) app.PlatformHooks {
	return app.PlatformHooks{
		SelectFolder: func() string {
			var hwnd uintptr
			mainWinMu.Lock()
			if mainWin != nil {
				hwnd = uintptr(mainWin.Window())
			}
			mainWinMu.Unlock()
			return platform.SelectFolderDialog(hwnd, "Выберите папку Minecraft")
		},
		SelectJava: func() string {
			var hwnd uintptr
			mainWinMu.Lock()
			if mainWin != nil {
				hwnd = uintptr(mainWin.Window())
			}
			mainWinMu.Unlock()
			return platform.SelectJavaDialog(hwnd)
		},
		SetWindowTheme: func(dark bool) {
			mainWinMu.Lock()
			w := mainWin
			mainWinMu.Unlock()
			if w != nil {
				w.Dispatch(func() {
					platform.ApplyWindowTheme(uintptr(w.Window()), dark)
				})
			}
		},
		SetWindowVisible: func(visible bool) {
			mainWinMu.Lock()
			w := mainWin
			mainWinMu.Unlock()
			if w != nil {
				w.Dispatch(func() {
					platform.SetWindowVisible(uintptr(w.Window()), visible)
				})
			}
		},
	}
}

func runUI(_ *app.App, cfgStore *store.Store, baseURL string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		DataPath:  platform.LocalWebViewDataDir(),
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  "Aetheris",
			Width:  1080,
			Height: 700,
			IconId: 1,
			Center: true,
		},
	})
	if w == nil {
		platform.ShowErrorBox(
			"Aetheris — требуется Microsoft Edge WebView2",
			"Не найден компонент Microsoft Edge WebView2 Runtime.\nУстановите его со страницы Microsoft и запустите лаунчер снова.",
		)
		_ = platform.OpenExternal("https://go.microsoft.com/fwlink/p/?LinkId=2124703")
		return
	}

	mainWinMu.Lock()
	mainWin = w
	mainWinMu.Unlock()

	defer func() {
		mainWinMu.Lock()
		mainWin = nil
		mainWinMu.Unlock()
		w.Destroy()
	}()

	w.SetSize(880, 580, webview2.HintMin)
	isDark := cfgStore.GetPublicSettings().Theme != "light"
	platform.ApplyWindowTheme(uintptr(w.Window()), isDark)

	w.Navigate(baseURL)
	w.Run()
}
