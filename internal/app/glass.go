package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/internal/settings"
)

// chromeControlHeight is the unified height of every floating glass capsule
// and standalone circular/pill chrome button across sidebar and stage headers.
const chromeControlHeight float32 = 28

// chromeIcon pairs an Apple SF Symbol (drawn natively on macOS via AppKit with
// bounded LRU caching) with a Lucide SVG fallback for other platforms.
type chromeIcon struct {
	symbol string
	svg    *ui.SVG
}

var (
	symFiles        = chromeIcon{"folder", iconFiles}
	symSearch       = chromeIcon{"magnifyingglass", iconSearch}
	symGit          = chromeIcon{"arrow.triangle.branch", iconChanges}
	symSettings     = chromeIcon{"gearshape", iconSettings}
	symSidebar      = chromeIcon{"sidebar.left", iconSidebar}
	symSplitRight   = chromeIcon{"rectangle.split.2x1", iconColumns}
	symSplitDown    = chromeIcon{"rectangle.split.1x2", iconRows}
	symSwap         = chromeIcon{"arrow.left.arrow.right", iconSwap}
	symClose        = chromeIcon{"xmark", iconClose}
	symPlus         = chromeIcon{"plus", iconPlus}
	symOutline      = chromeIcon{"list.bullet.indent", iconOutline}
	symBlame        = chromeIcon{"person.text.rectangle", iconBlame}
	symHistory      = chromeIcon{"clock.arrow.circlepath", iconHistory}
	symFilePlus     = chromeIcon{"doc.badge.plus", iconFilePlus}
	symFileDoc      = chromeIcon{"doc.text", iconFile}
	symFolderPlus   = chromeIcon{"folder.badge.plus", iconFolderPlus}
	symLocate       = chromeIcon{"scope", iconLocate}
	symRefresh      = chromeIcon{"arrow.clockwise", iconRefresh}
	symCollapse     = chromeIcon{"rectangle.compress.vertical", iconCollapse}
	symFilter       = chromeIcon{"line.3.horizontal.decrease", iconFilter}
	symTree         = chromeIcon{"list.bullet.indent", iconTree}
	symEyeOff       = chromeIcon{"eye.slash", iconEyeOff}
	symWorktrees    = chromeIcon{"square.stack.3d.up", iconWorktrees}
	symCircle       = chromeIcon{"circle", iconCircle}
	symCheck        = chromeIcon{"checkmark.circle.fill", iconCheck}
	symChevronRight = chromeIcon{"chevron.right", iconChevronRight}
	symChevronDown  = chromeIcon{"chevron.down", iconChevronDown}
	symArrowUp      = chromeIcon{"chevron.up", iconArrowUp}
	symArrowDown    = chromeIcon{"chevron.down", iconArrowDown}
	symAlert        = chromeIcon{"exclamationmark.circle.fill", iconAlert}
	symWarning      = chromeIcon{"exclamationmark.triangle.fill", iconWarning}
	symInfo         = chromeIcon{"info.circle.fill", iconInfo}
	symPalette      = chromeIcon{"paintpalette", iconPalette}
	symCode         = chromeIcon{"chevron.left.forwardslash.chevron.right", iconCode}
	symBook         = chromeIcon{"book", iconBook}
	symBraces       = chromeIcon{"curlybraces", iconBraces}
	symKeyboard     = chromeIcon{"keyboard", iconKeyboard}
	symFolder       = chromeIcon{"folder.fill", iconFolder}
	symLSP          = chromeIcon{"cpu", iconLSP}
	symWrap         = chromeIcon{"arrow.turn.down.left", iconWrap}
	symZoomPane     = chromeIcon{"arrow.up.left.and.arrow.down.right", iconZoomIn}
	symRestorePane  = chromeIcon{"arrow.down.right.and.arrow.up.left", iconZoomOut}
	symEqualize     = chromeIcon{"square.grid.2x2", iconEqualize}
	symDownload     = chromeIcon{"arrow.down.circle.fill", iconRefresh}
	symBrowser      = chromeIcon{"globe", iconBrowser}
	symCopy         = chromeIcon{"doc.on.doc", iconCopy}
	symTag          = chromeIcon{"tag", iconTag}
	symStash        = chromeIcon{"tray.full", iconStash}
	symRemote       = chromeIcon{"cloud", iconRemote}
)

