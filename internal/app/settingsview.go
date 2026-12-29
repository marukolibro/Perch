package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/internal/settings"
	"github.com/marukolibro/Perch/locales"
)

const (
	settingsMaxWidth   float32 = 840
	settingsMaxHeight  float32 = 576
	settingsWidthPart  float32 = 92
	settingsHeightPart float32 = 90
	settingsRailWidth  float32 = 204
	settingsRowHeight  float32 = 54
	settingsNavHeight  float32 = 34
	settingsPagePad    float32 = 24
	themeTileWidth     float32 = 176
	themeTileHeight    float32 = 104

	languageSystem  = ""
	languageEnglish = "en"
	languageChinese = "zh-Hans"
)

// settingsPage is a page of the settings.
type settingsPage uint8

// The pages of the settings, in the order of their list.
const (
	settingsAppearance settingsPage = iota
	settingsEditor
	settingsLanguages
	settingsShortcuts
	settingsUpdates
)

// settingsNavItem is a page in the list beside the settings.
type settingsNavItem struct {
	page        settingsPage
	icon        chromeIcon
	label       string
	description string
}

// settingLine is one row of a group of settings.
type settingLine struct {
	label  string
	detail string
	// control is the row's control, nil for a row that only says something.
	control func()
}

func settingsNavItems() []settingsNavItem {
	return []settingsNavItem{
		{settingsAppearance, symPalette, locales.SectionAppearance(), locales.SettingsAppearanceDesc()},
		{settingsEditor, symCode, locales.SectionEditorReading(), locales.SettingsEditorDesc()},
		{settingsLanguages, symBraces, locales.SettingLanguageServers(), locales.SettingsLanguagesDesc()},
		{settingsShortcuts, symKeyboard, locales.SectionShortcuts(), locales.SettingsShortcutsDesc()},
		{settingsUpdates, symDownload, locales.SectionUpdates(), locales.SettingsUpdatesDesc()},
	}
}

// showSettings opens the settings over the window, on their first page.
func (a *App) showSettings() {
	a.showSettingsPage(settingsAppearance)
}

// showSettingsPage opens the settings directly on page.
func (a *App) showSettingsPage(page settingsPage) {
	a.languages.reset()
	a.shortcutEdit.clear()
	a.setCLIStatus("", false)
	if page == settingsUpdates {
		bumpSignal(a.updaterRevSig)
	}
	a.setSettingsOpen(true)
	a.chooseSettingsPage(page)
}

// chooseSettingsPage shows a page, finding out what it lists the first time.
func (a *App) chooseSettingsPage(page settingsPage) {
	a.shortcutEdit.clear()
	a.setSettingsPage(page)
	if page == settingsLanguages && !a.languages.open {
		a.showLanguages()
	}
	if page == settingsUpdates && !a.cliChecked {
		a.setCLIStatus(cliInstalledPath(), true)
	}
}

// updateSettings applies new settings to every window.
func (a *App) updateSettings(next settings.Settings) {
	if a.desktop != nil {
		a.desktop.settingsChanged(next)
	} else {
		a.setWindowSettings(next)
	}
}

// toggleSidebar hides or shows the sidebar in this window.
func (a *App) toggleSidebar() {
	if a.root == "" {
		return
	}
	wasShowing := a.showsChangesPanel()
	a.setSidebarHidden(!a.sidebarHidden)
	a.followGitPageVisibility(wasShowing)
}

// changeFontSize steps the code font size within its limits and saves it.
func (a *App) changeFontSize(delta int) {
	next := a.settings
	next.FontSize = max(settings.MinFontSize, min(settings.MaxFontSize, next.FontSize+delta))
	if next.FontSize != a.settings.FontSize {
		a.updateSettings(next)
	}
}

// resetFontSize returns the code font size to its default and saves it.
func (a *App) resetFontSize() {
	if a.settings.FontSize == settings.DefaultFontSize {
		return
	}
	next := a.settings
	next.FontSize = settings.DefaultFontSize
	a.updateSettings(next)
}

func (a *App) setWindowSettings(next settings.Settings) {
	if !maps.Equal(a.settings.Shortcuts, next.Shortcuts) {
		a.editorBindings = editorShortcutBindings(next)
		a.shortcutRevSig.Set(a.shortcutRevSig.Peek() + 1)
	}
	a.settings = next
	a.settingsSig.Set(next)
}

