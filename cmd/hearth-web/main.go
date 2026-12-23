//go:build js

// Command hearth-web is Hearth's web app. The browser runs it as WebAssembly.
package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/saanuregh/hearth/internal/client"
	screens "github.com/saanuregh/hearth/internal/ui"
)

func main() {
	if err := screens.Fonts(); err != nil {
		log.Fatal(err)
	}
	host := client.New()
	app := screens.New(host, host.Start)
	host.Drive(app)
	mygo.App.WhenReady(func() { mygo.NewWindow(mygo.WindowOptions{Title: "Hearth", Content: ui.View(app.View)}) })
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
