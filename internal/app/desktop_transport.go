package app

import (
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"

	"changeme/internal/desktoptransport"
)

var windowsLoopbackBuild string

func desktopRuntimeTransport(goos, verifiedBuild string) application.Transport {
	if goos != "windows" || verifiedBuild != "1" {
		return nil
	}

	return desktoptransport.NewManager(application.NewHTTPTransport())
}

func desktopRuntimeAssets(handler http.Handler, transport application.Transport) application.AssetOptions {
	options := application.AssetOptions{Handler: handler}
	if manager, ok := transport.(*desktoptransport.Manager); ok {

		options.Middleware = manager.GuardAssets
	}
	return options
}
