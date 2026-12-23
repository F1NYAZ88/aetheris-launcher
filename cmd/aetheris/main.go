package main

import (
	"fmt"
	"os"

	"aetheris-launcher/internal/app"
	"aetheris-launcher/internal/store"
)

func main() {
	var controller *app.App
	hooks := buildPlatformHooks(&controller)
	release, err := singleInstance(func() {
		if hooks.SetWindowVisible != nil {
			hooks.SetWindowVisible(true)
		}
	})
	if err != nil {
		showFatal("Aetheris", err.Error())
		return
	}
	if release == nil {
		return
	}
	defer release()

	cfgStore, err := store.New()
	if err != nil {
		showFatal("Aetheris", fmt.Sprintf("Ошибка инициализации конфигурации: %v", err))
		os.Exit(1)
	}

	controller, err = app.NewApp(cfgStore, hooks)
	if err != nil {
		showFatal("Aetheris", fmt.Sprintf("Ошибка запуска: %v", err))
		os.Exit(1)
	}

	baseURL, stopHTTP, err := controller.StartHTTP()
	if err != nil {
		showFatal("Aetheris", fmt.Sprintf("Ошибка локального сервера: %v", err))
		os.Exit(1)
	}
	defer stopHTTP()

	runUI(controller, cfgStore, baseURL)
}
