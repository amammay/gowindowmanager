package main

import "embed"

// Menu item images (upstream WindowAction.image). The window-action items show
// Rectangle's template images, 30x20 PNGs that the native menu draws at 18x12 as
// upstream's updateWindowActionMenuItems does. They are embedded so a plain binary
// shows them as well as the app bundle.
//
//go:embed menu_images/*.png
var menuImageFS embed.FS

// menuImageData returns the PNG for an image name, or nil when there is none.
func menuImageData(name string) []byte {
	if name == "" {
		return nil
	}
	data, err := menuImageFS.ReadFile("menu_images/" + name + ".png")
	if err != nil {
		return nil
	}
	return data
}