// vibrancyFor maps Perch's material preference to the native window vibrancy.
func vibrancyFor(material settings.Material) mygo.Vibrancy {
	switch material {
	case settings.MaterialSolid:
		return mygo.VibrancyNone
	case settings.MaterialSidebar:
		return mygo.VibrancySidebar
	default:
		return mygo.VibrancyGlass
	}
}

// vibrancyTintFor returns the whisper-light adaptive tint for macOS
// NSGlassEffectView so real desktop translucency breathes cleanly through the
// sidebar and floating stage frame.
func vibrancyTintFor(theme settings.Theme, material settings.Material) string {
	if material != settings.MaterialGlass {
		return ""
	}
	switch theme {
	case settings.ThemeEditorial:
		return "light-dark(rgba(244, 238, 228, 0.16), rgba(27, 24, 21, 0.20))"
	case settings.ThemeNordic:
		return "light-dark(rgba(235, 242, 249, 0.15), rgba(23, 28, 37, 0.22))"
	case settings.ThemeRose:
		return "light-dark(rgba(246, 238, 238, 0.16), rgba(23, 20, 31, 0.22))"
	case settings.ThemeMatcha:
		return "light-dark(rgba(236, 239, 227, 0.16), rgba(20, 25, 22, 0.22))"
	case settings.ThemeNoir:
		return "light-dark(rgba(244, 244, 245, 0.14), rgba(10, 10, 12, 0.24))"
	default:
		return "light-dark(rgba(238, 244, 252, 0.12), rgba(14, 19, 29, 0.22))"
	}
}

// usesVibrancy reports whether the window shows native system translucency
// behind its transparent root and sidebar. Call inside a binding or effect.
func (a *App) usesVibrancy() bool {
	return ui.Current().Vibrancy().Get() && a.settingsSig.Get().Material != settings.MaterialSolid
}

// usesGlassChrome reports whether floating capsules and overlays use the
// Liquid Glass aesthetic. Call inside a binding or effect.
func (a *App) usesGlassChrome() bool {
	return a.settingsSig.Get().Material != settings.MaterialSolid
}

// activeAccent returns the theme's accent while the window is key, and quiets
// it to muted while another window is in front, matching AppKit.
func (a *App) activeAccent() s.Color {
	if !ui.Current().WindowActive().Get() {
		return a.currentPalette().muted
	}
	return a.currentPalette().accent
}

// chromeIconView renders an SF Symbol on macOS with automatic SVG fallback.
func chromeIconView(ico chromeIcon, size float32, color s.Color) ui.Element {
	return sfsymbols.Symbol(ico.symbol).
		Size(size).
		Color(color).
		Weight(sfsymbols.Medium).
		Natural().
		Fallback(ico.svg).
		Label("").
		AccessHidden(true)
}