// toggleDiffLayout switches the diff viewer between unified and side-by-side
// and persists the choice.
func (a *App) toggleDiffLayout() {
	next := a.settings
	if next.DiffLayout == settings.DiffSplit {
		next.DiffLayout = settings.DiffUnified
	} else {
		next.DiffLayout = settings.DiffSplit
	}
	a.updateSettings(next)
}

// diffLayoutButtonView builds the compact toolbar button that toggles between
// unified and side-by-side diff layouts.
func (a *App) diffLayoutButtonView() {
	splitFn := func() bool {
		return a.settingsSig.Get().DiffLayout == settings.DiffSplit
	}
	a.pathBarButton(symSplitRight, locales.SwitchToSplitDiff(), splitFn, func() {
		a.toggleDiffLayout()
	})
}

// codeFont returns the font of code in the current settings.
func (a *App) codeFont() editor.Font {
	return editor.Font{Size: float32(a.settings.FontSize)}
}

// applyEditorSettings gives an editor the current settings.
func (a *App) applyEditorSettings(state *editor.State) {
	state.Bindings = a.editorBindings
	state.Font = a.codeFont()
	state.TabSize = a.settings.TabSize
	state.SoftWrap = a.settings.WordWrap
}

// applyDiffSettings gives a change's diff the current settings.
func (a *App) applyDiffSettings(diff *editor.DiffState) {
	diff.Bindings = a.editorBindings
	diff.Font = a.codeFont()
	diff.TabSize = a.settings.TabSize
	diff.Wrap = a.settings.WordWrap
	diff.Layout = editor.DiffUnified
	if a.settings.DiffLayout == settings.DiffSplit {
		diff.Layout = editor.DiffSplit
	}
}

// settingsShellBackground returns the calm, uniform outer frame surface of the
// Settings sheet so background editor/sidebar seams never bleed through the
// navigation rail.
func (a *App) settingsShellBackground() s.Color {
	colors := a.currentPalette()
	if a.currentLook().theme.Dark {
		return colors.sidebar
	}
	if a.settingsSig.Get().Theme == settings.ThemePerch {
		return s.Hex("#e9eff7")
	}
	return colors.sidebar
}

// settingsStageBackground returns the lifted inner canvas of the floating
// Settings island so both the rail and the elevated preference cards read with
// three clean tonal steps.
func (a *App) settingsStageBackground() s.Color {
	colors := a.currentPalette()
	if a.currentLook().theme.Dark {
		return colors.background
	}
	if a.settingsSig.Get().Theme == settings.ThemePerch {
		return s.Hex("#f5f8fc")
	}
	return colors.elevated
}

// settingsCardBackground returns the elevated surface of preference cards
// floating on top of the Settings stage canvas.
func (a *App) settingsCardBackground() s.Color {
	colors := a.currentPalette()
	if a.currentLook().theme.Dark {
		return colors.elevated
	}
	return colors.background
}

// settingsRecessedBackground returns a quiet recessed fill inside cards (for
// example release notes wells or live typography previews).
func (a *App) settingsRecessedBackground() s.Color {
	colors := a.currentPalette()
	if a.currentLook().theme.Dark {
		return colors.background
	}
	return colors.elevated
}

func (a *App) settingsView() {
	ui.Watch(a.settingsOpenSig.Get, func(open bool, _ bool) {
		a.settingsOpen = open
	})
	ui.DialogBase(a.settingsOpenSig, func(backdrop ui.Element, panel ui.Element) {
		backdrop.Style(
			s.Background(func() s.Color {
				if a.currentLook().theme.Dark {
					return s.RGBA(0, 0, 0, 0.50)
				}
				return s.RGBA(14, 24, 44, 0.28)
			}),
		)
		panel.Label(locales.SettingsTitle()).Style(
			s.Width(s.Percent(settingsWidthPart)),
			s.MaxWidth(settingsMaxWidth),
			s.Height(s.Percent(settingsHeightPart)),
			s.MaxHeight(settingsMaxHeight),
			s.Radius(radiusDialog),
			s.Overflow(s.Clip),
			s.Background(a.settingsShellBackground),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color {
				if a.currentLook().theme.Dark {
					return s.RGBA(208, 226, 255, 0.13)
				}
				return a.currentPalette().chromeBorder
			}),
			s.Shadow(func() s.BoxShadow {
				if a.currentLook().theme.Dark {
					return s.BoxShadow{X: 0, Y: 26, Blur: 68, Spread: 0, Color: s.RGBA(0, 0, 0, 0.58)}
				}
				return s.BoxShadow{X: 0, Y: 22, Blur: 60, Spread: 0, Color: s.RGBA(14, 24, 44, 0.22)}
			}),
		)
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.settingsRailView()
			a.settingsPageView()
		})
	})
}

