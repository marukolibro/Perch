package app

import (
	"image"
	"image/color"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/settings"
	"github.com/marukolibro/Perch/locales"
)

const (
	// grainTile is the side of the paper grain's tile, in pixels and points.
	grainTile int = 192
	// paperGrainLight and paperGrainDark are how strongly the grain marks
	// the sheet, as a fraction of full black or white.
	paperGrainLight float32 = 0.035
	paperGrainDark  float32 = 0.028
)

// themeChoice is a theme the settings offer.
type themeChoice struct {
	id    settings.Theme
	name  func() string
	about func() string
}

// accentChoice is a custom accent swatch offered in Appearance settings.
type accentChoice struct {
	id    settings.Accent
	label func() string
	color s.Color
}

// themeChoices lists the 6 curated dual-mode themes in gallery order.
func themeChoices() []themeChoice {
	return []themeChoice{
		{settings.ThemeAlabaster, func() string { return "Alabaster" }, locales.ThemeAlabasterAbout},
		{settings.ThemeEditorial, func() string { return "Editorial" }, locales.ThemeEditorialAbout},
		{settings.ThemeNordic, func() string { return "Nordic" }, locales.ThemeNordicAbout},
		{settings.ThemeRose, func() string { return "Rosé" }, locales.ThemeRoseAbout},
		{settings.ThemeMatcha, func() string { return "Matcha" }, locales.ThemeMatchaAbout},
		{settings.ThemeNoir, func() string { return "Noir" }, locales.ThemeNoirAbout},
	}
}

func accentChoices() []accentChoice {
	return []accentChoice{
		{settings.AccentAuto, locales.AccentAuto, s.Transparent},
		{settings.AccentBlue, locales.AccentBlue, s.Hex("#1677ff")},
		{settings.AccentIndigo, locales.AccentIndigo, s.Hex("#6d5ef6")},
		{settings.AccentEmerald, locales.AccentEmerald, s.Hex("#10985c")},
		{settings.AccentAmber, locales.AccentAmber, s.Hex("#c97a08")},
		{settings.AccentRose, locales.AccentRose, s.Hex("#d63b64")},
		{settings.AccentSlate, locales.AccentSlate, s.Hex("#475569")},
	}
}

// paletteFor returns the colors of a theme in one appearance with optional
// accent color override.
func paletteFor(theme settings.Theme, accent settings.Accent, dark bool) palette {
	var p palette
	switch {
	case theme == settings.ThemeEditorial && dark:
		p = editorialDarkPalette()
	case theme == settings.ThemeEditorial:
		p = editorialLightPalette()
	case theme == settings.ThemeNordic && dark:
		p = nordicDarkPalette()
	case theme == settings.ThemeNordic:
		p = nordicLightPalette()
	case theme == settings.ThemeRose && dark:
		p = roseDarkPalette()
	case theme == settings.ThemeRose:
		p = roseLightPalette()
	case theme == settings.ThemeMatcha && dark:
		p = matchaDarkPalette()
	case theme == settings.ThemeMatcha:
		p = matchaLightPalette()
	case theme == settings.ThemeNoir && dark:
		p = noirDarkPalette()
	case theme == settings.ThemeNoir:
		p = noirLightPalette()
	case dark:
		p = alabasterDarkPalette()
	default:
		p = alabasterLightPalette()
	}
	p = applyAccentOverride(p, accent, dark)
	return p.completed(dark)
}

func applyAccentOverride(p palette, accent settings.Accent, dark bool) palette {
	if accent == "" || accent == settings.AccentAuto {
		return p
	}
	var c s.Color
	switch accent {
	case settings.AccentBlue:
		c = s.Hex("#1677ff")
		if dark {
			c = s.Hex("#3b8bff")
		}
	case settings.AccentIndigo:
		c = s.Hex("#6d5ef6")
		if dark {
			c = s.Hex("#8b7dff")
		}
	case settings.AccentEmerald:
		c = s.Hex("#10985c")
		if dark {
			c = s.Hex("#27c983")
		}
	case settings.AccentAmber:
		c = s.Hex("#c97a08")
		if dark {
			c = s.Hex("#e8a33a")
		}
	case settings.AccentRose:
		c = s.Hex("#d63b64")
		if dark {
			c = s.Hex("#ef688c")
		}
	case settings.AccentSlate:
		c = s.Hex("#475569")
		if dark {
			c = s.Hex("#94a3b8")
		}
	default:
		return p
	}
	p.accent = c
	p.fill = c
	p.changed = c
	p.accentText = s.Hex("#ffffff")
	p.fillText = s.Hex("#ffffff")
	if dark && accent == settings.AccentSlate {
		p.accentText = s.Hex("#0f172a")
		p.fillText = s.Hex("#0f172a")
	}
	if dark {
		p.selection = c.Alpha(0.24)
	} else {
		p.selection = c.Alpha(0.17)
	}
	return p
}

