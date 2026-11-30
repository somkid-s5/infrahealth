//go:build wails && windows && !mock

package main

import (
	"context"
	"fmt"

	hostassets "github.com/infrahealth/desktop/build/host"
	"github.com/infrahealth/desktop/internal/app"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	wailswindows "github.com/wailsapp/wails/v2/pkg/options/windows"
)

func uiModeAvailable() bool {
	return true
}

func runDesktop(ctx context.Context, databasePath, executable string) error {
	if err := requireWebView2Runtime(); err != nil {
		return err
	}
	path, err := resolveDatabasePath(databasePath)
	if err != nil {
		return err
	}
	service, store, err := app.NewLocalService(ctx, path, executable)
	if err != nil {
		return fmt.Errorf("could not open local Desktop Console state: %w", err)
	}
	defer store.Close()

	assets, err := hostassets.Assets("production")
	if err != nil {
		return err
	}
	binding := newInfraHealthBinding(service)
	return wails.Run(&options.App{
		Title:            "InfraHealth Public Edition",
		Width:            1440,
		Height:           960,
		MinWidth:         900,
		MinHeight:        600,
		Frameless:        true,
		BackgroundColour: options.NewRGB(17, 19, 21),
		Windows: &wailswindows.Options{
			Theme: wailswindows.Dark,
		},
		AssetServer: &assetserver.Options{
			Assets:     assets,
			Middleware: hostassets.InjectBindingBridge,
		},
		Bind:      []interface{}{binding},
		OnStartup: binding.startup,
	})
}