// settingsRailView lists the pages of Settings on a clean uniform rail with a
// single vertical optical axis from title through icons to the Perch footer.
func (a *App) settingsRailView() {
	ui.Column().Style(s.Width(settingsRailWidth), s.NoShrink(true), s.Height(s.Fill), s.Gap(2), s.Padding(18, 12, 14, 14)).Children(func() {
		ui.Text(locales.SettingsTitle()).Style(
			s.FontSize(13),
			s.FontWeight(600),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.Padding(2, 10, 12, 10),
		)
		for _, item := range settingsNavItems() {
			a.settingsNavRow(item)
		}
		ui.Spacer()
		a.settingsRailFooter()
	})
}

func (a *App) settingsNavRow(item settingsNavItem) {
	chosenFn := func() bool { return a.settingsPageSig.Get() == item.page }
	ui.Row().Key(item.label).Label(item.label).Style(
		s.Width(s.Fill),
		s.Height(settingsNavHeight),
		s.Gap(10),
		s.Padding(0, 10),
		s.Align(s.Center),
		s.Radius(9),
		s.Dynamic(func() s.Attr {
			if !chosenFn() {
				return s.Of()
			}
			if a.currentLook().theme.Dark {
				return s.Of(
					s.Background(s.RGBA(255, 255, 255, 0.10)),
					s.BorderWidth(1),
					s.BorderColor(s.RGBA(208, 226, 255, 0.12)),
				)
			}
			colors := a.currentPalette()
			return s.Of(
				s.Background(colors.background),
				s.BorderWidth(1),
				s.BorderColor(colors.border.Alpha(0.75)),
				s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: s.RGBA(14, 24, 44, 0.06)}),
			)
		}),
		hoverBg(func() s.Color {
			if chosenFn() {
				if a.currentLook().theme.Dark {
					return s.RGBA(255, 255, 255, 0.10)
				}
				return a.currentPalette().background
			}
			return a.sidebarPillFill(true)
		}),
	).OnClick(func() {
		a.chooseSettingsPage(item.page)
	}).Children(func() {
		ui.Box().Style(s.Width(18), s.Height(18), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			chromeIconBound(item.icon, 14.5, func() s.Color {
				if chosenFn() {
					return a.activeAccent()
				}
				return a.currentPalette().muted
			})
		})
		ui.Text(item.label).Style(
			s.FontSize(13),
			s.FontWeight(func() s.Weight {
				if chosenFn() {
					return 600
				}
				return 500
			}),
			s.TextColor(func() s.Color {
				colors := a.currentPalette()
				if chosenFn() {
					return colors.text
				}
				return colors.text.Alpha(0.82)
			}),
			s.MaxLines(1),
		)

		if item.page == settingsUpdates {
			a.settingsUpdatesNavBadge()
		}
	})
}

func (a *App) settingsUpdatesNavBadge() {
	if a.updater == nil {
		return
	}
	ui.Show(func() bool {
		a.updater.initSignals()
		a.updater.revSig.Get()
		switch a.updater.snapshot().phase {
		case updaterReady, updaterAvailable, updaterDownloading, updaterInstalling:
			return true
		default:
			return false
		}
	}, func() {
		ui.Spacer()
		ui.Box().Style(
			s.Width(7),
			s.Height(7),
			s.Radius(3.5),
			s.NoShrink(true),
			s.Background(func() s.Color {
				a.updater.initSignals()
				a.updater.revSig.Get()
				if a.updater.snapshot().phase == updaterReady {
					if emerald := a.currentPalette().added; emerald.A != 0 {
						return emerald
					}
					return s.Hex("#129b58")
				}
				return a.activeAccent()
			}),
		)
	})
}

func (a *App) settingsRailFooter() {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(12, 10, 2, 10),
		s.Gap(0),
		s.BorderColor(func() s.Color { return a.currentPalette().border.Alpha(0.70) }),
		s.BorderWidth(1, 0, 0, 0),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(9), s.Align(s.Center)).Children(func() {
			appIconView(20)
			ui.Text("Perch").Style(
				s.FontSize(12.5),
				s.FontWeight(600),
				s.TextColor(func() s.Color { return a.currentPalette().text }),
			)
			ui.Spacer()
			ui.Text(a.appVersionShort()).Style(
				s.Font("monospace"),
				s.FontSize(11),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
		})
	})
}