// completed fills the colors a theme leaves to follow from its others.
func (p palette) completed(dark bool) palette {
	if p.elevated.A == 0 {
		p.elevated = p.sidebar
	}
	if p.glassHover.A == 0 {
		if dark {
			p.glassHover = s.RGBA(255, 255, 255, 0.075)
		} else {
			p.glassHover = s.RGBA(15, 23, 42, 0.055)
		}
	}
	if p.glassSelected.A == 0 {
		if dark {
			p.glassSelected = s.RGBA(255, 255, 255, 0.13)
		} else {
			p.glassSelected = s.RGBA(15, 23, 42, 0.095)
		}
	}
	if p.chromeBorder.A == 0 {
		if dark {
			p.chromeBorder = s.RGBA(255, 255, 255, 0.11)
		} else {
			p.chromeBorder = s.RGBA(15, 23, 42, 0.095)
		}
	}
	if p.accentText.A == 0 {
		p.accentText = s.Hex("#ffffff")
	}
	if p.fill.A == 0 {
		p.fill = p.accent
	}
	if p.code.A == 0 {
		p.code = p.text
	}
	if p.gutter.A == 0 {
		p.gutter = p.muted.Alpha(0.55)
	}
	if p.gutterNow.A == 0 {
		p.gutterNow = p.text
	}
	if p.selection.A == 0 {
		p.selection = p.accent.Alpha(0.20)
	}
	return p
}

// Alabaster — Tahoe optical clarity (default).
func alabasterLightPalette() palette {
	return palette{
		background:   s.Hex("#ffffff"),
		elevated:     s.Hex("#f4f7fb"),
		sidebar:      s.Hex("#edf2f8"),
		hover:        s.Hex("#e3ebf5"),
		border:       s.RGBA(14, 24, 44, 0.09),
		chromeBorder: s.RGBA(14, 24, 44, 0.10),
		text:         s.Hex("#101622"),
		muted:        s.Hex("#5f6e85"),
		accent:       s.Hex("#1677ff"),
		warning:      s.Hex("#b4690e"),
		danger:       s.Hex("#d93044"),
		keyword:      s.Hex("#5b46e0"),
		typeName:     s.Hex("#087f7c"),
		function:     s.Hex("#0f62d8"),
		str:          s.Hex("#0d8252"),
		number:       s.Hex("#b9560a"),
		comment:      s.Hex("#8795aa"),
		markup:       s.Hex("#7849c2"),
		code:         s.Hex("#172030"),
		gutter:       s.Hex("#8c9bb1"),
		gutterNow:    s.Hex("#101622"),
		selection:    s.RGBA(22, 119, 255, 0.17),
		added:        s.Hex("#10985c"),
		changed:      s.Hex("#1677ff"),
		removed:      s.Hex("#e03647"),
	}
}

func alabasterDarkPalette() palette {
	return palette{
		background:    s.Hex("#131722"),
		elevated:      s.Hex("#1b2231"),
		sidebar:       s.Hex("#0d1018"),
		hover:         s.Hex("#242d3e"),
		glassHover:    s.RGBA(216, 232, 255, 0.08),
		glassSelected: s.RGBA(59, 139, 255, 0.16),
		border:        s.RGBA(210, 226, 255, 0.10),
		chromeBorder:  s.RGBA(210, 226, 255, 0.13),
		text:          s.Hex("#ebf1fa"),
		muted:         s.Hex("#8897af"),
		accent:        s.Hex("#3b8bff"),
		warning:       s.Hex("#efb348"),
		danger:        s.Hex("#ff6470"),
		keyword:       s.Hex("#a79cff"),
		typeName:      s.Hex("#4fd8ca"),
		function:      s.Hex("#6bb4ff"),
		str:           s.Hex("#73dca6"),
		number:        s.Hex("#f0b86b"),
		comment:       s.Hex("#61718a"),
		markup:        s.Hex("#c6a4ff"),
		code:          s.Hex("#dde6f4"),
		gutter:        s.Hex("#58677e"),
		gutterNow:     s.Hex("#ebf1fb"),
		selection:     s.RGBA(59, 139, 255, 0.24),
		added:         s.Hex("#27c983"),
		changed:       s.Hex("#3b8bff"),
		removed:       s.Hex("#ff6470"),
	}
}

