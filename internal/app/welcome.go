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
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					a.glassTintButton(locales.OpenFolder(), a.chooseFolder)
					a.glassActionButton(locales.NewScratchpadButton(), a.newUntitledDocument)
					a.keycapDynamic(func() string { return newUntitledKeys.binding(a.settingsSig.Get()).label() })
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
		ui.Animate(motionMicro),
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

// noFileHint is an interactive shortcut row on the empty canvas.
type noFileHint struct {
	label string
	icon  chromeIcon
	keys  shortcutAction
	run   func()
}

// noFileView fills the editor while no file is open with clickable glass action
// rows and their shortcut keycaps.
func (a *App) noFileView() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
		ui.Icon(iconPerch).Style(s.FontSize(34), s.TextColor(func() s.Color { return a.currentPalette().border }))
		ui.Text(locales.ChooseFileToRead()).Style(s.FontSize(14), s.FontWeight(500), s.TextColor(func() s.Color { return a.currentPalette().muted }))
		ui.Box().Style(s.Height(4))
		ui.Dynamic(func() {
			cfg := a.settingsSig.Get()
			hints := []noFileHint{
				{locales.HintNewScratchpad(), symFilePlus, newUntitledKeys, a.newUntitledDocument},
				{locales.HintCommandPalette(), symSearch, commandPaletteKeys, a.showCommandPalette},
				{locales.HintOpenFile(), symFiles, goToFileKeys, a.showQuickOpen},
				{locales.HintSearchProject(), symSearch, findInFilesKeys, a.showFindInFiles},
				{locales.HintProjectSymbols(), symOutline, goToProjectSymbolKeys, a.showProjectSymbols},
				{locales.HintShowChanges(), symGit, showChangesKeys, a.showChanges},
			}
			hints = slices.DeleteFunc(hints, func(hint noFileHint) bool { return hint.keys.binding(cfg).key == "" })
			ui.Column().Style(s.Width(288), s.Gap(4)).Children(func() {
				for _, hint := range hints {
					h := hint
					btn := ui.ButtonBase().Key(h.label).Role(ui.RoleButton).Label(h.label).Style(
						s.Width(s.Fill),
						s.Height(noFileHintHeight),
						s.Padding(0, 12),
						s.Gap(10),
						s.Radius(radiusControl),
						s.Align(s.Center),
						ui.Animate(motionMicro),
						hoverBg(func() s.Color { return a.currentPalette().glassHover }),
					).OnClick(h.run)
					btn.Children(func() {
						chromeIconBound(h.icon, 13, func() s.Color { return a.currentPalette().muted })
						ui.Text(h.label).Style(
							s.FontSize(smallFontSize+0.5),
							s.TextColor(func() s.Color { return a.currentPalette().text.Alpha(0.86) }),
							s.Grow(1),
							s.MaxLines(1),
						)
						a.keycapView(h.keys.binding(cfg).label())
					})
				}
			})
		})
	})
}

// noFileHintHeight sets the comfortable row height of empty-canvas actions.
const noFileHintHeight float32 = 34
