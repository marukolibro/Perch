package app

import (
	"os"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/locales"
)

// keycapView shows a shortcut as a key cap.
func (a *App) keycapView(label string) {
	if label == "" {
		return
	}
	a.keycapDynamic(func() string { return label })
}

func (a *App) keycapDynamic(labelFn func() string) {
	ui.Show(func() bool { return labelFn() != "" }, func() {
		ui.Box().Style(
			s.NoShrink(true),
			s.Padding(1, 5, 2, 5),
			s.Radius(5),
			s.Background(func() s.Color { return a.currentPalette().background }),
			s.BorderWidth(1, 1, 2, 1),
			s.BorderColor(func() s.Color { return a.currentPalette().border }),
		).Children(func() {
			ui.Text(labelFn).Style(
				s.Font("monospace"),
				s.FontSize(smallFontSize-2),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
		})
	})
}

const welcomeCardWidth float32 = 468

// welcomeView floats a Liquid Glass hero card over the native macOS glass window
// and invites opening a folder via button, recent list, or drag-and-drop.
func (a *App) welcomeView() {
	dragging := ui.NewSignal(false)
	page := ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Dynamic(func() s.Attr {
			if a.usesVibrancy() {
				return s.Attr{}
			}
			return s.Background(a.currentPalette().sidebar)
		}),
	).OnFileDragOver(dragging.Set).OnFileDrop(func(dropped []string) {
		if len(dropped) > 0 {
			a.openDroppedFolder(dropped[0])
		}
	})
	page.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(sidebarHeaderHeight), s.NoShrink(true), s.Padding(0, 14), s.Align(s.Center)).DragWindow().Children(func() {
			ui.Spacer()
			a.sidebarGlassIconButton(symSettings, locales.SettingsTitle(), a.showSettings)
		})
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(0, 24, headerHeight/2, 24)).Children(func() {
			card := ui.Column().Style(
				s.Width(welcomeCardWidth),
				s.MaxWidth(s.Percent(94)),
				s.Padding(28, 28, 22, 28),
				s.Gap(10),
				s.Align(s.Center),
				s.Dynamic(func() s.Attr { return a.glassOverlayAttr(radiusDialog) }),
			)
			card.Children(func() {
				badge := ui.Box().Style(s.Width(58), s.Height(58), s.Align(s.Center), s.Justify(s.Center), s.Radius(14), s.Shadow(s.BoxShadow{X: 0, Y: 6, Blur: 18, Spread: 0, Color: s.RGBA(15, 23, 42, 0.22)}))
				badge.Children(func() {
					appIconView(58)
				})
				ui.Text("Perch").Style(s.FontSize(24), s.FontWeight(600), s.LetterSpacing(-0.3), s.Padding(4, 0, 0, 0))
				ui.Text(locales.AppTagline()).Style(s.TextColor(func() s.Color { return a.currentPalette().muted }), s.TextAlign(s.Center))
				ui.Box().Style(s.Height(6))
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					a.glassTintButton(locales.OpenFolder(), a.chooseFolder)
					a.keycapDynamic(func() string { return openFolderKeys.binding(a.settingsSig.Get()).label() })
				})
				a.recentProjectsView()
				a.dropHintView(dragging)
			})
		})
	})
}

// dropHintView says a folder can be dropped on the window, and lights up while
// files are dragged over it.
func (a *App) dropHintView(dragging *ui.Signal[bool]) {
	hint := ui.Box().Style(
		s.Width(s.Fill),
		s.Padding(9),
		s.Margin(6, 0, 0, 0),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(radiusControl),
		s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			colors := a.currentPalette()
			if dragging.Get() {
				return s.Of(s.BorderColor(colors.accent), s.Background(colors.accent.Alpha(0.1)))
			}
			return s.BorderColor(colors.chromeBorder)
		}),
	)
	hint.Children(func() {
		ui.Text(locales.DropFolderHint()).Style(
			s.FontSize(smallFontSize-1),
			s.TextColor(func() s.Color {
				colors := a.currentPalette()
				if dragging.Get() {
					return colors.accent
				}
				return colors.muted
			}),
		)
	})
}

// openDroppedFolder opens a folder dropped on the welcome screen, and says so
// when what was dropped is not a folder.
func (a *App) openDroppedFolder(path string) {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		a.setNotice(toast{title: locales.FolderOpenFailed(), detail: err.Error()})
	case !info.IsDir():
		a.setNotice(toast{title: locales.DropFolderNotFile()})
	case a.desktop != nil:
		a.desktop.openFolder(a, path)
	}
}

// noFileHint is a shortcut the empty editor teaches.
type noFileHint struct {
	label string
	keys  shortcutAction
}

// noFileView fills the editor while no file is open with the shortcuts that
// find one, which are otherwise only in the menus.
func (a *App) noFileView() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
		ui.Icon(iconPerch).Style(s.FontSize(32), s.TextColor(func() s.Color { return a.currentPalette().border }))
		ui.Text(locales.ChooseFileToRead()).Style(s.TextColor(func() s.Color { return a.currentPalette().muted }))
		ui.Box().Style(s.Height(4))
		ui.Dynamic(func() {
			cfg := a.settingsSig.Get()
			hints := []noFileHint{
				{locales.HintOpenFile(), goToFileKeys},
				{locales.HintSearchProject(), findInFilesKeys},
				{locales.HintProjectSymbols(), goToProjectSymbolKeys},
				{locales.HintShowChanges(), showChangesKeys},
				{locales.HintFindReferences(), findReferencesKeys},
			}
			hints = slices.DeleteFunc(hints, func(hint noFileHint) bool { return hint.keys.binding(cfg).key == "" })
			ui.Row().Style(s.Gap(14)).Children(func() {
				ui.Column().Style(s.Gap(7), s.Align(s.End)).Children(func() {
					for _, hint := range hints {
						ui.Box().Style(s.Height(noFileHintHeight), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(hint.label).Style(s.FontSize(smallFontSize-1), s.TextColor(func() s.Color { return a.currentPalette().muted }))
						})
					}
				})
				ui.Column().Style(s.Gap(7), s.Align(s.Start)).Children(func() {
					for _, hint := range hints {
						ui.Box().Style(s.Height(noFileHintHeight), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							a.keycapView(hint.keys.binding(cfg).label())
						})
					}
				})
			})
		})
	})
}

// noFileHintHeight lines up a hint's words with its key cap.
const noFileHintHeight float32 = 18