// Editorial — warm book paper with delicate grain.
func editorialLightPalette() palette {
	return palette{
		background: s.Hex("#faf6ee"),
		elevated:   s.Hex("#f2ece1"),
		sidebar:    s.Hex("#ece5d8"),
		hover:      s.Hex("#e3dbcd"),
		border:     s.RGBA(44, 34, 24, 0.10),
		text:       s.Hex("#26211c"),
		muted:      s.Hex("#756a5d"),
		accent:     s.Hex("#b54a28"),
		warning:    s.Hex("#9a5d0e"),
		danger:     s.Hex("#b3382c"),
		keyword:    s.Hex("#a63d20"),
		typeName:   s.Hex("#1f6f66"),
		function:   s.Hex("#2d5b9e"),
		str:        s.Hex("#4c722a"),
		number:     s.Hex("#9a5d0e"),
		comment:    s.Hex("#968a7b"),
		markup:     s.Hex("#7a4a9e"),
		code:       s.Hex("#2c251f"),
		gutter:     s.Hex("#9a8f80"),
		gutterNow:  s.Hex("#26211c"),
		added:      s.Hex("#3d8247"),
		changed:    s.Hex("#b54a28"),
		removed:    s.Hex("#c43d33"),
		grain:      paperGrainLight,
	}
}

func editorialDarkPalette() palette {
	return palette{
		background: s.Hex("#1b1815"),
		elevated:   s.Hex("#25211d"),
		sidebar:    s.Hex("#13110f"),
		hover:      s.Hex("#302b25"),
		border:     s.RGBA(255, 244, 226, 0.10),
		text:       s.Hex("#ece4d7"),
		muted:      s.Hex("#998e7e"),
		accent:     s.Hex("#e08358"),
		warning:    s.Hex("#e4b261"),
		danger:     s.Hex("#e5705f"),
		keyword:    s.Hex("#ec966e"),
		typeName:   s.Hex("#74c2b5"),
		function:   s.Hex("#8db4e8"),
		str:        s.Hex("#a7c979"),
		number:     s.Hex("#e4b261"),
		comment:    s.Hex("#72685b"),
		markup:     s.Hex("#c3a0e0"),
		code:       s.Hex("#e7dfd2"),
		gutter:     s.Hex("#6f6559"),
		gutterNow:  s.Hex("#ece4d7"),
		added:      s.Hex("#7bc97a"),
		changed:    s.Hex("#e08358"),
		removed:    s.Hex("#e5705f"),
		grain:      paperGrainDark,
	}
}

// Nordic — cool Scandinavian frost.
func nordicLightPalette() palette {
	return palette{
		background: s.Hex("#f5f8fc"),
		elevated:   s.Hex("#eaf0f7"),
		sidebar:    s.Hex("#e3ecf5"),
		hover:      s.Hex("#d8e4f0"),
		border:     s.RGBA(28, 44, 68, 0.09),
		text:       s.Hex("#1c2633"),
		muted:      s.Hex("#5c6f85"),
		accent:     s.Hex("#2a7ba8"),
		warning:    s.Hex("#a86238"),
		danger:     s.Hex("#c44555"),
		keyword:    s.Hex("#3e629c"),
		typeName:   s.Hex("#257f82"),
		function:   s.Hex("#256699"),
		str:        s.Hex("#427a5b"),
		number:     s.Hex("#a86238"),
		comment:    s.Hex("#7f92a6"),
		markup:     s.Hex("#6d59a0"),
		code:       s.Hex("#233040"),
		gutter:     s.Hex("#8596aa"),
		gutterNow:  s.Hex("#1c2633"),
		added:      s.Hex("#39865c"),
		changed:    s.Hex("#2a7ba8"),
		removed:    s.Hex("#c44555"),
	}
}