// settingsPageView floats the active preference stage as a rounded inner
// island inside the Liquid Glass Settings sheet, echoing Perch's main stage.
func (a *App) settingsPageView() {
	ui.Box().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Padding(8, 8, 8, 0)).Children(func() {
		island := ui.Column().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Radius(radiusCard),
			s.Background(a.settingsStageBackground),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color { return a.currentPalette().chromeBorder }),
			s.Overflow(s.Clip),
			s.Dynamic(func() s.Attr {
				if a.usesGlassChrome() && !a.currentLook().theme.Dark {
					return s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 12, Spread: 0, Color: s.RGBA(15, 23, 42, 0.06)})
				}
				return s.Of()
			}),
		)
		island.Children(func() {
			ui.DynamicOn(a.settingsPageSig.Get, func(page settingsPage) {
				item := settingsNavItems()[page]
				a.settingsPageHeader(item)
				ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
					ui.ScrollView().Key(item.label).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(14, settingsPagePad, settingsPagePad, settingsPagePad)).Children(func() {
							a.settingsPageContent(page)
						})
					})
					a.scrollEdgeTop(14)
				})
			})
		})
	})
}

func (a *App) settingsPageHeader(item settingsNavItem) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(66),
		s.NoShrink(true),
		s.Padding(0, 18, 0, settingsPagePad),
		s.Align(s.Center),
		s.BorderColor(func() s.Color { return a.currentPalette().border.Alpha(0.75) }),
		s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(item.label).Style(s.FontSize(17), s.FontWeight(600), s.LetterSpacing(-0.2))
			if item.description != "" {
				ui.Text(item.description).Style(
					s.FontSize(smallFontSize-0.5),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.MaxLines(1),
				)
			}
		})
		ui.ButtonBase().Role(ui.RoleButton).Label(locales.CloseSettings()).
			Style(
				s.Width(28),
				s.Height(28),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Radius(radiusPill),
				s.NoShrink(true),
				s.Background(func() s.Color { return a.sidebarPillFill(false) }),
				s.BorderWidth(1),
				s.BorderColor(func() s.Color { return a.currentPalette().border.Alpha(0.75) }),
				s.Dynamic(func() s.Attr {
					return s.Hover(
						s.Background(a.sidebarPillFill(true)),
						s.BorderColor(a.currentPalette().border),
					)
				}),
			).
			OnClick(func() {
				a.setSettingsOpen(false)
			}).
			Children(func() {
				chromeIconBound(symClose, 11, func() s.Color { return a.currentPalette().muted })
			})
	})
}

func (a *App) settingsPageContent(page settingsPage) {
	switch page {
	case settingsEditor:
		a.editorPreviewCard()
		a.settingsGroup(locales.SectionEditor(),
			settingLine{label: locales.SettingFontSize(), detail: locales.SettingFontSizeDetail(), control: func() { a.fontSizeControl() }},
			settingLine{label: locales.SettingTabSize(), detail: locales.SettingTabSizeDetail(), control: func() { a.tabSizeControl() }},
			settingLine{label: locales.SettingWrap(), detail: locales.SettingWrapDetail(), control: func() { a.wordWrapControl() }},
		)
		a.settingsGroup(locales.SectionReading(),
			settingLine{label: locales.SettingMarkdown(), detail: locales.SettingMarkdownDetail(), control: func() { a.markdownViewControl() }},
			settingLine{label: locales.SettingDiff(), detail: locales.SettingDiffDetail(), control: func() { a.diffLayoutControl() }},
		)
	case settingsShortcuts:
		a.shortcutSettingsView()
	case settingsLanguages:
		a.languagesContent()
	case settingsUpdates:
		a.updatesSettingsView()
	default:
		a.themeGroup()
		a.settingsGroup("",
			settingLine{label: locales.SettingMaterial(), detail: locales.SettingMaterialDetail(), control: func() { a.materialControl() }},
			settingLine{label: locales.SettingColorMode(), control: func() { a.appearanceControl() }},
			settingLine{label: locales.SettingLanguage(), control: func() { a.languageControl() }},
		)
	}
}

// settingsTitle names a group of settings.
func (a *App) settingsTitle(title string) {
	if title != "" {
		ui.Text(title).Style(
			s.FontSize(smallFontSize),
			s.FontWeight(600),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.Padding(0, 4),
		)
	}
}

