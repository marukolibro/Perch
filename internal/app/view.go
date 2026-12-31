package app

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/marukolibro/Perch/internal/settings"
	"github.com/marukolibro/Perch/locales"
)

const (
	headerHeight        float32 = 42
	sidebarHeaderHeight float32 = 42
	sidebarFooterHeight float32 = 44
	pathBarHeight       float32 = 30
	statusBarHeight     float32 = 30
	// controlsGap is the room left between the window's own controls and the
	// first of Perch's beside them.
	controlsGap      float32 = 10
	markdownMaxWidth float32 = 760
	// readingPadTop and readingPadSide are the room around rendered Markdown.
	readingPadTop  float32 = 32
	readingPadSide float32 = 40
	smallFontSize  float32 = 12
	iconFontSize   float32 = 14

	sidebarTabWidth    float32 = 28
	sidebarTabHeight   float32 = 22
	sidebarTabIconSize float32 = 13.5
	// sidebarMarkSize is the dot on the Git button that says files are left
	// to read, and sidebarMarkInset how far in from the button's corner it sits.
	sidebarMarkSize   float32 = 7
	sidebarMarkInset  float32 = 3
	projectNameHeight float32 = 30
	minSidebarWidth   float32 = 240

	tabHeight   float32 = 28
	tabIconSize float32 = 13
	// inactiveTabIconAlpha quiets the icons of the tabs behind the chosen one,
	// as their names are.
	inactiveTabIconAlpha float32 = 0.72
	panelMargin          float32 = 8
	// panelGap is the space the elevated editor island keeps from the sidebar.
	panelGap float32 = 4
	// islandTopGap matches panePadding's top offset under the 42px glass tab bar.
	islandTopGap float32 = 2
	// splitIslandHalfGap pads each side of the invisible 1px split divider to
	// form a 9px translucent glass channel between independent split islands.
	splitIslandHalfGap float32 = 4
	treeRowInset       float32 = 8
	// tabTextLift raises a tab's name, whose lowercase letters sit below the
	// middle of its line, to the middle of the tab.
	tabTextLift float32 = 1
)

// view builds the window once using MyGo 1.0 retained UI and fine-grained signals.
func (a *App) view() {
	c := ui.Current()
	a.pathPopover = nil
	c.SetMenuPresentation(ui.PopoverMenus)
	type themePairKey struct {
		theme  settings.Theme
		accent settings.Accent
	}
	ui.Watch(func() themePairKey {
		cfg := a.settingsSig.Get()
		return themePairKey{theme: cfg.Theme, accent: cfg.Accent}
	}, func(key themePairKey, _ themePairKey) {
		light := a.lookForAppearance(key.theme, key.accent, false)
		dark := a.lookForAppearance(key.theme, key.accent, true)
		c.SetThemes(light.theme, dark.theme)
	})
	ui.Effect(func() {
		a.look = a.currentLook()
	})
	ui.Effect(func() {
		a.setWindowHidden(c.WindowHidden().Get())
	})
	ui.Effect(func() {
		if w := a.sidebarWidthSig.Get(); w < minSidebarWidth {
			a.sidebarWidth = minSidebarWidth
		} else {
			a.sidebarWidth = w
		}
	})
	c.Root().Style(s.Dynamic(func() s.Attr {
		if a.usesVibrancy() {
			return s.Background(s.Transparent)
		}
		return s.Background(a.currentPalette().sidebar)
	}))
	a.toastsView()
	ui.Dynamic(func() {
		cfg := a.settingsSig.Get()
		newUntitledKeys.register(cfg, a.newUntitledDocument)
	})
	lastTitle := ""
	ui.Effect(func() {
		root := a.rootSig.Get()
		a.docsRevSig.Get()
		if a.setWindowTitle == nil {
			return
		}
		title := "Perch"
		switch {
		case root != "":
			title = filepath.Base(root)
		case a.activeDocument() != nil:
			title = a.activeDocument().name()
		}
		if title != lastTitle {
			lastTitle = title
			a.setWindowTitle(title)
		}
	})
	ui.Show(func() bool {
		a.docsRevSig.Get()
		return a.rootSig.Get() == "" && len(a.documents) == 0
	}, func() {
		a.welcomeView()
	}, func() {
		a.themedBox(a.shellTheme).Style(s.Width(s.Fill), s.Height(s.Fill)).OnFileDrop(a.openDroppedPaths).Children(func() {
			ui.Split(a.sidebarWidthSig, func() {
				a.themedBox(func() *ui.Theme { return a.currentLook().theme }).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(a.sidebarView)
			}, func() {
				a.themedBox(func() *ui.Theme { return a.currentLook().theme }).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(a.mainView)
			}).Collapsed(a.sidebarCollapsed).Limits(ui.SplitLimits{FirstMin: minSidebarWidth}).Style(s.Width(s.Fill), s.Height(s.Fill))
		})
		a.quickOpenView()
		a.projectSymbolsView()
		a.referencesView()
		a.fileDialogView()
		a.closeTabAlert()
		a.closeWindowAlert()
		ui.Effect(func() {
			a.docsRevSig.Get()
			a.sidebarTabSig.Get()
			a.sidebarHiddenSig.Get()
			a.sidebarWidthSig.Get()
			a.panes.treeRev.Get()
			a.trackSession()
		})
	})
	a.outlineView()
	a.commandPaletteView()
	a.settingsView()
	a.grainView()
}

// sidebarView builds the full-height native Liquid Glass sidebar.
func (a *App) sidebarView() {
	col := ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Dynamic(func() s.Attr {
			if a.usesVibrancy() {
				return s.Attr{}
			}
			return s.Background(a.currentPalette().sidebar)
		}),
	)
	col.Children(func() {
		a.sidebarHeaderView()
		a.projectNameView()
		a.sidebarContentView()
		a.sidebarFooterView()
	})
}

func intLabel(n int) string {
	if n < 0 {
		return "0"
	}
	const digits = "0123456789"
	if n < 10 {
		return digits[n : n+1]
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = digits[n%10]
		n /= 10
	}
	return string(buf[i:])
}

// sidebarContentView shows the sidebar's chosen view.
func (a *App) sidebarContentView() {
	ui.DynamicOn(a.sidebarTabSig.Get, func(tab int) {
		switch tab {
		case sidebarSearch:
			a.findInFilesView()
		case sidebarChanges:
			a.changesPanelView()
		default:
			a.fileTreeView()
		}
	})
}

// islandView builds an independent floating rounded island; when focused is
// true in a split layout, its rounded border takes a subtle luminous accent.
func (a *App) islandView(focusedFn func() bool, content func()) {
	a.islandShell(focusedFn).Children(content)
}

