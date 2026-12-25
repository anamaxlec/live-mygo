//go:build darwin || windows

package app

import (
	"bytes"
	"image/png"

	"github.com/egoist/mygo/ui"
	appassets "live-mygo/assets"
)

var appIconPNG = readAsset("app-icon.png")
var appIconDarkPNG = readAsset("app-icon-dark.png")

func readAsset(name string) []byte {
	data, err := appassets.Files.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return data
}

func bitmapAsset(name string) *ui.Bitmap {
	img, err := png.Decode(bytes.NewReader(readAsset(name)))
	if err != nil {
		panic(err)
	}
	return ui.NewBitmap(img)
}