// settingsGroup shows rows of settings on one elevated card, under an optional
// group title.
func (a *App) settingsGroup(title string, lines ...settingLine) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		a.settingsTitle(title)
		a.settingsCard(func() {
			for index, line := range lines {
				ui.Column().Key(line.label).Style(s.Width(s.Fill)).Children(func() {
					if index > 0 {
						a.settingsInsetDivider()
					}
					a.settingLineView(line)
				})
			}
		})
	})
}

// settingsCardElement constructs an elevated rounded preference card floating
// above the tinted Settings stage canvas.
func (a *App) settingsCardElement() ui.Element {
	return ui.Column().Style(
		s.Width(s.Fill),
		s.Radius(14),
		s.Background(a.settingsCardBackground),
		s.Overflow(s.Clip),
		s.Dynamic(func() s.Attr {
			if a.currentLook().theme.Dark {
				return s.Of(
					s.BorderWidth(1),
					s.BorderColor(s.RGBA(255, 255, 255, 0.08)),
					s.Shadow(s.BoxShadow{X: 0, Y: 2, Blur: 8, Spread: 0, Color: s.RGBA(0, 0, 0, 0.20)}),
				)
			}
			return s.Of(
				s.BorderWidth(1),
				s.BorderColor(a.currentPalette().border.Alpha(0.85)),
				s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 3, Spread: 0, Color: s.RGBA(15, 23, 42, 0.045)}),
			)
		}),
	)
}

// settingsCard is the rounded elevated surface that groups preference rows.
func (a *App) settingsCard(rows func()) {
	a.settingsCardElement().Children(rows)
}

func (a *App) settingsInsetDivider() {
	ui.Box().Style(s.Width(s.Fill), s.Padding(0, 16)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(func() s.Color { return a.currentPalette().border.Alpha(0.75) }))
	})
}

func (a *App) settingLineView(line settingLine) {
	minH, padV := float32(46), float32(8)
	if line.detail != "" {
		minH, padV = settingsRowHeight+2, 11
	}
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(minH), s.Gap(16), s.Padding(padV, 16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(line.label).Style(s.FontSize(13.5), s.FontWeight(500), s.MaxLines(1))
			if line.detail != "" {
				ui.Text(line.detail).Style(
					s.FontSize(smallFontSize-0.5),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
				)
			}
		})
		if line.control != nil {
			line.control()
		}
	})
}

// settingsGhostButton builds a subtle, quiet pill button for secondary actions
// and external links inside Settings cards. label accepts string or func() string.
func (a *App) settingsGhostButton(label any, onClick func()) ui.Element {
	labelFn := func() string {
		switch v := label.(type) {
		case string:
			return v
		case func() string:
			return v()
		default:
			return ""
		}
	}
	btn := ui.ButtonBase().Role(ui.RoleButton).Label(labelFn).
		Style(
			s.Height(28),
			s.Padding(0, 11),
			s.Radius(radiusPill),
			s.NoShrink(true),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Background(func() s.Color { return a.sidebarPillFill(false).Alpha(0.55) }),
			hoverBg(func() s.Color { return a.sidebarPillFill(true) }),
		).
		OnClick(onClick)
	btn.Children(func() {
		ui.Text(labelFn).Style(
			s.FontSize(smallFontSize-0.5),
			s.FontWeight(500),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.MaxLines(1),
		)
	})
	return btn
}