// chromeIconBound renders an SF Symbol whose tint follows colorFn reactively.
func chromeIconBound(ico chromeIcon, size float32, colorFn func() s.Color) ui.Element {
	wrap := ui.Box().Style(s.Width(size), s.Height(size), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
	wrap.Children(func() {
		ui.DynamicOn(colorFn, func(c s.Color) {
			sfsymbols.Symbol(ico.symbol).
				Size(size).
				Weight(sfsymbols.Medium).
				Color(c).
				Natural().
				Fallback(ico.svg).
				Label("").
				AccessHidden(true)
		})
	})
	return wrap
}

// chromeIconDynamic renders an SF Symbol whose icon and tint follow reactive
// getters.
func chromeIconDynamic(icoFn func() chromeIcon, size float32, colorFn func() s.Color) {
	ui.DynamicOn(func() struct {
		ico chromeIcon
		c   s.Color
	} {
		return struct {
			ico chromeIcon
			c   s.Color
		}{ico: icoFn(), c: colorFn()}
	}, func(v struct {
		ico chromeIcon
		c   s.Color
	}) {
		sfsymbols.Symbol(v.ico.symbol).
			Size(size).
			Weight(sfsymbols.Medium).
			Color(v.c).
			Natural().
			Fallback(v.ico.svg).
			Label("").
			AccessHidden(true)
	})
}

// sidebarPillFill returns the Apple-native recessed translucent tint used for
// segmented tracks, search wells, and cards sitting on native macOS vibrancy.
func (a *App) sidebarPillFill(hovered bool) s.Color {
	lk := a.currentLook()
	if !a.usesGlassChrome() {
		if hovered {
			return lk.palette.hover
		}
		return lk.palette.elevated
	}
	if lk.theme.Dark {
		if hovered {
			return s.RGBA(255, 255, 255, 0.14)
		}
		return s.RGBA(255, 255, 255, 0.09)
	}
	if hovered {
		return s.RGBA(15, 23, 42, 0.11)
	}
	return s.RGBA(15, 23, 42, 0.068)
}

// vibrancyInk returns high-contrast icon and secondary text ink for controls
// sitting directly on native translucent macOS glass over light or dark wallpaper.
func (a *App) vibrancyInk(hovered bool) s.Color {
	lk := a.currentLook()
	if hovered {
		return lk.palette.text
	}
	if lk.theme.Dark {
		return lk.palette.text.Alpha(0.76)
	}
	return lk.palette.text.Alpha(0.74)
}

// activeTabFill returns the elevated luminous pill surface for the chosen tab
// floating on the translucent macOS glass titlebar.
func (a *App) activeTabFill() s.Color {
	lk := a.currentLook()
	if !a.usesGlassChrome() {
		return lk.palette.background
	}
	if lk.theme.Dark {
		return s.RGBA(255, 255, 255, 0.16)
	}
	return s.RGBA(255, 255, 255, 0.78)
}

// hoverBg applies a theme- or state-reactive background on pointer hover.
func hoverBg(colorFn func() s.Color) s.Attr {
	return s.Dynamic(func() s.Attr {
		return s.Hover(s.Background(colorFn()))
	})
}

// focusedBg applies a reactive background while the element has focus.
func focusedBg(colorFn func() s.Color) s.Attr {
	return s.Dynamic(func() s.Attr {
		return s.Focused(s.Background(colorFn()))
	})
}

// focusVisibleBorder applies a reactive 1px focus ring for keyboard focus.
func focusVisibleBorder(colorFn func() s.Color) s.Attr {
	return s.Dynamic(func() s.Attr {
		return s.FocusVisible(s.BorderWidth(1), s.BorderColor(colorFn()))
	})
}

// focusWithinBorder applies a reactive 1px focus ring while focus is inside.
func focusWithinBorder(colorFn func() s.Color) s.Attr {
	return s.Dynamic(func() s.Attr {
		return s.FocusWithin(s.BorderWidth(1), s.BorderColor(colorFn()))
	})
}

// activeTabAttr styles the active document tab pill on the glass bar with a
// crisp specular rim and whisper shadow instead of a heavy dark outline.
func (a *App) activeTabAttr() s.Attr {
	lk := a.currentLook()
	bg := s.Background(a.activeTabFill())
	if !a.usesGlassChrome() {
		return s.Of(bg, s.BorderWidth(1), s.BorderColor(lk.palette.border))
	}
	if lk.theme.Dark {
		return s.Of(bg, s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, 0.12)),
			s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.22)}))
	}
	return s.Of(bg, s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, 0.55)),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(15, 23, 42, 0.08)}))
}

// stagePillFill returns the crisp translucent glass surface used for capsules
// and pill buttons sitting on the opaque elevated editor stage header.
func (a *App) stagePillFill(hovered bool) s.Color {
	lk := a.currentLook()
	if !a.usesGlassChrome() {
		if hovered {
			return lk.palette.hover
		}
		return lk.palette.elevated
	}
	if lk.theme.Dark {
		if hovered {
			return s.RGBA(62, 68, 82, 0.68)
		}
		return s.RGBA(44, 48, 58, 0.52)
	}
	if hovered {
		return s.RGBA(236, 240, 246, 0.92)
	}
	return s.RGBA(243, 245, 249, 0.82)
}

func (a *App) glassOverlayTint() s.Color {
	if a.currentLook().theme.Dark {
		return s.Color{}
	}
	return s.RGBA(250, 251, 253, 0.22)
}

