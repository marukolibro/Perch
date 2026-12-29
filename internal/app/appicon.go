package app

import (
	"bytes"
	_ "embed"
	"image/png"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/icon-128.png
var embeddedAppIconPNG []byte

var (
	appIconOnce   sync.Once
	appIconBitmap *ui.Bitmap
)

// loadAppIcon decodes Perch's embedded Retina app icon once for reuse across
// Welcome, Settings, and Updates without touching disk on startup.
func loadAppIcon() *ui.Bitmap {
	appIconOnce.Do(func() {
		img, err := png.Decode(bytes.NewReader(embeddedAppIconPNG))
		if err != nil {
			return
		}
		appIconBitmap = ui.NewBitmap(img)
	})
	return appIconBitmap
}

// appIconView renders Perch's full-color macOS squircle icon at size×size DIPs.
func appIconView(size float32) ui.Element {
	bmp := loadAppIcon()
	if bmp == nil {
		return ui.Icon(iconPerch).Style(s.FontSize(size * 0.6))
	}
	return ui.Image(bmp).Fit(ui.Contain).Style(s.Width(size), s.Height(size), s.NoShrink(true)).AccessHidden(true)
}