// editorPreviewCard shows a live syntax-highlighted Go snippet reflecting the
// current font size, tab size, and line wrapping settings.
func (a *App) editorPreviewCard() {
	fontSizeFn := func() float32 { return float32(a.settingsSig.Get().FontSize) }
	indentFn := func() string {
		w := a.settingsSig.Get().TabSize
		if w <= 0 {
			w = 4
		}
		return strings.Repeat(" ", w)
	}
	maxLinesFn := func() int {
		if a.settingsSig.Get().WordWrap {
			return 0
		}
		return 1
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		a.settingsTitle(locales.EditorPreviewLabel())
		a.settingsCardElement().Style(s.Padding(14, 16), s.Gap(4)).Children(func() {
			codeLine := func(num string, spansFn func() []ui.Span) {
				ui.Row().Style(s.Width(s.Fill), s.Gap(14), s.Align(s.Start)).Children(func() {
					ui.Text(num).Style(
						s.Width(18),
						s.NoShrink(true),
						s.Font("monospace"),
						s.FontSize(func() float32 { return fontSizeFn() - 1 }),
						s.TextColor(func() s.Color { return a.currentPalette().gutter }),
						s.TextAlign(s.End),
					)
					ui.Spans(spansFn).Style(
						s.Grow(1),
						s.Shrink(1),
						s.MinWidth(0),
						s.Font("monospace"),
						s.FontSize(fontSizeFn),
						s.MaxLines(maxLinesFn),
					)
				})
			}
			codeLine("1", func() []ui.Span {
				colors := a.currentPalette()
				return []ui.Span{
					{Text: "func ", Style: s.TextColor(colors.keyword)},
					{Text: "describeEditor", Style: s.TextColor(colors.function)},
					{Text: "(size, tabs ", Style: s.TextColor(colors.code)},
					{Text: "int", Style: s.TextColor(colors.typeName)},
					{Text: ", wrap ", Style: s.TextColor(colors.code)},
					{Text: "bool", Style: s.TextColor(colors.typeName)},
					{Text: ") ", Style: s.TextColor(colors.code)},
					{Text: "string", Style: s.TextColor(colors.typeName)},
					{Text: " {", Style: s.TextColor(colors.code)},
				}
			})
			codeLine("2", func() []ui.Span {
				colors := a.currentPalette()
				return []ui.Span{
					{Text: indentFn() + "// Live typography preview", Style: s.TextColor(colors.comment)},
				}
			})
			codeLine("3", func() []ui.Span {
				colors := a.currentPalette()
				return []ui.Span{
					{Text: indentFn() + "return ", Style: s.TextColor(colors.keyword)},
					{Text: "fmt.", Style: s.TextColor(colors.code)},
					{Text: "Sprintf", Style: s.TextColor(colors.function)},
					{Text: "(", Style: s.TextColor(colors.code)},
					{Text: `"%d px · tab %d · wrap=%v"`, Style: s.TextColor(colors.str)},
					{Text: ", size, tabs, wrap)", Style: s.TextColor(colors.code)},
				}
			})
			codeLine("4", func() []ui.Span {
				return []ui.Span{
					{Text: "}", Style: s.TextColor(a.currentPalette().code)},
				}
			})
		})
	})
}

// themeGroup chooses the theme from a small window of each. The arrow keys
// move the choice while a window has the keyboard.
func (a *App) themeGroup() {
	choices := themeChoices()
	themeIndex := func(id settings.Theme) int {
		return max(slices.IndexFunc(choices, func(choice themeChoice) bool { return choice.id == id }), 0)
	}
	selectedSig := ui.NewSignal(themeIndex(a.settings.Theme))
	ui.Watch(func() settings.Theme { return a.settingsSig.Get().Theme }, func(id settings.Theme, _ settings.Theme) {
		selectedSig.Set(themeIndex(id))
	})
	ui.Watch(selectedSig.Get, func(idx int, _ int) {
		if idx >= 0 && idx < len(choices) && choices[idx].id != a.settings.Theme {
			next := a.settings
			next.Theme = choices[idx].id
			a.updateSettings(next)
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		a.settingsTitle(locales.SettingTheme())
		tiles := ui.SegmentedBase(selectedSig)
		tiles.Group.Key("themes").Label(locales.SettingTheme()).Style(
			s.Width(s.Fill),
			s.Wrap(true),
			s.Gap(12),
			s.Align(s.Start),
		).Children(func() {
			for index, choice := range choices {
				idx := index
				a.themeTile(tiles.Segment(), choice, func() bool { return idx == selectedSig.Get() })
			}
		})
	})
}

func (a *App) themeTile(tile ui.Element, choice themeChoice, chosenFn func() bool) {
	tile.Label(choice.name()).Tooltip(choice.about()).Style(
		s.Direction(s.Vertical),
		s.Width(themeTileWidth),
		s.Shrink(0),
		s.Padding(8),
		s.Gap(8),
		s.Align(s.Start),
		s.Radius(14),
		s.Background(a.settingsCardBackground),
		s.Dynamic(func() s.Attr {
			if chosenFn() {
				accent := a.activeAccent()
				return s.Of(
					s.BorderWidth(2),
					s.BorderColor(accent),
					s.Shadow(s.BoxShadow{X: 0, Y: 4, Blur: 14, Spread: 0, Color: accent.Alpha(0.16)}),
				)
			}
			return s.Of(
				s.BorderWidth(1),
				s.BorderColor(a.currentPalette().border.Alpha(0.85)),
			)
		}),
		s.Dynamic(func() s.Attr {
			if chosenFn() {
				return s.Of()
			}
			return s.Hover(
				s.BorderWidth(1),
				s.BorderColor(a.currentPalette().muted.Alpha(0.55)),
			)
		}),
	)
	tile.Children(func() {
		ui.Box().Key("preview").Style(s.Width(s.Fill), s.Height(themeTileHeight-16), s.NoShrink(true)).Children(func() {
			ui.Box().Key("window").Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(radiusSmall+2), s.Overflow(s.Clip)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					themePreview(p, r, paletteFor(choice.id, a.currentLook().theme.Dark))
				})
			ui.Box().Key("edge").Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.Radius(radiusSmall+2), s.BorderWidth(1),
				s.BorderColor(func() s.Color { return paletteFor(choice.id, a.currentLook().theme.Dark).border }),
			).PassThrough(true)
			ui.Show(chosenFn, func() {
				ui.Box().Key("chosen").Style(
					s.Position(s.Absolute), s.Top(6), s.Right(6),
					s.Width(18), s.Height(18), s.Radius(9),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(a.activeAccent),
				).PassThrough(true).Children(func() {
					chromeIconBound(symCheck, 11, func() s.Color { return a.currentPalette().accentText })
				})
			})
		})
		ui.Column().Key("name").Style(s.Width(s.Fill), s.Padding(0, 2), s.Gap(1)).Children(func() {
			ui.Text(choice.name()).Style(s.FontSize(13), s.FontWeight(600), s.MaxLines(1))
			ui.Text(choice.about()).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(2),
			)
		})
	})
}

