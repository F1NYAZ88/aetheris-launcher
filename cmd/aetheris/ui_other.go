//go:build !windows && !linux

package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"aetheris-launcher/internal/app"
	"aetheris-launcher/internal/platform"
	"aetheris-launcher/internal/store"
)

func showFatal(title, message string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, message)
}

func buildPlatformHooks(_ **app.App) app.PlatformHooks {
	return app.PlatformHooks{}
}

func runUI(_ *app.App, _ *store.Store, baseURL string) {
	fmt.Printf("Aetheris launcher UI available at %s\n", baseURL)
	_ = platform.OpenExternal(baseURL)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
}

func singleInstance(_ func()) (func(), error) { return func() {}, nil }
