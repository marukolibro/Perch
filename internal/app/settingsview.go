package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/internal/fileassoc"
	"github.com/marukolibro/Perch/internal/settings"
	"github.com/marukolibro/Perch/locales"
)

const (
	settingsMaxWidth   float32 = 712
	settingsMaxHeight  float32 = 648
	settingsWidthPart  float32 = 86
	settingsHeightPart float32 = 90
	settingsRowHeight  float32 = 50
	settingsPagePad    float32 = 24
	themeTileWidth     float32 = 214
	themeTileHeight    float32 = 100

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
	settingsFileTypes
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
	items := []settingsNavItem{
		{settingsAppearance, symPalette, locales.SectionAppearance(), locales.SettingsAppearanceDesc()},
		{settingsEditor, symCode, locales.SectionEditorReading(), locales.SettingsEditorDesc()},
		{settingsLanguages, symBraces, locales.SettingLanguageServers(), locales.SettingsLanguagesDesc()},
	}
	if fileassoc.Supported() {
		items = append(items, settingsNavItem{settingsFileTypes, symFileDoc, locales.SectionFileTypes(), locales.SettingsFileTypesDesc()})
	}
	items = append(items,
		settingsNavItem{settingsShortcuts, symKeyboard, locales.SectionShortcuts(), locales.SettingsShortcutsDesc()},
		settingsNavItem{settingsUpdates, symDownload, locales.SectionUpdates(), locales.SettingsUpdatesDesc()},
	)
	return items
}

func settingsNavItemFor(page settingsPage) settingsNavItem {
	items := settingsNavItems()
	for _, item := range items {
		if item.page == page {
			return item
		}
	}
	return items[0]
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
	if page == settingsFileTypes {
		a.refreshFileAssociations()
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
	state.SmoothCaret = a.settings.SmoothCaret
	state.BracketColors = a.settings.BracketColors
	state.KeepFoldMarkers = false
}

// applyDiffSettings gives a change's diff the current settings.
func (a *App) applyDiffSettings(diff *editor.DiffState) {
	diff.Bindings = a.editorBindings
	diff.Font = a.codeFont()
	diff.TabSize = a.settings.TabSize
	diff.Wrap = a.settings.WordWrap
	diff.BracketColors = a.settings.BracketColors
	diff.Layout = editor.DiffUnified
	if a.settings.DiffLayout == settings.DiffSplit {
		diff.Layout = editor.DiffSplit
	}
}

// settingsShellBackground returns the single calm outer canvas surface of the
// native macOS Preferences window (no box-in-box nesting).
func (a *App) settingsShellBackground() s.Color {
	colors := a.currentPalette()
	if a.currentLook().theme.Dark {
		return colors.sidebar
	}
	return colors.elevated
}

// settingsCardBackground returns the flat elevated surface of grouped
// preference cards directly on the Settings sheet.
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
			panelMotionAttrs(),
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
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.settingsToolbarView()
			a.settingsPageView()
		})
	})
}

// settingsToolbarView renders the native macOS Preferences top-centered icon
// toolbar with a crisp hairline divider and zero hover-stuck backgrounds.
func (a *App) settingsToolbarView() {
	ui.Column().Style(
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Padding(10, 16, 8, 16),
		s.Gap(4),
		s.Align(s.Center),
		s.BorderColor(func() s.Color { return a.currentPalette().border.Alpha(0.85) }),
		s.BorderWidth(0, 0, 1, 0),
		s.Background(func() s.Color {
			if a.currentLook().theme.Dark {
				return a.currentPalette().elevated.Alpha(0.55)
			}
			return a.currentPalette().background.Alpha(0.65)
		}),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(24), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(26), s.NoShrink(true))
			ui.Spacer()
			ui.Text(locales.SettingsTitle()).Style(
				s.FontSize(13),
				s.FontWeight(600),
				s.TextColor(func() s.Color { return a.currentPalette().text }),
			)
			ui.Spacer()
			closeHovered := ui.NewSignal(false)
			ui.ButtonBase().Role(ui.RoleButton).Label(locales.CloseSettings()).
				Style(
					s.Width(26),
					s.Height(26),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Radius(radiusPill),
					s.NoShrink(true),
					ui.Animate(motionMicro),
					s.Background(func() s.Color {
						if closeHovered.Get() {
							return a.currentPalette().glassSelected
						}
						return a.currentPalette().glassHover
					}),
				).
				OnHover(closeHovered.Set).
				OnClick(func() { a.setSettingsOpen(false) }).
				Children(func() {
					chromeIconBound(symClose, 10.5, func() s.Color {
						if closeHovered.Get() {
							return a.currentPalette().text
						}
						return a.currentPalette().muted
					})
				})
		})
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			for _, item := range settingsNavItems() {
				a.settingsToolbarTab(item)
			}
		})
	})
}

