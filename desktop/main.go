package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()
	app.startup()

	err := wails.Run(&options.App{
		Title:     "docufank",
		Width:     1280,
		Height:    820,
		MinWidth:  1050,
		MinHeight: 700,

		AssetServer: &assetserver.Options{
			Assets: assets,
		},

		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		log.Fatal(err)
	}
}