// activePillAttr styles the selected segment inside any 32px glass track so
// it sits as a crisp luminous floating cap inside the recessed track.
func (a *App) activePillAttr() s.Attr {
	lk := a.currentLook()
	if lk.theme.Dark {
		return s.Of(
			s.Background(s.RGBA(255, 255, 255, 0.16)),
			s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, 0.12)),
		)
	}
	if a.usesGlassChrome() {
		return s.Of(
			s.Background(s.RGBA(255, 255, 255, 0.82)),
			s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.10)}),
		)
	}
	return s.Of(
		s.Background(lk.palette.background),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(15, 23, 42, 0.10)}),
	)
}

func (a *App) pillChromeAttr(bg s.Color) s.Attr {
	lk := a.currentLook()
	base := s.Of(s.Background(bg), s.BorderWidth(1), s.BorderColor(lk.palette.chromeBorder))
	if a.usesGlassChrome() {
		if lk.theme.Dark {
			return s.Of(base, s.Shadow(s.BoxShadow{Y: 1, Blur: 4, Color: s.RGBA(0, 0, 0, 0.24)}))
		}
		return s.Of(base, s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(15, 23, 42, 0.06)}))
	}
	return base
}

// glassWellAttr styles a recessed search bar or action well on native macOS
// vibrancy without milky borders or muddy drop shadows.
func (a *App) glassWellAttr(hovered bool) s.Attr {
	lk := a.currentLook()
	bg := s.Background(a.sidebarPillFill(hovered))
	if !a.usesGlassChrome() {
		return s.Of(bg, s.BorderWidth(1), s.BorderColor(lk.palette.border))
	}
	if lk.theme.Dark {
		return s.Of(bg, s.BorderWidth(1), s.BorderColor(s.RGBA(255, 255, 255, 0.08)))
	}
	return s.Of(bg, s.BorderWidth(1), s.BorderColor(s.RGBA(15, 23, 42, 0.06)))
}

// sidebarGlassCapsule wraps a segmented switcher (Files/Search/Git or
// Preview/Split/Edit) in a sleek recessed translucent track over native glass.
func (a *App) sidebarGlassCapsule(content func()) ui.Element {
	row := ui.Row().Style(
		s.Height(chromeControlHeight),
		s.NoShrink(true),
		s.Padding(3),
		s.Gap(2),
		s.Align(s.Center),
		s.Radius(radiusPill),
		s.Dynamic(func() s.Attr {
			base := s.Background(a.sidebarPillFill(false))
			if !a.usesGlassChrome() {
				return s.Of(base, s.BorderWidth(1), s.BorderColor(a.currentPalette().border))
			}
			return base
		}),
	)
	row.Children(content)
	return row
}

// sidebarGlassIconButton builds a clean, borderless 32x32 circular icon button
// directly on native translucent glass chrome (hover reveals a soft glass ring).
func (a *App) sidebarGlassIconButton(ico chromeIcon, label string, onClick func()) ui.Element {
	return a.sidebarGlassIconButtonDecorated(ico, label, nil, onClick)
}

// sidebarGlassIconButtonDecorated builds a clean, borderless 32x32 circular
// icon button on native glass with an optional badge overlay (e.g. unread dot).
func (a *App) sidebarGlassIconButtonDecorated(ico chromeIcon, label string, decoration func(), onClick func()) ui.Element {
	hovered := ui.NewSignal(false)
	button := ui.ButtonBase().Style(
		s.Width(chromeControlHeight),
		s.Height(chromeControlHeight),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(radiusPill),
		s.NoShrink(true),
		ui.Animate(motionMicro),
		s.Dynamic(func() s.Attr {
			if hovered.Get() {
				return s.Background(a.sidebarPillFill(true))
			}
			return s.Attr{}
		}),
	).Role(ui.RoleButton).Label(label).OnHover(hovered.Set).OnClick(onClick)
	a.sidebarTooltip(button, label)
	button.Children(func() {
		chromeIconBound(ico, sidebarTabIconSize, func() s.Color { return a.vibrancyInk(hovered.Get()) })
		if decoration != nil {
			decoration()
		}
	})
	return button
}

// glassCapsule wraps a cluster of toolbar controls inside an elevated opaque
// editor island (such as the Git diff header) at the unified 32px height.
func (a *App) glassCapsule(content func()) ui.Element {
	row := ui.Row().Style(
		s.Height(chromeControlHeight),
		s.NoShrink(true),
		s.Padding(2),
		s.Gap(2),
		s.Align(s.Center),
		s.Radius(radiusPill),
		s.Dynamic(func() s.Attr { return a.pillChromeAttr(a.stagePillFill(false)) }),
	)
	row.Children(content)
	return row
}

