package main

import (
	"fmt"
	"os"

	"aetheris-launcher/internal/app"
	"aetheris-launcher/internal/store"
)

func main() {
	cfgStore, err := store.New()
	if err != nil {
		showFatal("Aetheris", fmt.Sprintf("Ошибка инициализации конфигурации: %v", err))
		os.Exit(1)
	}

	var controller *app.App
	hooks := buildPlatformHooks(&controller)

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
	defer controller.KillRunningGame()

	runUI(controller, cfgStore, baseURL)
}