func nordicDarkPalette() palette {
	return palette{
		background: s.Hex("#1f2530"),
		elevated:   s.Hex("#272f3d"),
		sidebar:    s.Hex("#171c25"),
		hover:      s.Hex("#313b4c"),
		border:     s.RGBA(216, 228, 245, 0.10),
		text:       s.Hex("#dce5f2"),
		muted:      s.Hex("#8896ab"),
		accent:     s.Hex("#6cbde0"),
		warning:    s.Hex("#d99e70"),
		danger:     s.Hex("#df7382"),
		keyword:    s.Hex("#88aad9"),
		typeName:   s.Hex("#80c7ca"),
		function:   s.Hex("#7cb4e0"),
		str:        s.Hex("#9ac789"),
		number:     s.Hex("#d99e70"),
		comment:    s.Hex("#647287"),
		markup:     s.Hex("#b49cd9"),
		code:       s.Hex("#d8e2ef"),
		gutter:     s.Hex("#5c697d"),
		gutterNow:  s.Hex("#dce5f2"),
		added:      s.Hex("#7dc48d"),
		changed:    s.Hex("#6cbde0"),
		removed:    s.Hex("#df7382"),
	}
}

// Rosé — muted rose dawn and twilight.
func roseLightPalette() palette {
	return palette{
		background: s.Hex("#fcf6f5"),
		elevated:   s.Hex("#f4eaea"),
		sidebar:    s.Hex("#efe3e3"),
		hover:      s.Hex("#e6d8d9"),
		border:     s.RGBA(62, 36, 48, 0.09),
		text:       s.Hex("#30242c"),
		muted:      s.Hex("#7e6873"),
		accent:     s.Hex("#b54d6c"),
		warning:    s.Hex("#b36b32"),
		danger:     s.Hex("#c43652"),
		keyword:    s.Hex("#9d4467"),
		typeName:   s.Hex("#2a7c82"),
		function:   s.Hex("#66559d"),
		str:        s.Hex("#557d47"),
		number:     s.Hex("#b36b32"),
		comment:    s.Hex("#9c8590"),
		markup:     s.Hex("#7d52a8"),
		code:       s.Hex("#352831"),
		gutter:     s.Hex("#a18a96"),
		gutterNow:  s.Hex("#30242c"),
		added:      s.Hex("#498256"),
		changed:    s.Hex("#b54d6c"),
		removed:    s.Hex("#c43652"),
	}
}

func roseDarkPalette() palette {
	return palette{
		background: s.Hex("#1f1b28"),
		elevated:   s.Hex("#282334"),
		sidebar:    s.Hex("#17141f"),
		hover:      s.Hex("#332c42"),
		border:     s.RGBA(235, 220, 248, 0.10),
		text:       s.Hex("#eae2ee"),
		muted:      s.Hex("#9388a6"),
		accent:     s.Hex("#e088a3"),
		warning:    s.Hex("#ebb182"),
		danger:     s.Hex("#eb6c83"),
		keyword:    s.Hex("#e290aa"),
		typeName:   s.Hex("#7bc6c9"),
		function:   s.Hex("#b5a0e8"),
		str:        s.Hex("#a6ca95"),
		number:     s.Hex("#ebb182"),
		comment:    s.Hex("#716582"),
		markup:     s.Hex("#d0a2ec"),
		code:       s.Hex("#e6deeb"),
		gutter:     s.Hex("#6a5f7a"),
		gutterNow:  s.Hex("#eae2ee"),
		added:      s.Hex("#8ac79a"),
		changed:    s.Hex("#e088a3"),
		removed:    s.Hex("#eb6c83"),
	}
}

// Matcha — gentle moss paper for long coding sessions.
func matchaLightPalette() palette {
	return palette{
		background: s.Hex("#f5f6ee"),
		elevated:   s.Hex("#ebede1"),
		sidebar:    s.Hex("#e4e7d8"),
		hover:      s.Hex("#dadec9"),
		border:     s.RGBA(36, 48, 34, 0.10),
		text:       s.Hex("#222921"),
		muted:      s.Hex("#626e60"),
		accent:     s.Hex("#3f7d55"),
		warning:    s.Hex("#a8611e"),
		danger:     s.Hex("#be3c3c"),
		keyword:    s.Hex("#33754a"),
		typeName:   s.Hex("#1f7378"),
		function:   s.Hex("#3a5f96"),
		str:        s.Hex("#6b7d26"),
		number:     s.Hex("#a8611e"),
		comment:    s.Hex("#859182"),
		markup:     s.Hex("#735398"),
		code:       s.Hex("#262e25"),
		gutter:     s.Hex("#859182"),
		gutterNow:  s.Hex("#222921"),
		added:      s.Hex("#3f7d55"),
		changed:    s.Hex("#3a5f96"),
		removed:    s.Hex("#be3c3c"),
		grain:      0.024,
	}
}