// glassOverlayAttr styles a floating panel (Quick Open, Outline, References,
// Settings, Toasts, Welcome card) with a luminous translucent frosted surface
// that composes cleanly over both the native macOS NSGlassEffectView shell and
// the elevated editor stage without dark-alpha seam artifacts.
func (a *App) glassOverlayAttr(radius float32) s.Attr {
	lk := a.currentLook()
	if a.usesGlassChrome() {
		bg := s.RGBA(252, 253, 255, 0.96)
		shadow := s.RGBA(15, 23, 42, 0.16)
		if lk.theme.Dark {
			bg = s.RGBA(26, 29, 36, 0.96)
			shadow = s.RGBA(0, 0, 0, 0.44)
		}
		return s.Of(
			s.Background(bg),
			s.Radius(radius),
			s.BorderWidth(1),
			s.BorderColor(lk.palette.chromeBorder),
			s.Shadow(s.BoxShadow{Y: 18, Blur: 48, Color: shadow}),
		)
	}
	return s.Of(
		s.Background(lk.palette.background),
		s.Radius(radius),
		s.BorderWidth(1),
		s.BorderColor(lk.palette.border),
		s.Shadow(s.BoxShadow{Y: 16, Blur: 44, Color: s.RGBA(0, 0, 0, 0.24)}),
	)
}

// glassTintButton builds an interactive accent-tinted Liquid Glass primary CTA
// (falling back to a crisp solid accent button in MaterialSolid).
func (a *App) glassTintButton(label any, onClick func()) ui.Element {
	hovered := ui.NewSignal(false)
	button := ui.ButtonBase().Style(
		s.Height(chromeControlHeight),
		s.Padding(0, 14),
		s.Radius(radiusPill),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Dynamic(func() s.Attr {
			accent := a.activeAccent()
			if a.usesGlassChrome() {
				return s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: accent.Alpha(0.30)})
			}
			if hovered.Get() {
				return s.Background(accent.Alpha(0.88))
			}
			return s.Background(accent)
		}),
	).Role(ui.RoleButton).MaterialFunc(func() ui.Material {
		if a.usesGlassChrome() {
			return glass.Glass{Style: glass.Regular, Tint: a.activeAccent(), Interactive: true}
		}
		return nil
	}).OnHover(hovered.Set).OnClick(onClick)
	switch v := label.(type) {
	case string:
		button.Label(v)
		button.Children(func() {
			ui.Text(v).Style(s.FontSize(smallFontSize), s.FontWeight(600), s.TextColor(func() s.Color { return a.currentPalette().accentText }))
		})
	case func() string:
		button.Label(v)
		button.Children(func() {
			ui.Text(v).Style(s.FontSize(smallFontSize), s.FontWeight(600), s.TextColor(func() s.Color { return a.currentPalette().accentText }))
		})
	}
	return button
}

// floatingHUDAttr styles the compact frosted Micro-HUD status pill floating
// over the bottom-right corner of the active reading/editing sheet.
func (a *App) floatingHUDAttr() s.Attr {
	lk := a.currentLook()
	if a.usesGlassChrome() {
		shadow := s.RGBA(15, 23, 42, 0.14)
		if lk.theme.Dark {
			shadow = s.RGBA(0, 0, 0, 0.42)
		}
		return s.Of(
			s.Background(s.Transparent),
			s.Radius(radiusPill),
			s.BorderWidth(1),
			s.BorderColor(lk.palette.chromeBorder),
			s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Color: shadow}),
		)
	}
	return s.Of(
		s.Background(lk.palette.elevated),
		s.Radius(radiusPill),
		s.BorderWidth(1),
		s.BorderColor(lk.palette.border),
		s.Shadow(s.BoxShadow{Y: 4, Blur: 14, Color: s.RGBA(0, 0, 0, 0.16)}),
	)
}

