package main

import (
	"bufio"
	"embed"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"whynet/internal/etw"
	"whynet/internal/health"
	"whynet/internal/probe"
	"whynet/rules"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if probe.QUICMain(os.Args[1:]) { // the HTTP/3 child: no window
		return
	}
	jobs := map[string]etw.Job{"names": probe.NameJob, "fix": func(rw *bufio.ReadWriter) error { // the health fixes (docs/health.md)
		_, m, err := rules.Load()
		if err != nil {
			return err
		}
		return health.FixJob(m)(rw)
	}}
	if ran, err := etw.HelperMain(os.Args[1:], jobs); ran { // the elevated helper (UDP, frames, fixes): no window
		if err != nil {
			os.Exit(1)
		}
		return
	}
	app, err := NewApp()
	if err != nil {
		println("whynet:", err.Error())
		os.Exit(1)
	}
	go probe.SweepProfiles() // folders of browsers an earlier run could not remove
	err = wails.Run(&options.App{
		Title:            "whynet",
		Width:            1080,
		Height:           680,
		MinWidth:         560,
		MinHeight:        400,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: &options.RGBA{R: 0x15, G: 0x1f, B: 0x32, A: 255}, // the page's own background: no white flash
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind:             []interface{}{app},
		Windows:          &windows.Options{Theme: windows.Dark},      // the frontend restores the saved theme
		DragAndDrop:      &options.DragAndDrop{EnableFileDrop: true}, // a browser record (.har) or saved WhyNet reports (.md)
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