func (a *App) islandShell(focusedFn func() bool) ui.Element {
	c := ui.Current()
	return ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Overflow(s.Clip),
		s.Radius(radiusCard),
		s.BorderWidth(1),
		s.Dynamic(func() s.Attr {
			lk := a.currentLook()
			active := c.WindowActive().Get()
			focused := focusedFn()
			borderColor := lk.palette.chromeBorder
			if focused && active {
				borderColor = lk.palette.accent.Alpha(0.46)
			}
			base := s.Of(s.Background(lk.palette.background), s.BorderColor(borderColor))
			if !a.usesVibrancy() {
				return base
			}
			switch {
			case lk.theme.Dark:
				return s.Of(base, s.Shadow(s.BoxShadow{Y: 4, Blur: 18, Color: s.RGBA(0, 0, 0, 0.38)}))
			case focused && active:
				return s.Of(base, s.Shadow(s.BoxShadow{Y: 3, Blur: 14, Color: s.RGBA(15, 23, 42, 0.11)}))
			default:
				return s.Of(base, s.Shadow(s.BoxShadow{Y: 2, Blur: 12, Color: s.RGBA(15, 23, 42, 0.08)}))
			}
		}),
	)
}

// sidebarHeaderView puts the Liquid Glass navigation capsule beside macOS
// traffic lights, paired with a matching 32x32 circular Hide Sidebar button.
func (a *App) sidebarHeaderView() {
	c := ui.Current()
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(sidebarHeaderHeight),
		s.NoShrink(true),
		s.Gap(6),
		s.PaddingStart(func() float32 { return c.TitleBar().Get().Left + controlsGap }),
		s.PaddingEnd(10),
		s.Align(s.Center),
	).DragWindow().Children(func() {
		a.sidebarGlassCapsule(func() {
			a.sidebarTabView(symFiles, locales.TabFiles(), func() bool { return a.sidebarTabSig.Get() == sidebarFiles }, func() {
				a.switchSidebarTab(sidebarFiles)
			})
			a.sidebarTabView(symSearch, locales.TabSearch(), func() bool { return a.sidebarTabSig.Get() == sidebarSearch }, a.showFindInFiles)
			a.gitTabView(func() bool { return a.sidebarTabSig.Get() == sidebarChanges }, a.showChanges)
		})
		ui.Spacer()
		a.sidebarGlassIconButton(symSidebar, locales.HideSidebar(), a.toggleSidebar)
	})
}

// sidebarFooterView anchors Quick Open (32px recessed glass well) and Settings
// (32x32 borderless glass icon) aligned with the foot of the floating islands.
func (a *App) sidebarFooterView() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(sidebarFooterHeight),
		s.NoShrink(true),
		s.Gap(6),
		s.Padding(4, 10, panelMargin, 12),
		s.Align(s.Center),
	).Children(func() {
		a.quickOpenTriggerView()
		a.sidebarGlassIconButtonDecorated(symSettings, locales.SettingsTitle(), a.updateAvailableDot, a.showSettings)
	})
}

func (a *App) quickOpenTriggerView() {
	hovered := ui.NewSignal(false)
	pill := ui.ButtonBase().Style(
		s.Grow(1),
		s.Shrink(1),
		s.MinWidth(0),
		s.Height(chromeControlHeight),
		s.Padding(0, 11),
		s.Gap(6),
		s.Radius(radiusPill),
		s.Justify(s.Start),
		s.Align(s.Center),
		s.Dynamic(func() s.Attr { return a.glassWellAttr(hovered.Get()) }),
	).Role(ui.RoleButton).Label(locales.MenuCommandPalette()).OnHover(hovered.Set).OnClick(a.showCommandPalette)
	pill.Children(func() {
		chromeIconBound(symSearch, 13, func() s.Color { return a.vibrancyInk(hovered.Get()) })
		ui.Text(locales.CommandPaletteHint()).Style(
			s.FontSize(smallFontSize),
			s.TextColor(func() s.Color { return a.vibrancyInk(hovered.Get()) }),
			s.SingleLine(true),
			s.Shrink(1),
		)
		ui.Spacer()
		keyFn := func() string { return commandPaletteKeys.binding(a.settingsSig.Get()).label() }
		ui.Show(func() bool { return keyFn() != "" }, func() {
			ui.Text(keyFn).Style(
				s.Font("monospace"),
				s.FontSize(smallFontSize-2),
				s.TextColor(func() s.Color { return a.vibrancyInk(false) }),
				s.NoShrink(true),
			)
		})
	})
}

// projectNameView names the project on a line of its own, paired with a compact
// Git branch pill at rest and hover-reveal file tree tools when pointed at.
func (a *App) projectNameView() {
	hovered := ui.NewSignal(false)
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(projectNameHeight),
		s.NoShrink(true),
		s.Padding(0, 10, 0, 14),
		s.Gap(6),
		s.Align(s.Center),
	).OnHover(hovered.Set)
	showToolsFn := func() bool { return hovered.Get() || row.FocusWithin() }
	row.Children(func() {
		name := ui.Text(func() string {
			root := a.rootSig.Get()
			if root == "" {
				return ""
			}
			return filepath.Base(root)
		}).Style(s.FontWeight(600), s.MaxLines(1), s.Shrink(1), s.MinWidth(0))
		a.sidebarTooltipDynamic(name, a.rootSig.Get)
		branchFn := func() string {
			a.branchSig.Get()
			a.review.revSig.Get()
			return a.displayBranch()
		}
		ui.Show(func() bool {
			a.review.revSig.Get()
			return a.sidebarTabSig.Get() == sidebarFiles && !showToolsFn() && !a.review.notRepository && branchFn() != ""
		}, func() {
			a.sidebarBranchPill(branchFn)
		})
		ui.Spacer()
		ui.Show(func() bool { return a.sidebarTabSig.Get() == sidebarFiles }, func() {
			toolbar := ui.Row().Style(
				s.Align(s.Center),
				s.Gap(2),
				s.NoShrink(true),
				s.Dynamic(func() s.Attr {
					if !showToolsFn() {
						return s.Of(s.Position(s.Absolute), s.Right(10), s.Opacity(0))
					}
					return s.Attr{}
				}),
			)
			toolbar.Children(a.fileTreeToolbarView)
		})
	})
}

func (a *App) sidebarBranchPill(branchFn func() string) {
	hovered := ui.NewSignal(false)
	pill := ui.ButtonBase().Style(
		s.Height(20),
		s.Padding(0, 7),
		s.Gap(4),
		s.Radius(radiusPill),
		s.Shrink(1),
		s.MinWidth(0),
		s.Align(s.Center),
		s.Background(func() s.Color { return a.sidebarPillFill(hovered.Get()) }),
	).Role(ui.RoleButton).Label(branchFn).Tooltip(locales.MenuShowChanges()).OnHover(hovered.Set).OnClick(a.showChanges)
	pill.Children(func() {
		chromeIconBound(symGit, 11, func() s.Color { return a.vibrancyInk(hovered.Get()) })
		ui.Text(branchFn).Style(
			s.FontSize(smallFontSize-1),
			s.TextColor(func() s.Color { return a.vibrancyInk(hovered.Get()) }),
			s.SingleLine(true),
			s.Shrink(1),
			s.MinWidth(0),
		)
	})
}

// sidebarTabView builds a button of the sidebar's views.
func (a *App) sidebarTabView(icon chromeIcon, label string, activeFn func() bool, onClick func()) {
	a.sidebarButtonView(icon, label, activeFn, nil, onClick)
}