func matchaDarkPalette() palette {
	return palette{
		background: s.Hex("#1b221e"),
		elevated:   s.Hex("#232c27"),
		sidebar:    s.Hex("#141916"),
		hover:      s.Hex("#2c3831"),
		border:     s.RGBA(214, 236, 218, 0.10),
		text:       s.Hex("#e2e9e2"),
		muted:      s.Hex("#88998c"),
		accent:     s.Hex("#78bd8b"),
		warning:    s.Hex("#e0aa6a"),
		danger:     s.Hex("#df7370"),
		keyword:    s.Hex("#86cc98"),
		typeName:   s.Hex("#72c4be"),
		function:   s.Hex("#8fb4e8"),
		str:        s.Hex("#b8cb76"),
		number:     s.Hex("#e0aa6a"),
		comment:    s.Hex("#607062"),
		markup:     s.Hex("#be9be0"),
		code:       s.Hex("#dce5dd"),
		gutter:     s.Hex("#5b6b5e"),
		gutterNow:  s.Hex("#e2e9e2"),
		added:      s.Hex("#78bd8b"),
		changed:    s.Hex("#8fb4e8"),
		removed:    s.Hex("#df7370"),
		grain:      0.020,
	}
}

// Noir — crisp monochrome editorial contrast.
func noirLightPalette() palette {
	return palette{
		background: s.Hex("#ffffff"),
		elevated:   s.Hex("#f4f4f5"),
		sidebar:    s.Hex("#ececef"),
		hover:      s.Hex("#e4e4e7"),
		border:     s.RGBA(9, 9, 11, 0.09),
		text:       s.Hex("#09090b"),
		muted:      s.Hex("#71717a"),
		accent:     s.Hex("#18181b"),
		accentText: s.Hex("#ffffff"),
		fillText:   s.Hex("#ffffff"),
		warning:    s.Hex("#b45309"),
		danger:     s.Hex("#dc2626"),
		keyword:    s.Hex("#09090b"),
		typeName:   s.Hex("#3f3f46"),
		function:   s.Hex("#2563eb"),
		str:        s.Hex("#166534"),
		number:     s.Hex("#9a3412"),
		comment:    s.Hex("#a1a1aa"),
		markup:     s.Hex("#52525b"),
		code:       s.Hex("#18181b"),
		gutter:     s.Hex("#a1a1aa"),
		gutterNow:  s.Hex("#09090b"),
		added:      s.Hex("#15803d"),
		changed:    s.Hex("#2563eb"),
		removed:    s.Hex("#dc2626"),
	}
}

func noirDarkPalette() palette {
	return palette{
		background: s.Hex("#0e0e10"),
		elevated:   s.Hex("#18181b"),
		sidebar:    s.Hex("#080809"),
		hover:      s.Hex("#27272a"),
		border:     s.RGBA(255, 255, 255, 0.10),
		text:       s.Hex("#fafafa"),
		muted:      s.Hex("#a1a1aa"),
		accent:     s.Hex("#e4e4e7"),
		accentText: s.Hex("#09090b"),
		fillText:   s.Hex("#09090b"),
		warning:    s.Hex("#fbbf24"),
		danger:     s.Hex("#f87171"),
		keyword:    s.Hex("#e4e4e7"),
		typeName:   s.Hex("#a1a1aa"),
		function:   s.Hex("#93c5fd"),
		str:        s.Hex("#86efac"),
		number:     s.Hex("#fdba74"),
		comment:    s.Hex("#52525b"),
		markup:     s.Hex("#d4d4d8"),
		code:       s.Hex("#f4f4f5"),
		gutter:     s.Hex("#52525b"),
		gutterNow:  s.Hex("#fafafa"),
		added:      s.Hex("#4ade80"),
		changed:    s.Hex("#93c5fd"),
		removed:    s.Hex("#f87171"),
	}
}

// grainHash is a small integer hash that makes the grain the same every time.
func grainHash(x uint32, y uint32) uint32 {
	h := x*374761393 + y*668265263
	h = (h ^ (h >> 13)) * 1274126177
	return h ^ (h >> 16)
}

// grainImage bakes a tile of faint specks: dark ones for a light sheet and
// light ones for a dark sheet. Its pixels are premultiplied by their alpha.
func grainImage(strength float32, dark bool) *image.RGBA {
	tile := image.NewRGBA(image.Rect(0, 0, grainTile, grainTile))
	for y := range grainTile {
		for x := range grainTile {
			noise := float32(grainHash(uint32(x), uint32(y))&0xFF) / 255
			alpha := uint8(noise*strength*255 + 0.5)
			ink := uint8(0)
			if dark {
				ink = alpha
			}
			tile.SetRGBA(x, y, color.RGBA{R: ink, G: ink, B: ink, A: alpha})
		}
	}
	return tile
}