func (a *App) settingsToolbarTab(item settingsNavItem) {
	hovered := ui.NewSignal(false)
	chosenFn := func() bool { return a.settingsPageSig.Get() == item.page }
	btn := ui.ButtonBase().Key(item.label).Role(ui.RoleButton).Label(item.label).Style(
		s.Direction(s.Vertical),
		s.MinWidth(76),
		s.Height(50),
		s.Padding(0, 12),
		s.Gap(4),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(10),
		ui.Animate(motionMicro),
		s.Background(func() s.Color {
			switch {
			case chosenFn():
				return a.currentPalette().glassSelected
			case hovered.Get():
				return a.currentPalette().glassHover
			default:
				return s.Transparent
			}
		}),
	).OnHover(hovered.Set).OnClick(func() {
		a.chooseSettingsPage(item.page)
	})
	btn.Children(func() {
		ui.Box().Style(s.Width(22), s.Height(20), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			chromeIconBound(item.icon, 16, func() s.Color {
				if chosenFn() {
					return a.activeAccent()
				}
				if hovered.Get() {
					return a.currentPalette().text
				}
				return a.currentPalette().muted
			})
			if item.page == settingsUpdates {
				a.settingsUpdatesNavBadge()
			}
		})
		ui.Text(item.label).Style(
			s.FontSize(11.5),
			s.FontWeight(func() s.Weight {
				if chosenFn() {
					return 600
				}
				return 500
			}),
			s.TextColor(func() s.Color {
				if chosenFn() {
					return a.activeAccent()
				}
				if hovered.Get() {
					return a.currentPalette().text
				}
				return a.currentPalette().muted
			}),
			s.MaxLines(1),
		)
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
		ui.Box().Style(
			s.Position(s.Absolute),
			s.Top(0),
			s.Right(-1),
			s.Width(6.5),
			s.Height(6.5),
			s.Radius(3.25),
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
		).IgnoreInput(true).AccessHidden(true)
	})
}