// gitTabView builds the Git page's button, with the unread dot while the page
// is not the one showing.
func (a *App) gitTabView(activeFn func() bool, onClick func()) {
	a.sidebarButtonView(symGit, gitTabLabel, activeFn, func() {
		ui.Show(func() bool { return !activeFn() }, a.unreadMarkView)
	}, onClick)
}

// showSidebarButtonView builds the 32x32 circular glass button that brings the
// hidden sidebar back, carrying the Git button's unread dot.
func (a *App) showSidebarButtonView() {
	a.sidebarGlassIconButtonDecorated(symSidebar, locales.ShowSidebar(), a.unreadMarkView, a.toggleSidebar)
}

// sidebarButtonView builds a 26px inner glass capsule icon button.
func (a *App) sidebarButtonView(icon chromeIcon, label string, activeFn func() bool, decoration func(), onClick func()) {
	hovered := ui.NewSignal(false)
	button := ui.Box().Style(
		s.Width(sidebarTabWidth),
		s.Height(sidebarTabHeight),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(sidebarTabHeight/2),
		s.Dynamic(func() s.Attr {
			switch {
			case activeFn():
				return a.activePillAttr()
			case hovered.Get():
				return s.Background(a.currentPalette().glassHover)
			default:
				return s.Attr{}
			}
		}),
	).Label(label).OnHover(hovered.Set).OnClick(onClick)
	a.sidebarTooltip(button, label)
	button.Children(func() {
		chromeIconBound(icon, sidebarTabIconSize, func() s.Color {
			switch {
			case activeFn():
				return a.activeAccent()
			case hovered.Get():
				return a.currentPalette().text
			default:
				return a.vibrancyInk(false)
			}
		})
		if decoration != nil {
			decoration()
		}
	})
}

// unreadMarkView puts a quiet dot at the top right corner of the button it is
// in while the review has files left to read.
func (a *App) unreadMarkView() {
	ui.Show(func() bool { return a.review.unreadSig.Get() > 0 }, func() {
		ui.Box().Style(
			s.Position(s.Absolute),
			s.Top(sidebarMarkInset),
			s.Right(sidebarMarkInset),
			s.Width(sidebarMarkSize),
			s.Height(sidebarMarkSize),
			s.Radius(sidebarMarkSize/2),
			s.Background(a.activeAccent),
		).IgnoreInput(true).AccessHidden(true)
	})
}

// sidebarTooltip names a sidebar button below it, clear of the window's controls
// above the sidebar.
func (a *App) sidebarTooltip(button ui.Element, label string) {
	a.sidebarTooltipDynamic(button, func() string { return label })
}

func (a *App) sidebarTooltipDynamic(button ui.Element, labelFn func() string) {
	ui.TooltipBase(button, labelFn, func(tip ui.Element) {
		tip.Style(
			s.Margin(6, 0, 0, 0),
			s.Padding(4, 8),
			s.Radius(radiusSmall),
			s.Background(func() s.Color { return a.currentPalette().text }),
			s.TextColor(func() s.Color { return a.currentPalette().background }),
			s.FontSize(smallFontSize),
		).Children(func() { ui.Text(labelFn) })
	})
}

func (a *App) fileTreeView() {
	treeTheme := func() *ui.Theme {
		lk := a.currentLook()
		if a.usesVibrancy() {
			return lk.treeGlass
		}
		return lk.tree
	}
	rootsMemo := ui.NewMemoFunc(func() []string {
		a.treeVersion.Get()
		a.files.openSig.Get()
		a.files.revSig.Get()
		if a.rootSig.Get() == "" {
			return nil
		}
		roots := slicesCloneStrings(a.childPaths("."))
		if dir, ok := a.inlineCreateDir(); ok && dir == "." {
			out := make([]string, 0, len(roots)+1)
			out = append(out, inlineCreateItem)
			out = append(out, roots...)
			return out
		}
		return roots
	}, nil)
	ui.Watch(a.sidebarTabSig.Get, func(tab int, _ int) {
		if tab != sidebarFiles && a.files.open && a.files.action != fileActionTrash {
			a.cancelFileEdit()
		}
	})
	a.themedBox(treeTheme).Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Show(func() bool {
			a.files.revSig.Get()
			return a.files.openSig.Get() && a.files.action != fileActionTrash && a.files.failureSig.Get() != ""
		}, func() {
			ui.Box().Style(
				s.Width(s.Fill),
				s.Margin(2, treeRowInset, 4, treeRowInset),
				s.Padding(5, 8),
				s.Radius(radiusSmall),
				s.Background(func() s.Color { return a.currentPalette().danger.Alpha(0.10) }),
			).Children(func() {
				ui.Text(a.files.failureSig).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().danger }),
					s.MaxLines(2),
				)
			})
		})
		tree := ui.Tree(rootsMemo, func(item string) string { return item }, a.treeChildPaths, func(item string, r ui.TreeRow) {
			a.treeRowView(item, r)
		}).Expanded(a.treeExpanded).Select(a.treeSelected).MoveAnimation(motionTree).Label(locales.TabFiles())
		ui.Watch(func() int {
			a.treeVersion.Get()
			return len(rootsMemo.Get())
		}, func(_ int, _ int) {
			if _, listed := a.children["."]; listed {
				a.pruneOpenTreePaths()
			}
		})
		tree.OnActivate(func(item string) {
			if item == inlineCreateItem || a.isRenamingItem(item) {
				return
			}
			if a.entries[item].IsDir {
				if a.treeExpanded.Has(item) {
					a.treeExpanded.Delete(item)
				} else {
					a.treeExpanded.Add(item)
				}
				return
			}
			if ui.Current().Modifiers()&ui.Alt != 0 {
				a.openFileInSplit(item, axisHorizontal)
				return
			}
			a.openFile(item)
		}).DragRows(func(rows []int) any {
			if len(rows) == 0 {
				return nil
			}
			item := a.visibleTreePathAt(rows[0])
			if item == "" || item == inlineCreateItem || a.entries[item].IsDir {
				return nil
			}
			return paneDropPayload{relPath: item}
		}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(2, treeRowInset)).ContextMenu(func(m *ui.Menu) {
			a.fileMenu(m, ".")
		})
		ui.Watch(a.treeSelected.Get, func(item string, _ string) {
			if item == "" || item == inlineCreateItem || a.isRenamingItem(item) || a.entries[item].IsDir {
				return
			}
			if a.pendingReveal != "" {
				return
			}
			if d := a.activeDocument(); d != nil && !d.external && d.path == item {
				return
			}
			if ui.Current().Modifiers()&ui.Alt != 0 {
				a.openFileInSplit(item, axisHorizontal)
				return
			}
			a.openFile(item)
		})
		ui.Watch(func() string {
			a.treeVersion.Get()
			return a.pendingRevealSig.Get()
		}, func(target string, _ string) {
			if target == "" {
				return
			}
			a.setPendingReveal("")
			a.treeSelected.Set(target)
			if row := a.treeRowFor(target); row != noRow {
				tree.ScrollTo(row, s.Center)
			}
		})
	})
}

func slicesCloneStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// treeChildPaths gives the tree a folder's children (empty non-nil slice for
// an empty folder so its disclosure arrow remains), and nil for a file.
func (a *App) treeChildPaths(item string) []string {
	if item == inlineCreateItem || !a.entries[item].IsDir {
		return nil
	}
	a.files.openSig.Get()
	a.files.revSig.Get()
	children := a.childPaths(item)
	if dir, ok := a.inlineCreateDir(); ok && dir == item {
		out := make([]string, 0, len(children)+1)
		out = append(out, inlineCreateItem)
		out = append(out, children...)
		return out
	}
	if len(children) == 0 {
		return []string{}
	}
	return children
}

// visibleTreePaths flattens the currently expanded workspace tree in display order.
func (a *App) visibleTreePaths() []string {
	if a.root == "" {
		return nil
	}
	var out []string
	var walk func(items []string)
	walk = func(items []string) {
		for _, item := range items {
			out = append(out, item)
			if a.entries[item].IsDir && a.treeExpanded.Has(item) {
				walk(a.childPaths(item))
			}
		}
	}
	walk(a.childPaths("."))
	return out
}

func (a *App) visibleTreePathAt(row int) string {
	paths := a.visibleTreePaths()
	if row < 0 || row >= len(paths) {
		return ""
	}
	return paths[row]
}

// selectedTreePath returns the chosen row's path, empty when none is chosen.
func (a *App) selectedTreePath() string {
	return a.treeSelected.Peek()
}

// treeRowFor returns the row that shows a path, noRow when it is hidden.
func (a *App) treeRowFor(item string) int {
	for row, path := range a.visibleTreePaths() {
		if path == item {
			return row
		}
	}
	return noRow
}

// treeRowView builds one row of the tree.
func (a *App) treeRowView(item string, r ui.TreeRow) {
	if item == inlineCreateItem {
		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Gap(7), s.Align(s.Center)).Children(func() {
			icon := symFilePlus
			if a.files.action == fileActionNewFolder {
				icon = symFolderPlus
			}
			chromeIconBound(icon, 13.5, a.activeAccent)
			a.inlineFileNameInput()
		})
		return
	}
	entry := a.entries[item]
	r.Element().ContextMenu(func(m *ui.Menu) {
		a.fileMenu(m, item)
	})
	renamingFn := func() bool {
		a.files.openSig.Get()
		a.files.revSig.Get()
		return a.isRenamingItem(item)
	}
	ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Gap(7), s.Align(s.Center)).Children(func() {
		a.treeIconView(item, entry.IsDir)
		ui.Show(renamingFn, func() {
			a.inlineFileNameInput()
		}, func() {
			ui.Text(entry.Name).Style(
				s.MaxLines(1),
				s.Shrink(1),
				s.TextColor(func() s.Color {
					a.ignoreVersion.Get()
					a.gitStatusVersion.Get()
					colors := a.currentPalette()
					if color, changed := a.treeNameColor(item); changed {
						return color
					}
					if a.treeRowIgnored(item) {
						return colors.muted.Alpha(ignoredRowAlpha)
					}
					return colors.text
				}),
			)
			a.treeStatusView(item, entry.IsDir)
		})
	}).OnClick(func() {
		if a.isRenamingItem(item) {
			return
		}
		a.treeSelected.Set(item)
		if entry.IsDir {
			r.Toggle()
			return
		}
		if ui.Current().Modifiers()&ui.Alt != 0 {
			a.openFileInSplit(item, axisHorizontal)
			return
		}
		a.openFile(item)
	})
}

// chooseTab shows a tab and marks its file in the tree when the row shows.
func (a *App) chooseTab(index int) {
	if index < 0 || index >= len(a.documents) {
		return
	}
	a.revealDocument(a.documents[index])
}

// mainView anchors the unified 48px Liquid Glass tab bar aligned with the
// sidebar header, and floats one or more independent rounded islands below it.
func (a *App) mainView() {
	a.windowShortcuts()
	a.tabShortcuts()
	a.paneShortcuts()
	wrap := ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Dynamic(func() s.Attr {
			if a.usesVibrancy() {
				return s.Attr{}
			}
			return s.Background(a.currentPalette().sidebar)
		}),
	)
	wrap.Children(func() {
		a.tabsView()
		a.stageAreaView()
	})
	type breadcrumbKey struct {
		doc    *document
		ver    uint64
		starts uint64
		defRev uint64
	}
	ui.Watch(func() breadcrumbKey {
		a.docsRevSig.Get()
		defRev := a.definition.revSig.Get()
		d := a.activeDocument()
		var ver, starts uint64
		if d != nil && d.editor != nil {
			ver = d.editor.Version()
		}
		if a.definition.pool != nil {
			starts = a.definition.pool.StartCount()
		}
		return breadcrumbKey{doc: d, ver: ver, starts: starts, defRev: defRev}
	}, func(cur breadcrumbKey, _ breadcrumbKey) {
		a.syncBreadcrumb(cur.doc)
	})
}

func (a *App) sidebarCollapsed() bool {
	return a.rootSig.Get() == "" || a.sidebarHiddenSig.Get()
}

func (a *App) islandLeftPad() float32 {
	if a.sidebarCollapsed() {
		return panelMargin
	}
	return panelGap
}

func (a *App) shellTheme() *ui.Theme {
	lk := a.currentLook()
	if a.usesVibrancy() {
		return lk.shellGlass
	}
	return lk.shell
}

// themedBox applies theme t to its subtree while keeping the wrapper element
// itself transparent over native macOS vibrancy, so t.Background stays opaque
// for tooltips, popovers, context menus, and controls.
func (a *App) themedBox(t func() *ui.Theme) ui.Element {
	return ui.Themed(t).Style(s.Dynamic(func() s.Attr {
		if a.usesVibrancy() {
			return s.Background(s.Transparent)
		}
		return s.Attr{}
	}))
}

// singleIslandContentView fills a single floating editor island.
func (a *App) singleIslandContentView(d *document) {
	if a.showsChange() {
		a.changeView()
		return
	}
	if a.showsCommit() {
		a.commitView()
		return
	}
	if d == nil {
		a.noFileView()
		return
	}
	a.pathBarView(d)
	a.scratchLanguageBarView(d)
	a.conflictView(d)
	ui.Box().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		a.documentView(d)
		a.floatingStatusHUD(d)
	})
}

// tabsView is the compact 42px Liquid Glass header aligned horizontally with
// the sidebar header: sidebar toggle (when collapsed), horizontal pill tabs
// while single-pane (each island owns its strip once split), and the
// contextual mode and split controls.
func (a *App) tabsView() {
	c := ui.Current()
	header := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(headerHeight),
		s.NoShrink(true),
		s.Gap(8),
		s.PaddingStart(func() float32 {
			if a.sidebarCollapsed() {
				return max(panelMargin, c.TitleBar().Get().Left+controlsGap)
			}
			return a.islandLeftPad()
		}),
		s.PaddingEnd(func() float32 {
			right := c.TitleBar().Get().Right
			if right > 0 {
				return max(panelMargin, right+controlsGap)
			}
			return panelMargin
		}),
		s.Align(s.Center),
	).DragWindow()
	header.Children(func() {
		ui.Show(func() bool {
			return a.rootSig.Get() != "" && a.sidebarHiddenSig.Get()
		}, a.showSidebarButtonView)
		ui.DynamicOn(func() struct {
			split  bool
			rootID uint64
		} {
			a.panes.treeRev.Get()
			return struct {
				split  bool
				rootID uint64
			}{split: a.panes.isSplit(), rootID: a.panes.ensure().id}
		}, func(st struct {
			split  bool
			rootID uint64
		}) {
			if st.split {
				ui.Show(func() bool { return a.panes.zoomedSig.Get() != 0 }, a.zoomedBadgeView)
				ui.Spacer()
				return
			}
			a.paneTabStrip(a.panes.ensure(), false)
		})
		a.stageRightControls()
	})
}