// choiceControl shows options in Perch's unified Liquid Glass segmented pill
// track and calls onChoose when the user selects one.
func (a *App) choiceControl(key string, label string, currentFn func() int, onChoose func(int), labels ...string) {
	selectedSig := ui.NewSignal(0)
	ui.Watch(currentFn, func(idx int, _ int) {
		selectedSig.Set(max(idx, 0))
	})
	ui.Watch(selectedSig.Get, func(idx int, prev int) {
		if idx != prev && idx != currentFn() {
			onChoose(idx)
		}
	})
	parts := ui.SegmentedBase(selectedSig)
	parts.Group.Key(key).Label(label).Style(
		s.Height(30),
		s.Padding(2.5),
		s.Gap(2),
		s.Radius(9),
		s.Shrink(0),
		s.Align(s.Center),
		s.Background(func() s.Color { return a.sidebarPillFill(false) }),
		s.Dynamic(func() s.Attr {
			if !a.usesGlassChrome() {
				return s.Of(s.BorderWidth(1), s.BorderColor(a.currentPalette().border))
			}
			return s.Of()
		}),
	).Children(func() {
		for index, text := range labels {
			idx := index
			seg := parts.Segment().Label(text).Style(
				s.Height(25),
				s.Padding(0, 10),
				s.Radius(7),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Shrink(0),
				s.Dynamic(func() s.Attr {
					if idx == selectedSig.Get() {
						return a.activePillAttr()
					}
					return s.Of()
				}),
				hoverBg(func() s.Color {
					if idx == selectedSig.Get() {
						return s.Transparent
					}
					return a.currentPalette().glassHover
				}),
			)
			seg.Children(func() {
				ui.Text(text).Style(
					s.FontSize(smallFontSize),
					s.FontWeight(func() s.Weight {
						if idx == selectedSig.Get() {
							return 600
						}
						return 500
					}),
					s.TextColor(func() s.Color {
						colors := a.currentPalette()
						if idx == selectedSig.Get() {
							return colors.text
						}
						return colors.muted
					}),
					s.MaxLines(1),
				)
			})
		}
	})
}

func choiceIndex[T comparable](current T, values []T) int {
	return max(slices.Index(values, current), 0)
}

// languageControl names each language in itself, so that a person who cannot
// read the current one still finds their own.
func (a *App) languageControl() {
	values := []string{languageSystem, languageEnglish, languageChinese}
	a.choiceControl("language", locales.SettingLanguage(), func() int {
		a.langRevSig.Get()
		return choiceIndex(a.chosenLanguage(), values)
	}, func(idx int) {
		a.setLanguage(values[idx])
	}, locales.FollowSystem(), "English", "简体中文")
}

func (a *App) materialControl() {
	values := []settings.Material{settings.MaterialGlass, settings.MaterialSidebar, settings.MaterialSolid}
	a.choiceControl("material", locales.SettingMaterial(), func() int {
		return choiceIndex(a.settingsSig.Get().Material, values)
	}, func(idx int) {
		next := a.settings
		next.Material = values[idx]
		a.updateSettings(next)
	}, locales.MaterialGlass(), locales.MaterialSidebar(), locales.MaterialSolid())
}