// grainView lays the theme's grain over the window, where the pointer passes
// through it.
func (a *App) grainView() {
	size := float32(grainTile)
	ui.DynamicOn(func() *ui.Bitmap { return a.currentLook().grain }, func(grain *ui.Bitmap) {
		if grain == nil {
			return
		}
		ui.Box().Key("grain").Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)).PassThrough(true).IgnoreInput(true).AccessHidden(true).
			Draw(func(p *ui.Painter, r ui.Rect) {
				for y := float32(0); y < r.H; y += size {
					for x := float32(0); x < r.W; x += size {
						tile := ui.Rect{X: r.X + x, Y: r.Y + y, W: min(size, r.W-x), H: min(size, r.H-y)}
						p.ImageRegion(grain, ui.Rect{W: tile.W, H: tile.H}, tile, ui.ImageOptions{})
					}
				}
			})
	})
}

// themePreview draws a refined mini macOS Tahoe window with glass sidebar,
// floating stage, active pill tab, and realistic syntax-highlighted code lines.
func themePreview(p *ui.Painter, r ui.Rect, colors palette) {
	p.Fill(r, colors.sidebar, 0)
	rail := r.W * 0.29
	// Mini traffic light dots in the sidebar header.
	for i, c := range []s.Color{s.Hex("#FF5F57"), s.Hex("#FEBC2E"), s.Hex("#28C840")} {
		p.Fill(ui.Rect{X: r.X + 7 + float32(i)*6, Y: r.Y + 7, W: 3.5, H: 3.5}, c, 1.75)
	}
	// Sidebar rows.
	for row, width := range []float32{0.72, 0.56, 0.78, 0.44} {
		bar := ui.Rect{X: r.X + 7, Y: r.Y + 19 + float32(row)*10.5, W: (rail - 12) * width * 1.15, H: 3.5}
		tint := colors.muted.Alpha(0.45)
		if row == 0 {
			tint = colors.accent.Alpha(0.90)
		}
		p.Fill(bar, tint, 1.75)
	}
	// Floating rounded editor stage card.
	panel := ui.Rect{X: r.X + rail + 1, Y: r.Y + 5, W: r.W - rail - 6, H: r.H - 10}
	p.Fill(panel, colors.background, 6)
	// Pill tab strip inside the stage header.
	p.Fill(ui.Rect{X: panel.X + 6, Y: panel.Y + 5, W: 28, H: 7}, colors.elevated, 3.5)
	p.Fill(ui.Rect{X: panel.X + 37, Y: panel.Y + 5, W: 20, H: 7}, colors.glassHover, 3.5)
	p.Fill(ui.Rect{X: panel.X, Y: panel.Y + 15, W: panel.W, H: 1}, colors.border, 0)
	// Subtle active line highlight.
	p.Fill(ui.Rect{X: panel.X + 2, Y: panel.Y + 29, W: panel.W - 4, H: 9}, colors.accent.Alpha(0.10), 2)
	// Crisp syntax-colored code lines.
	lines := []struct {
		indent float32
		parts  []s.Color
		widths []float32
	}{
		{0, []s.Color{colors.keyword, colors.function, colors.code}, []float32{16, 22, 10}},
		{8, []s.Color{colors.typeName, colors.code, colors.str}, []float32{14, 8, 30}},
		{8, []s.Color{colors.keyword, colors.number, colors.code}, []float32{18, 12, 16}},
		{8, []s.Color{colors.comment}, []float32{46}},
		{0, []s.Color{colors.code}, []float32{8}},
	}
	for row, line := range lines {
		x := panel.X + 7 + line.indent
		y := panel.Y + 21 + float32(row)*9.5
		for i, w := range line.widths {
			p.Fill(ui.Rect{X: x, Y: y, W: w, H: 3.5}, line.parts[i], 1.75)
			x += w + 3.5
		}
	}
	// Tiny floating Micro-HUD pill in the bottom right.
	p.Fill(ui.Rect{X: panel.X + panel.W - 28, Y: panel.Y + panel.H - 11, W: 22, H: 6.5}, colors.elevated, 3.25)
	p.Fill(ui.Rect{X: panel.X + panel.W - 25, Y: panel.Y + panel.H - 9, W: 3, H: 3}, colors.added, 1.5)
}