func (a *App) zoomedBadgeView() {
	hovered := ui.NewSignal(false)
	pill := ui.ButtonBase().Style(
		s.Height(chromeControlHeight-4),
		s.Padding(0, 10),
		s.Gap(5),
		s.Radius(radiusPill),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(func() s.Color {
			if hovered.Get() {
				return a.activeAccent().Alpha(0.22)
			}
			return a.activeAccent().Alpha(0.14)
		}),
	).Role(ui.RoleButton).Label(locales.MenuRestorePane()).Tooltip(locales.MenuRestorePane()).
		OnHover(hovered.Set).OnClick(a.toggleZoomPane)
	pill.Children(func() {
		chromeIconBound(symRestorePane, 11, a.activeAccent)
		ui.Text(locales.PaneZoomedBadge()).Style(s.FontSize(smallFontSize-1), s.FontWeight(500), s.TextColor(a.activeAccent))
	})
}

func (a *App) navCapsuleButton(ico chromeIcon, label string, enabledFn func() bool, onClick func()) {
	hovered := ui.NewSignal(false)
	btn := ui.ButtonBase().Style(
		s.Width(22), s.Height(22),
		s.Align(s.Center), s.Justify(s.Center),
		s.Radius(11),
		ui.Animate(motionMicro),
		s.Dynamic(func() s.Attr {
			if enabledFn() && hovered.Get() {
				return s.Background(a.currentPalette().glassHover)
			}
			return s.Attr{}
		}),
	).Role(ui.RoleButton).Label(label).Tooltip(label).Disabled(func() bool { return !enabledFn() }).
		OnHover(hovered.Set).OnClick(func() {
		if enabledFn() {
			onClick()
		}
	})
	btn.Children(func() {
		chromeIconBound(ico, 12, func() s.Color {
			colors := a.currentPalette()
			switch {
			case !enabledFn():
				return colors.muted.Alpha(0.50)
			case hovered.Get():
				return colors.text
			default:
				return colors.muted
			}
		})
	})
}

func (a *App) stageRightControls() {
	ui.Show(func() bool {
		a.sidebarTabSig.Get()
		a.rootSig.Get()
		a.review.revSig.Get()
		return a.showsGitWorkspace()
	}, func() {
		a.modePillSwitcher(a.review.sectionSig, a.setGitSection, []modeOption{
			{value: gitSectionHistory, label: locales.GitSectionHistory()},
			{value: gitSectionChanges, label: locales.GitSectionChanges()},
		})
		a.sidebarGlassIconButton(symRefresh, locales.GitRefresh(), a.refreshGitAll)
	})
	ui.Show(func() bool {
		a.sidebarTabSig.Get()
		a.rootSig.Get()
		a.review.revSig.Get()
		a.review.selectedSig.Get()
		a.history.revSig.Get()
		a.history.selectedSig.Get()
		return !a.showsGitWorkspace() && !a.showsChange() && !a.showsCommit()
	}, func() {
		ui.DynamicOn(func() string {
			a.docsRevSig.Get()
			d := a.activeDocument()
			if d == nil {
				return ""
			}
			switch {
			case d.isMarkdown():
				return "md:" + d.path
			case d.isSVG():
				return "svg:" + d.path
			case d.isHTML():
				return "html:" + d.path
			default:
				return ""
			}
		}, func(kind string) {
			d := a.activeDocument()
			if d == nil || kind == "" {
				return
			}
			switch {
			case d.isMarkdown():
				a.markdownModeCapsule(d)
			case d.isSVG():
				a.svgModeCapsule(d)
			case d.isHTML():
				a.htmlBrowserCapsule(d)
			}
		})
		a.splitButtonsView()
	})
	ui.Show(a.sidebarCollapsed, func() {
		a.sidebarGlassIconButton(symSettings, locales.SettingsTitle(), a.showSettings)
	})
}

func (a *App) markdownModeCapsule(d *document) {
	a.modePillSwitcher(d.markdownViewSig, d.setMarkdownView, []modeOption{
		{value: markdownPreview, label: locales.MarkdownPreview()},
		{value: markdownSplit, label: locales.MarkdownSplit()},
		{value: markdownSource, label: locales.MarkdownEdit()},
	})
}

func (a *App) svgModeCapsule(d *document) {
	a.modePillSwitcher(d.markdownViewSig, d.setMarkdownView, []modeOption{
		{value: markdownPreview, label: locales.MarkdownPreview()},
		{value: markdownSource, label: locales.MarkdownSource()},
	})
}

func (a *App) htmlBrowserCapsule(d *document) {
	label := locales.OpenInBrowser()
	tip := label
	if key := openInBrowserKeys.binding(a.settings).label(); key != "" {
		tip = label + "  " + key
	}
	hovered := ui.NewSignal(false)
	tintFn := func() s.Color {
		if hovered.Get() {
			return a.currentPalette().text
		}
		return a.vibrancyInk(false)
	}
	btn := ui.ButtonBase().Style(
		s.Height(chromeControlHeight),
		s.Padding(0, 11),
		s.Gap(5),
		s.Radius(radiusPill),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(s.Transparent),
		ui.Animate(motionMicro),
		s.Dynamic(func() s.Attr { return a.glassWellAttr(hovered.Get()) }),
	).Role(ui.RoleButton).Label(label).Tooltip(tip).
		OnHover(hovered.Set).OnClick(func() { a.openDocumentInBrowser(d) })
	btn.Children(func() {
		chromeIconBound(symBrowser, 13, tintFn)
		ui.Text(locales.OpenInBrowserShort()).Style(s.FontSize(smallFontSize), s.FontWeight(500), s.TextColor(tintFn))
	})
}

type modeOption struct {
	value int
	label string
}