// settingsPageView renders the active preference page directly on the clean
// sheet with a soft top scroll edge — no redundant inner island container.
func (a *App) settingsPageView() {
	ui.Box().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Clip)).Children(func() {
		ui.DynamicOn(a.settingsPageSig.Get, func(page settingsPage) {
			item := settingsNavItemFor(page)
			ui.ScrollView().Key(item.label).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(18, settingsPagePad, settingsPagePad, settingsPagePad)).Children(func() {
					a.settingsPageContent(page)
				})
			})
			a.scrollEdgeTop(12)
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
			settingLine{label: locales.SettingSmoothCaret(), detail: locales.SettingSmoothCaretDetail(), control: func() { a.smoothCaretControl() }},
			settingLine{label: locales.SettingBracketColors(), detail: locales.SettingBracketColorsDetail(), control: func() { a.bracketColorsControl() }},
			settingLine{label: locales.SettingMinimap(), detail: locales.SettingMinimapDetail(), control: func() { a.minimapControl() }},
		)
		a.settingsGroup(locales.SectionReading(),
			settingLine{label: locales.SettingMarkdown(), detail: locales.SettingMarkdownDetail(), control: func() { a.markdownViewControl() }},
			settingLine{label: locales.SettingDiff(), detail: locales.SettingDiffDetail(), control: func() { a.diffLayoutControl() }},
		)
	case settingsShortcuts:
		a.shortcutSettingsView()
	case settingsLanguages:
		a.languagesContent()
	case settingsFileTypes:
		a.fileAssocSettingsView()
	case settingsUpdates:
		a.updatesSettingsView()
	default:
		a.themeGroup()
		a.settingsGroup("",
			settingLine{label: locales.SettingAccent(), detail: locales.SettingAccentDetail(), control: func() { a.accentControl() }},
			settingLine{label: locales.SettingColorMode(), control: func() { a.appearanceControl() }},
			settingLine{label: locales.SettingMaterial(), detail: locales.SettingMaterialDetail(), control: func() { a.materialControl() }},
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
				b1 := colors.code
				b2 := colors.code
				if a.settingsSig.Get().BracketColors {
					b1 = colors.accent
					b2 = colors.warning
				}
				return []ui.Span{
					{Text: "func ", Style: s.TextColor(colors.keyword)},
					{Text: "describeEditor", Style: s.TextColor(colors.function)},
					{Text: "(", Style: s.TextColor(b1)},
					{Text: "size, tabs ", Style: s.TextColor(colors.code)},
					{Text: "int", Style: s.TextColor(colors.typeName)},
					{Text: ", wrap ", Style: s.TextColor(colors.code)},
					{Text: "bool", Style: s.TextColor(colors.typeName)},
					{Text: ")", Style: s.TextColor(b1)},
					{Text: " string ", Style: s.TextColor(colors.typeName)},
					{Text: "{", Style: s.TextColor(b2)},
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
				b1 := colors.code
				if a.settingsSig.Get().BracketColors {
					b1 = colors.accent
				}
				return []ui.Span{
					{Text: indentFn() + "return ", Style: s.TextColor(colors.keyword)},
					{Text: "fmt.", Style: s.TextColor(colors.code)},
					{Text: "Sprintf", Style: s.TextColor(colors.function)},
					{Text: "(", Style: s.TextColor(b1)},
					{Text: `"%d px · tab %d · wrap=%v"`, Style: s.TextColor(colors.str)},
					{Text: ", size, tabs, wrap", Style: s.TextColor(colors.code)},
					{Text: ")", Style: s.TextColor(b1)},
				}
			})
			codeLine("4", func() []ui.Span {
				colors := a.currentPalette()
				b2 := colors.code
				if a.settingsSig.Get().BracketColors {
					b2 = colors.warning
				}
				return []ui.Span{
					{Text: "}", Style: s.TextColor(b2)},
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
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 2)).Children(func() {
			a.settingsTitle(locales.SettingTheme())
			ui.Spacer()
			ui.Text(locales.ThemeGalleryHint()).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
		})
		tiles := ui.SegmentedBase(selectedSig)
		tiles.Group.Key("themes").Label(locales.SettingTheme()).Style(
			s.Width(s.Fill),
			s.Wrap(true),
			s.Gap(10),
			s.Align(s.Start),
		).Children(func() {
			for index, choice := range choices {
				idx := index
				a.themeTile(tiles.Segment(), choice, func() bool { return idx == selectedSig.Get() })
			}
		})
	})
}

func (a *App) accentControl() {
	choices := accentChoices()
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		for _, ch := range choices {
			choice := ch
			activeFn := func() bool { return a.settingsSig.Get().Accent == choice.id }
			ringColor := func() s.Color {
				if choice.id == settings.AccentAuto {
					return a.activeAccent()
				}
				return choice.color
			}
			btn := ui.ButtonBase().Key(string(choice.id)).Role(ui.RoleButton).Label(choice.label()).Tooltip(choice.label()).
				Style(
					s.Width(24),
					s.Height(24),
					s.Radius(12),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.NoShrink(true),
					s.Background(s.Transparent),
					s.Dynamic(func() s.Attr {
						if activeFn() {
							return s.Of(s.BorderWidth(2), s.BorderColor(ringColor()))
						}
						return s.Of(s.BorderWidth(1), s.BorderColor(a.currentPalette().border))
					}),
				).OnClick(func() {
				if a.settings.Accent != choice.id {
					next := a.settings
					next.Accent = choice.id
					a.updateSettings(next)
				}
			})
			btn.Children(func() {
				if choice.id == settings.AccentAuto {
					ui.Box().Style(s.Width(16), s.Height(16), s.Radius(8)).Draw(func(p *ui.Painter, r ui.Rect) {
						cx, cy := r.X+r.W/2, r.Y+r.H/2
						hw, hh := r.W/2, r.H/2
						p.Fill(ui.Rect{X: r.X, Y: r.Y, W: hw, H: hh}, s.Hex("#1677ff"), 4)
						p.Fill(ui.Rect{X: cx, Y: r.Y, W: hw, H: hh}, s.Hex("#10985c"), 4)
						p.Fill(ui.Rect{X: r.X, Y: cy, W: hw, H: hh}, s.Hex("#c97a08"), 4)
						p.Fill(ui.Rect{X: cx, Y: cy, W: hw, H: hh}, s.Hex("#d63b64"), 4)
					})
				} else {
					ui.Box().Style(s.Width(16), s.Height(16), s.Radius(8), s.Background(choice.color))
				}
			})
		}
	})
}