func (a *App) appearanceControl() {
	values := []settings.Appearance{settings.AppearanceSystem, settings.AppearanceLight, settings.AppearanceDark}
	a.choiceControl("appearance", locales.SettingColorMode(), func() int {
		return choiceIndex(a.settingsSig.Get().Appearance, values)
	}, func(idx int) {
		next := a.settings
		next.Appearance = values[idx]
		a.updateSettings(next)
	}, locales.FollowSystem(), locales.ThemeLight(), locales.ThemeDark())
}

func (a *App) fontSizeControl() {
	ui.Row().Style(
		s.Height(30),
		s.Padding(2.5),
		s.Gap(2),
		s.Radius(9),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Background(func() s.Color { return a.sidebarPillFill(false) }),
		s.Dynamic(func() s.Attr {
			if !a.usesGlassChrome() {
				return s.Of(s.BorderWidth(1), s.BorderColor(a.currentPalette().border))
			}
			return s.Of()
		}),
	).Children(func() {
		stepBtn := func(symbol string, delta int, disabledFn func() bool) {
			ui.ButtonBase().Role(ui.RoleButton).Label(symbol).Disabled(disabledFn).
				Style(
					s.Width(26),
					s.Height(25),
					s.Radius(7),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.NoShrink(true),
					hoverBg(func() s.Color {
						if disabledFn() {
							return s.Transparent
						}
						return a.currentPalette().glassHover
					}),
				).
				OnClick(func() {
					if !disabledFn() {
						a.changeFontSize(delta)
					}
				}).
				Children(func() {
					ui.Text(symbol).Style(
						s.FontSize(14),
						s.FontWeight(600),
						s.TextColor(func() s.Color {
							colors := a.currentPalette()
							if disabledFn() {
								return colors.muted.Alpha(0.45)
							}
							return colors.text
						}),
					)
				})
		}
		stepBtn("−", -1, func() bool { return a.settingsSig.Get().FontSize <= settings.MinFontSize })
		ui.Box().Style(
			s.Height(25),
			s.MinWidth(52),
			s.Padding(0, 8),
			s.Radius(7),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Dynamic(a.activePillAttr),
		).Children(func() {
			ui.Text(func() string {
				return fmt.Sprintf("%d px", a.settingsSig.Get().FontSize)
			}).Style(s.Font("monospace"), s.FontSize(smallFontSize), s.FontWeight(600))
		})
		stepBtn("+", 1, func() bool { return a.settingsSig.Get().FontSize >= settings.MaxFontSize })
	})
}

func (a *App) tabSizeControl() {
	a.choiceControl("tabSize", locales.SettingTabSize(), func() int {
		return choiceIndex(a.settingsSig.Get().TabSize, settings.TabSizes)
	}, func(idx int) {
		next := a.settings
		next.TabSize = settings.TabSizes[idx]
		a.updateSettings(next)
	}, locales.TabSizeAuto(), "2", "4", "8")
}

func (a *App) wordWrapControl() {
	wrapSig := ui.NewSignal(a.settings.WordWrap)
	ui.Watch(func() bool { return a.settingsSig.Get().WordWrap }, func(wrap bool, _ bool) {
		wrapSig.Set(wrap)
	})
	ui.Watch(wrapSig.Get, func(wrap bool, _ bool) {
		if wrap != a.settings.WordWrap {
			next := a.settings
			next.WordWrap = wrap
			a.updateSettings(next)
		}
	})
	ui.Switch(wrapSig, locales.SettingWrap())
}

func (a *App) markdownViewControl() {
	values := []settings.MarkdownView{settings.MarkdownPreview, settings.MarkdownSource}
	a.choiceControl("markdownView", locales.SettingMarkdown(), func() int {
		return choiceIndex(a.settingsSig.Get().MarkdownView, values)
	}, func(idx int) {
		next := a.settings
		next.MarkdownView = values[idx]
		a.updateSettings(next)
	}, locales.MarkdownPreview(), locales.MarkdownSource())
}

func (a *App) diffLayoutControl() {
	values := []settings.DiffLayout{settings.DiffUnified, settings.DiffSplit}
	a.choiceControl("diffLayout", locales.SettingDiff(), func() int {
		return choiceIndex(a.settingsSig.Get().DiffLayout, values)
	}, func(idx int) {
		next := a.settings
		next.DiffLayout = values[idx]
		a.updateSettings(next)
	}, locales.DiffUnified(), locales.DiffSideBySide())
}