func (a *App) modePillSwitcher(current *ui.Signal[int], set func(int), options []modeOption) {
	a.sidebarGlassCapsule(func() {
		for _, opt := range options {
			hovered := ui.NewSignal(false)
			activeFn := func() bool { return current.Get() == opt.value }
			btn := ui.ButtonBase().Key(opt.label).Style(
				s.Height(chromeControlHeight-6),
				s.Padding(0, 9),
				s.Radius((chromeControlHeight-6)/2),
				s.Align(s.Center),
				s.Justify(s.Center),
				ui.Animate(motionMicro),
				s.Dynamic(func() s.Attr {
					switch {
					case activeFn():
						return a.activePillAttr()
					case hovered.Get():
						return s.Background(a.currentPalette().glassHover)
					default:
						return s.Attr{}
					}
				}),
			).Role(ui.RoleButton).Label(opt.label).OnHover(hovered.Set).OnClick(func() {
				set(opt.value)
			})
			btn.Children(func() {
				ui.Text(opt.label).Style(
					s.FontSize(smallFontSize),
					s.FontWeight(func() s.Weight {
						if activeFn() {
							return 500
						}
						return 400
					}),
					s.TextColor(func() s.Color {
						switch {
						case activeFn():
							return a.activeAccent()
						case hovered.Get():
							return a.currentPalette().text
						default:
							return a.vibrancyInk(false)
						}
					}),
				)
			})
		}
	})
}

// tabCloseView shows the unsaved mark of a tab until the pointer comes to
// the tab, and then its close button.
func (a *App) tabCloseView(d *document, showCloseFn func() bool, onClose func()) {
	hovered := ui.NewSignal(false)
	button := ui.Box().Style(
		s.Width(18), s.Height(18),
		s.Align(s.Center), s.Justify(s.Center),
		s.Radius(radiusSmall),
		hoverBg(func() s.Color { return a.currentPalette().glassSelected }),
	).Label(func() string { return locales.ClosePath(d.pathSig.Get()) }).OnHover(hovered.Set).OnClick(onClose)
	button.Children(func() {
		showDot := func() bool {
			if d.editor == nil {
				return false
			}
			d.editor.Version()
			return d.modified() && !hovered.Get()
		}
		ui.Show(showDot, func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(a.activeAccent))
		}, func() {
			ui.Show(showCloseFn, func() {
				chromeIconBound(symClose, 10, func() s.Color { return a.currentPalette().muted })
			})
		})
	})
}

// fitsInView reports whether every line of an editor shows at once, as
// laid out in the last frame.
func fitsInView(state *editor.State) bool {
	viewport := state.ViewportHeight()
	return viewport > 0 && state.LineTop(state.Buffer.LineCount()) <= viewport
}

// pathCrumbsView shows a file's path, its folders quieter than its name.
func (a *App) pathCrumbsView(relPath string) {
	ui.Row().Style(s.MinWidth(0), s.Overflow(s.ClipX), s.Gap(5), s.Align(s.Center)).Children(func() {
		for {
			part, rest, folder := strings.Cut(relPath, "/")
			text := ui.Text(part).Style(s.FontSize(smallFontSize), s.MinWidth(0), s.MaxLines(1))
			if !folder {
				text.Style(s.FontWeight(500))
				break
			}
			text.Style(s.TextColor(func() s.Color { return a.currentPalette().muted }))
			ui.Text("›").Style(s.FontSize(smallFontSize), s.TextColor(func() s.Color { return a.currentPalette().muted }))
			relPath = rest
		}
	})
}

// pathBarView shows the contextual breadcrumb ribbon and document actions.
func (a *App) pathBarView(d *document) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(pathBarHeight),
		s.NoShrink(true),
		s.Gap(5),
		s.Padding(0, 12, 0, 14),
		s.Align(s.Center),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Show(func() bool {
				a.panes.treeRev.Get()
				return a.panes.isSplit()
			}, func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true), s.Background(a.activeAccent)).AccessHidden(true)
			})
			ui.DynamicOn(d.pathSig.Get, func(p string) {
				if d.outsideWorkspace() || d.untitled || a.root == "" {
					a.pathCrumbsView(d.displayPath())
				} else {
					a.pathLinksView(p)
				}
			})
			a.symbolCrumbsView(d)
		})
		ui.Row().Style(s.NoShrink(true), s.Gap(4), s.Align(s.Center)).Children(func() {
			if d.external {
				ui.Text(locales.ReadOnly()).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.Padding(2, 7),
					s.Radius(radiusPill),
					s.Background(func() s.Color { return a.currentPalette().elevated }),
				)
			}
			if d.isMarkdown() {
				a.markdownTOCButton(d)
			} else if d.editor != nil {
				ui.Show(func() bool {
					return !d.isSVG() || d.markdownViewSig.Get() != markdownPreview
				}, func() {
					a.pathBarButton(symOutline, locales.GoToSymbol(), func() bool { return false }, a.showOutline)
				})
			}
			a.inlineDiffTogglePill(d)
			a.gitButtonsView(d)
		})
	})
}

// bannerView shows a message tinted with color, with actions at its end.
func (a *App) bannerView(message string, colorFn func() s.Color, actions func()) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Gap(8),
		s.Padding(7, 14),
		s.Align(s.Center),
		s.Background(func() s.Color { return colorFn().Alpha(0.1) }),
	).Children(func() {
		ui.Text(message).Style(s.TextColor(colorFn), s.Grow(1), s.Shrink(1))
		actions()
	})
}

// conflictView asks which version wins when the file on disk disagrees with
// the document.
func (a *App) conflictView(d *document) {
	ui.DynamicOn(d.conflictSig.Get, func(kind conflict) {
		if kind == conflictNone {
			return
		}
		message, keep, drop := conflictWording(kind)
		a.bannerView(message, func() s.Color { return a.currentPalette().warning }, func() {
			ui.Button(drop).OnClick(func() { a.useDisk(d) })
			if d.editor == nil {
				return
			}
			ui.PrimaryButton(keep).OnClick(func() { a.keepMine(d) })
		})
	})
}

func conflictWording(kind conflict) (message string, keep string, drop string) {
	if kind == conflictRemoved {
		return locales.ConflictRemoved(), locales.RestoreFile(), locales.CloseTab()
	}
	return locales.ConflictChanged(), locales.KeepMine(), locales.UseDiskVersion()
}

// activePreviewScroll returns the ScrollState owned by the focused pane's
// active tab for d so every pane keeps an independent handle and position.
func (a *App) activePreviewScroll(d *document) *ui.ScrollState {
	if tab := a.focusedPane().activeTab(); tab != nil && tab.doc == d && tab.previewScroll != nil {
		return tab.previewScroll
	}
	return d.previewScroll
}

// documentView shows the active document in the focused pane.
func (a *App) documentView(d *document) {
	ui.Effect(func() {
		a.review.readGenSig.Get()
		d.pathSig.Get()
		a.followLineBaseline(d)
	})
	ui.Effect(func() {
		if d.editor != nil {
			d.editor.Version()
		}
		a.definition.revSig.Get()
		a.syncDiagnostics(d)
	})
	ui.Effect(func() {
		d.inlineDiffSig.Get()
		d.diffBaseSig.Get()
		a.settingsSig.Get()
		if d.editor == nil {
			return
		}
		d.editor.Version()
		a.syncInlineDiffBlocks(d)
	})
	ui.DynamicOn(d.markdownViewSig.Get, func(mode int) {
		switch {
		case d.isRasterImage():
			a.forgetCaretWord()
			a.rasterImageView(d)
		case d.isSVG() && mode == markdownPreview:
			a.forgetCaretWord()
			a.svgImageView(d)
		case d.isMarkdown() && mode == markdownPreview:
			a.forgetCaretWord()
			a.markdownRenderedPane(d, a.activePreviewScroll(d))
		case d.isMarkdown() && mode == markdownSplit:
			a.markdownSplitView(d)
		default:
			if d.editor == nil {
				return
			}
			ui.Effect(func() {
				a.currentLook()
				d.editor.Version()
				d.editor.Selections()
				a.markCaretWord(d.editor)
			})
			el := a.codeView(d.editor, &d.focusEl)
			a.watchPendingScroll(el, d.editor, &d.scrollPending, &d.restoredScroll)
		}
	})
}