// floatingHUDMaterial provides native Liquid Glass backing for the Micro-HUD
// pill when glass chrome is enabled.
func (a *App) floatingHUDMaterial() ui.Material {
	if !a.usesGlassChrome() {
		return nil
	}
	return glass.Glass{Style: glass.Regular, Tint: a.glassOverlayTint(), Clarity: 0.35}
}

// glassActionButton builds a compact pill action button for diff & modal headers.
func (a *App) glassActionButton(label string, onClick func()) ui.Element {
	hovered := ui.NewSignal(false)
	button := ui.ButtonBase().Style(
		s.Height(chromeControlHeight),
		s.Padding(0, 12),
		s.Radius(radiusPill),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		ui.Animate(motionMicro),
		s.Dynamic(func() s.Attr { return a.pillChromeAttr(a.stagePillFill(hovered.Get())) }),
	).Role(ui.RoleButton).Label(label).OnHover(hovered.Set).OnClick(onClick)
	button.Children(func() {
		ui.Text(label).Style(s.FontSize(smallFontSize), s.FontWeight(500), s.TextColor(func() s.Color { return a.currentPalette().text }))
	})
	return button
}

// sidebarGlassActionButton builds a sleek recessed glass action pill
// sitting directly on the native translucent macOS sidebar.
func (a *App) sidebarGlassActionButton(label string, onClick func()) ui.Element {
	hovered := ui.NewSignal(false)
	button := ui.ButtonBase().Style(
		s.Height(chromeControlHeight),
		s.Padding(0, 12),
		s.Radius(radiusPill),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		ui.Animate(motionMicro),
		s.Dynamic(func() s.Attr { return a.glassWellAttr(hovered.Get()) }),
	).Role(ui.RoleButton).Label(label).OnHover(hovered.Set).OnClick(onClick)
	button.Children(func() {
		ui.Text(label).Style(s.FontSize(smallFontSize), s.FontWeight(500), s.TextColor(func() s.Color { return a.currentPalette().text }))
	})
	return button
}

// scrollEdgeTop lays a macOS 26/27 soft scroll edge across the top of a scroll
// viewport so scrolling content gently fades into its background.
func (a *App) scrollEdgeTop(height float32) {
	ui.Show(func() bool { return a.usesGlassChrome() }, func() {
		ui.Box().Key("scroll-edge-top").Style(
			s.Position(s.Absolute),
			s.Top(0), s.Left(0), s.Right(0),
			s.Height(height),
		).PassThrough(true).IgnoreInput(true).AccessHidden(true).
			MaterialFunc(func() ui.Material {
				return glass.ScrollEdge{Background: a.currentPalette().background}
			})
	})
}

// attachEditorOverlays styles the editor's built-in find bar, go-to-line bar,
// hover card, and completion list with Perch's Liquid Glass aesthetic while
// preserving all native keyboard handling and accessibility.
func (a *App) attachEditorOverlays(state *editor.State) {
	if state == nil {
		return
	}
	state.RenderFindBar = func(bar ui.Element, f *editor.FindBar) {
		editor.DefaultFindBar(bar, f)
		a.styleEditorOverlay(bar, radiusCard)
	}
	state.RenderGoToLine = func(bar ui.Element, g *editor.GoToLineBar) {
		editor.DefaultGoToLine(bar, g)
		a.styleEditorOverlay(bar, radiusCard)
	}
	state.RenderHover = func(panel ui.Element, h *editor.HoverCard) {
		editor.DefaultHover(panel, h)
		a.styleEditorOverlay(panel, radiusCard)
	}
	state.RenderCompletions = func(panel ui.Element, m *editor.CompletionMenu) {
		editor.DefaultCompletions(panel, m)
		a.styleEditorOverlay(panel, radiusCard)
	}
}

func (a *App) styleEditorOverlay(panel ui.Element, radius float32) {
	panel.Style(s.Dynamic(func() s.Attr {
		if !a.usesGlassChrome() {
			return s.Attr{}
		}
		return s.Of(
			s.Radius(radius),
			s.Background(s.Transparent),
			s.BorderWidth(1),
			s.BorderColor(a.currentPalette().chromeBorder),
		)
	})).MaterialFunc(func() ui.Material {
		if !a.usesGlassChrome() {
			return nil
		}
		return glass.Glass{Style: glass.Regular, Tint: a.glassOverlayTint(), Clarity: 0.45}
	})
}