func (a *App) themeTile(tile ui.Element, choice themeChoice, chosenFn func() bool) {
	tile.Label(choice.name()).Tooltip(choice.about()).Style(
		s.Direction(s.Vertical),
		s.Width(themeTileWidth),
		s.Shrink(0),
		s.Padding(7),
		s.Gap(6),
		s.Align(s.Start),
		s.Radius(12),
		s.Background(a.settingsCardBackground),
		s.Dynamic(func() s.Attr {
			if chosenFn() {
				accent := a.activeAccent()
				return s.Of(
					s.BorderWidth(2),
					s.BorderColor(accent),
					s.Shadow(s.BoxShadow{X: 0, Y: 3, Blur: 10, Spread: 0, Color: accent.Alpha(0.18)}),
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
		ui.Box().Key("preview").Style(s.Width(s.Fill), s.Height(themeTileHeight-26), s.NoShrink(true)).Children(func() {
			winBox := ui.Box().Key("window").Style(s.Width(s.Fill), s.Height(s.Fill), s.Radius(radiusSmall), s.Overflow(s.Clip)).
				Draw(func(p *ui.Painter, r ui.Rect) {
					themePreview(p, r, paletteFor(choice.id, a.settingsSig.Peek().Accent, a.currentLook().theme.Dark))
				})
			ui.Effect(func() {
				a.settingsSig.Get()
				a.currentLook()
				winBox.Repaint()
			})
			ui.Box().Key("edge").Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
				s.Radius(radiusSmall), s.BorderWidth(1),
				s.BorderColor(func() s.Color {
					return paletteFor(choice.id, a.settingsSig.Get().Accent, a.currentLook().theme.Dark).border
				}),
			).PassThrough(true)
			ui.Show(chosenFn, func() {
				ui.Box().Key("chosen").Style(
					s.Position(s.Absolute), s.Top(5), s.Right(5),
					s.Width(17), s.Height(17), s.Radius(8.5),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(a.activeAccent),
				).PassThrough(true).Children(func() {
					chromeIconBound(symCheck, 10, func() s.Color { return a.currentPalette().accentText })
				})
			})
		})
		ui.Row().Key("name").Style(s.Width(s.Fill), s.Padding(0, 2), s.Align(s.Center)).Children(func() {
			ui.Text(choice.name()).Style(s.FontSize(12.5), s.FontWeight(600), s.MaxLines(1))
			ui.Spacer()
			ui.Text(choice.about()).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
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

func (a *App) boolSettingSwitch(label string, get func(settings.Settings) bool, set func(*settings.Settings, bool)) {
	sig := ui.NewSignal(get(a.settings))
	ui.Watch(func() bool { return get(a.settingsSig.Get()) }, func(on bool, _ bool) {
		sig.Set(on)
	})
	ui.Watch(sig.Get, func(on bool, _ bool) {
		if on != get(a.settings) {
			next := a.settings
			set(&next, on)
			a.updateSettings(next)
		}
	})
	ui.Switch(sig, label)
}

func (a *App) wordWrapControl() {
	a.boolSettingSwitch(locales.SettingWrap(),
		func(cfg settings.Settings) bool { return cfg.WordWrap },
		func(cfg *settings.Settings, on bool) { cfg.WordWrap = on },
	)
}

func (a *App) smoothCaretControl() {
	a.boolSettingSwitch(locales.SettingSmoothCaret(),
		func(cfg settings.Settings) bool { return cfg.SmoothCaret },
		func(cfg *settings.Settings, on bool) { cfg.SmoothCaret = on },
	)
}

func (a *App) bracketColorsControl() {
	a.boolSettingSwitch(locales.SettingBracketColors(),
		func(cfg settings.Settings) bool { return cfg.BracketColors },
		func(cfg *settings.Settings, on bool) { cfg.BracketColors = on },
	)
}

func (a *App) minimapControl() {
	a.boolSettingSwitch(locales.SettingMinimap(),
		func(cfg settings.Settings) bool { return cfg.Minimap },
		func(cfg *settings.Settings, on bool) { cfg.Minimap = on },
	)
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