func (a *App) watchPendingScroll(el ui.Element, state *editor.State, pending *bool, target *float64) {
	if !*pending || state == nil {
		return
	}
	apply := func() {
		if *pending && state != nil && state.ViewportHeight() > 0 {
			state.SetScrollY(*target)
			*pending = false
		}
	}
	if state.ViewportHeight() > 0 {
		apply()
		return
	}
	scheduled := false
	ui.Watch(func() float32 {
		return el.Size().Get().Height
	}, func(h float32, _ float32) {
		if h <= 0 || !*pending {
			return
		}
		if state.ViewportHeight() > 0 {
			apply()
			return
		}
		if !scheduled {
			scheduled = true
			ui.Current().After(0, apply)
		}
	})
}

// markdownRenderedPane renders Markdown with a soft macOS top scroll edge.
func (a *App) markdownRenderedPane(d *document, previewScroll *ui.ScrollState) {
	ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
		ui.ScrollView().TrackScroll(previewScroll).Style(
			s.Width(s.Fill), s.Height(s.Fill),
			s.Padding(readingPadTop, readingPadSide, 56, readingPadSide),
			s.Align(s.Center),
		).Children(func() {
			ui.DynamicOn(func() *markdown.Theme { return a.currentLook().markdown }, func(theme *markdown.Theme) {
				d.markdownOptions.Theme = theme
				a.markdownPreviewView(d, func(body func() string) ui.Element {
					el := markdown.View(body, d.markdownOptions)
					d.mdView = el
					return el.Element
				})
			})
		})
		a.scrollEdgeTop(20)
	})
}

// markdownSplitIslandsView floats Markdown source and live rendered preview as
// two independent rounded islands separated by a translucent glass channel.
func (a *App) markdownSplitIslandsView(d *document) {
	a.themedBox(a.shellTheme).Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.SplitPercent(d.markdownSplitSig, func() {
			a.themedBox(func() *ui.Theme { return a.currentLook().theme }).Style(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Padding(func() s.Edges {
					return s.Pad(islandTopGap, splitIslandHalfGap, panelMargin, a.islandLeftPad())
				}),
			).Children(func() {
				a.islandView(func() bool { return false }, func() {
					ui.Effect(func() {
						a.review.readGenSig.Get()
						d.pathSig.Get()
						a.followLineBaseline(d)
					})
					ui.Effect(func() {
						if d.editor != nil {
							d.editor.Version()
						}
						a.definition.revSig.Get()
						a.syncDiagnostics(d)
					})
					ui.Effect(func() {
						d.inlineDiffSig.Get()
						d.diffBaseSig.Get()
						a.settingsSig.Get()
						if d.editor == nil {
							return
						}
						d.editor.Version()
						a.syncInlineDiffBlocks(d)
					})
					a.pathBarView(d)
					a.conflictView(d)
					ui.Box().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
						ui.Effect(func() {
							a.currentLook()
							d.editor.Version()
							d.editor.Selections()
							a.markCaretWord(d.editor)
						})
						el := a.codeView(d.editor, &d.focusEl)
						a.watchPendingScroll(el, d.editor, &d.scrollPending, &d.restoredScroll)
						a.floatingStatusHUD(d)
					})
				})
			})
		}, func() {
			a.themedBox(func() *ui.Theme { return a.currentLook().theme }).Style(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Padding(islandTopGap, panelMargin, panelMargin, splitIslandHalfGap),
			).Children(func() {
				a.islandView(func() bool { return false }, func() {
					a.markdownPreviewHeaderView(d)
					ui.Box().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
						a.markdownRenderedPane(d, a.activePreviewScroll(d))
						a.otherStatusView(d, func() bool { return true })
					})
				})
			})
		}).Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

func (a *App) markdownPreviewHeaderView(d *document) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(pathBarHeight),
		s.NoShrink(true),
		s.Gap(6),
		s.Padding(0, 12, 0, 14),
		s.Align(s.Center),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		chromeIconBound(symBook, 12, func() s.Color { return a.currentPalette().muted })
		ui.Text(func() string { return d.name() }).Style(
			s.FontSize(smallFontSize), s.FontWeight(500),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.MaxLines(1), s.Shrink(1),
		)
	})
}

// markdownSplitView shows Markdown source on the left and live rendered preview on the right.
func (a *App) markdownSplitView(d *document) {
	ui.SplitPercent(d.markdownSplitSig, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Effect(func() {
				a.currentLook()
				d.editor.Version()
				d.editor.Selections()
				a.markCaretWord(d.editor)
			})
			el := a.codeView(d.editor, &d.focusEl)
			a.watchPendingScroll(el, d.editor, &d.scrollPending, &d.restoredScroll)
		})
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.markdownRenderedPane(d, a.activePreviewScroll(d))
		})
	}).Style(s.Grow(1), s.Width(s.Fill))
}

// codeView shows an editor with the current settings, optional minimap, and Liquid Glass overlays.
func (a *App) codeView(state *editor.State, focusEl *ui.Element) ui.Element {
	a.attachEditorOverlays(state)
	a.applyEditorSettings(state)
	state.NoScrollPastEnd = fitsInView(state)
	var el ui.Element
	ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
		el = editor.View(state).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(s.Fill))
		if focusEl != nil {
			el.Ref(focusEl)
		}
		if d := a.documentOfEditor(state); d != nil && d.focusPending {
			d.focusPending = false
			el.AutoFocus()
		}
		ui.Show(func() bool { return a.settingsSig.Get().Minimap }, func() {
			editor.Minimap(state).Style(s.Width(76), s.Height(s.Fill), s.NoShrink(true))
		})
	})
	ui.Effect(func() {
		a.settingsSig.Get()
		state.Theme = a.currentLook().code
		a.applyEditorSettings(state)
		state.NoScrollPastEnd = fitsInView(state)
		state.Refresh()
	})
	return el
}

func (a *App) documentOfEditor(state *editor.State) *document {
	for _, d := range a.documents {
		if d.editor == state {
			return d
		}
	}
	return nil
}

// floatingStatusHUD replaces the full-width bottom status bar with a quiet
// frosted glass Micro-HUD pill anchored to the bottom-right of the sheet.
func (a *App) floatingStatusHUD(d *document) {
	ui.Row().Style(
		s.Position(s.Absolute),
		s.Right(14),
		s.Bottom(12),
		s.Height(statusBarHeight),
		s.NoShrink(true),
		s.Gap(8),
		s.Padding(0, 12),
		s.Align(s.Center),
		s.Dynamic(a.floatingHUDAttr),
	).MaterialFunc(a.floatingHUDMaterial).Children(func() {
		a.statusHUDContents(d)
	})
}

func (a *App) statusHUDContents(d *document) {
	item := func(textFn func() string) {
		ui.Text(textFn).Style(s.FontSize(smallFontSize-1), s.TextColor(func() s.Color { return a.currentPalette().muted }))
	}
	imageModeFn := func() bool {
		return d.isRasterImage() || (d.isSVG() && d.markdownViewSig.Get() == markdownPreview)
	}
	ui.Show(imageModeFn, func() {
		a.statusGitPill()
		item(func() string {
			d.imageRevSig.Get()
			if d.isSVG() && d.editor != nil {
				d.editor.Version()
				_, _ = d.svgPicture()
			}
			if d.image == nil {
				return ""
			}
			return d.image.status()
		})
	}, func() {
		if d.editor == nil {
			return
		}
		modifiedFn := func() bool {
			d.editor.Version()
			return d.modified()
		}
		ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Box().Style(
				s.Width(6), s.Height(6), s.Radius(3),
				s.Background(func() s.Color {
					if modifiedFn() {
						return a.currentPalette().warning
					}
					return a.currentPalette().added
				}),
			)
			item(func() string {
				if modifiedFn() {
					return locales.StatusEdited()
				}
				return locales.StatusSaved()
			})
		})
		a.statusGitPill()
		a.statusLSPPill(d)
		ui.Show(func() bool {
			a.definition.revSig.Get()
			return a.definition.pending
		}, func() {
			item(locales.FindingDefinition)
		})
		posBtn := ui.ButtonBase().Style(
			s.Height(20), s.Padding(0, 6), s.Radius(radiusPill),
			s.Align(s.Center), s.Justify(s.Center),
			hoverBg(func() s.Color { return a.currentPalette().glassHover }),
		).Role(ui.RoleButton).Label(locales.MenuGoToLine()).OnClick(a.showGoToLine)
		posBtn.Children(func() {
			item(func() string {
				pos := d.editor.CursorPos()
				return locales.CursorPosition(pos.Line+1, pos.Col+1)
			})
		})
		item(func() string {
			d.editor.Version()
			return locales.LineCount(d.editor.Buffer.LineCount())
		})
		a.statusWrapPill()
		a.statusLanguagePill(d)
	})
}

func (a *App) statusGitPill() {
	showFn := func() bool {
		a.review.revSig.Get()
		return a.inGit() && a.review.head.Branch != ""
	}
	ui.Show(showFn, func() {
		branchFn := func() string {
			a.review.revSig.Get()
			return a.review.head.Branch
		}
		pill := ui.ButtonBase().Style(
			s.Height(20), s.Padding(0, 7), s.Gap(4),
			s.Radius(radiusPill), s.NoShrink(true), s.Align(s.Center),
			hoverBg(func() s.Color { return a.currentPalette().glassHover }),
		).Role(ui.RoleButton).Label(branchFn).Tooltip(locales.MenuShowChanges()).OnClick(a.showChanges)
		pill.Children(func() {
			chromeIconBound(symGit, 11, func() s.Color { return a.currentPalette().muted })
			ui.Text(branchFn).Style(s.FontSize(smallFontSize-1), s.TextColor(func() s.Color { return a.currentPalette().muted }), s.MaxLines(1))
			ui.Show(func() bool { return a.review.unreadSig.Get() > 0 }, func() {
				ui.Text(func() string {
					return "· " + locales.UnreadChangesCount(a.review.unreadSig.Get())
				}).Style(s.FontSize(smallFontSize-1), s.FontWeight(500), s.TextColor(a.activeAccent), s.MaxLines(1))
			})
		})
	})
}

func (a *App) statusWrapPill() {
	hovered := ui.NewSignal(false)
	wrapFn := func() bool { return a.settingsSig.Get().WordWrap }
	pill := ui.ButtonBase().Style(
		s.Height(20), s.Padding(0, 7), s.Gap(3),
		s.Radius(radiusPill), s.NoShrink(true), s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			switch {
			case wrapFn():
				return s.Background(a.currentPalette().accent.Alpha(0.12))
			case hovered.Get():
				return s.Background(a.currentPalette().glassHover)
			default:
				return s.Attr{}
			}
		}),
	).Role(ui.RoleButton).Label(locales.SettingWrap()).Tooltip(locales.SettingWrap()).
		OnHover(hovered.Set).OnClick(func() {
		next := a.settings
		next.WordWrap = !next.WordWrap
		a.updateSettings(next)
	})
	tintFn := func() s.Color {
		switch {
		case wrapFn():
			return a.activeAccent()
		case hovered.Get():
			return a.currentPalette().text
		default:
			return a.currentPalette().muted
		}
	}
	pill.Children(func() {
		chromeIconBound(symWrap, 11, tintFn)
		ui.Text(locales.WordWrapShort()).Style(s.FontSize(smallFontSize-1), s.TextColor(tintFn))
	})
}

func (a *App) closeTabAlert() {
	ui.AlertDialog(
		a.askCloseTabSig,
		func() string {
			if a.closingDocument == nil {
				return ""
			}
			return locales.SaveChangesTo(a.closingDocument.name())
		},
		locales.UnsavedDetail(),
		ui.AlertButton{Label: locales.Cancel(), OnClick: func() {
			a.askCloseTab = false
			a.closingDocument = nil
			a.pendingClose = nil
		}},
		ui.AlertButton{Label: locales.DontSave(), Destructive: true, OnClick: func() {
			a.askCloseTab = false
			d := a.closingDocument
			a.closingDocument = nil
			if d != nil {
				a.closeTab(d)
			}
			a.continuePendingClose()
		}},
		ui.AlertButton{Label: locales.Save(), OnClick: func() {
			a.askCloseTab = false
			d := a.closingDocument
			a.closingDocument = nil
			if d == nil {
				return
			}
			if d.untitled {
				a.promptSaveUntitled(d, true)
				return
			}
			if err := a.save(d); err != nil {
				a.setNotice(saveFailure(d.name(), err))
				a.pendingClose = nil
				return
			}
			a.closeTab(d)
			a.continuePendingClose()
		}},
	)
	ui.Watch(a.askCloseTabSig.Get, func(open bool, _ bool) {
		a.askCloseTab = open
		if !open && a.closingDocument != nil {
			a.closingDocument = nil
			a.pendingClose = nil
		}
	})
}

func (a *App) closeWindowAlert() {
	ui.AlertDialog(
		a.askCloseWindowSig,
		locales.SaveBeforeClosing(),
		locales.UnsavedDetail(),
		ui.AlertButton{Label: locales.Cancel(), OnClick: func() { a.askCloseWindow = false }},
		ui.AlertButton{Label: locales.DontSave(), Destructive: true, OnClick: func() {
			a.askCloseWindow = false
			a.confirmCloseWindow()
		}},
		ui.AlertButton{Label: locales.SaveAll(), OnClick: func() {
			a.askCloseWindow = false
			if a.saveAll() {
				a.confirmCloseWindow()
			}
		}},
	)
	ui.Watch(a.askCloseWindowSig.Get, func(open bool, _ bool) {
		a.askCloseWindow = open
	})
}
