package app

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/locales"
)

const (
	initialSplitPercent float32 = 50
	// otherPaneTextAlpha quiets the path of the pane without the keyboard.
	otherPaneTextAlpha float32 = 0.72
	// paneStripHeight is the autonomous tab strip at the top of each island
	// while the editor is split.
	paneStripHeight float32 = 32
	paneTabHeight   float32 = 24
	// dropEdgeBand is how much of an island, from each edge, turns a dragged
	// tab or file into a new split rather than a drop into the island.
	dropEdgeBand float32 = 0.28
)

// twinEditor returns an editor of the same buffer at the same caret, for a
// second pane on one document. It answers no hovers or definitions while it
// is not the focused pane's: adoptEditor gives it those of the document.
func twinEditor(state *editor.State) *editor.State {
	twin := &editor.State{Buffer: state.Buffer, Label: state.Label, LineHeight: state.LineHeight, ReadOnly: state.ReadOnly, DiffBase: state.DiffBase}
	twin.SetSelections(state.Selections()...)
	return twin
}

// adoptEditor makes state the editor of d, with the actions and the change
// bars of the editor it replaces, which keeps none of them.
func adoptEditor(d *document, state *editor.State) {
	previous := d.editor
	if previous == state {
		return
	}
	state.OnDefinition, previous.OnDefinition = previous.OnDefinition, nil
	state.OnHover, previous.OnHover = previous.OnHover, nil
	state.OnCompletion, previous.OnCompletion = previous.OnCompletion, nil
	state.ContextMenu, previous.ContextMenu = previous.ContextMenu, nil
	state.DiffBase = previous.DiffBase
	d.editor = state
}

// paneEdges tells which sides of an island touch the edge of the stage area
// rather than another island.
type paneEdges struct{ top, left, bottom, right bool }

var allPaneEdges = paneEdges{top: true, left: true, bottom: true, right: true}

// panePadding returns the room around an island: the stage margin along the
// edges of the area and half of the glass channel along each neighbor.
func (a *App) panePadding(e paneEdges) (top, right, bottom, left float32) {
	top, right, bottom, left = splitIslandHalfGap, splitIslandHalfGap, splitIslandHalfGap, splitIslandHalfGap
	if e.top {
		top = 2
	}
	if e.right {
		right = panelMargin
	}
	if e.bottom {
		bottom = panelMargin
	}
	if e.left {
		left = a.islandLeftPad()
	}
	return
}

func (a *App) wirePaneDrop(island ui.Element, leaf *paneNode) {
	island.OnDragOver(func(_ paneDropPayload, over bool) {
		if !over {
			leaf.setDropZone(dropNone)
		}
	}).OnDragMove(func(_ paneDropPayload, at ui.Point) {
		bounds := island.Bounds()
		leaf.bounds = bounds
		leaf.setDropZone(zoneAt(at.X, at.Y, bounds.W, bounds.H))
	}).OnDrop(func(payload paneDropPayload, at ui.Point) {
		bounds := island.Bounds()
		leaf.bounds = bounds
		targetZone := zoneAt(at.X, at.Y, bounds.W, bounds.H)
		if targetZone == dropNone {
			targetZone = leaf.dropZone
		}
		if targetZone == dropNone {
			targetZone = dropCenter
		}
		leaf.setDropZone(dropNone)
		switch {
		case payload.doc != nil:
			a.moveTabToDrop(payload.sourcePaneID, payload.doc, leaf.id, targetZone)
		case payload.relPath != "":
			a.dropFileOnPane(payload.relPath, leaf.id, targetZone)
		}
	})
}

// singleIsland frames one floating island with the stage margins and accepts
// tab or file drops along its edges to split directly from single-pane mode.
func (a *App) singleIsland(content func()) {
	leaf := a.panes.ensure()
	ui.Column().Style(
		s.Grow(1),
		s.Width(s.Fill),
		s.Padding(func() s.Edges {
			return s.Pad(islandTopGap, panelMargin, panelMargin, a.islandLeftPad())
		}),
	).Children(func() {
		island := a.islandShell(func() bool { return false })
		a.wirePaneDrop(island, leaf)
		island.Children(func() {
			content()
			a.dropOverlayFor(leaf)
		})
		ui.Effect(func() {
			island.Size().Get()
			leaf.bounds = island.Bounds()
		})
	})
}

type stageLayoutKey struct {
	gitWorkspace bool
	change       bool
	commit       bool
	split        bool
	treeRev      uint64
	mdSplit      bool
	activePath   string
}

// stageAreaView lays out the stage under the header: one floating island, or
// the tree of independent islands with glass channels between them.
func (a *App) stageAreaView() {
	keyFn := func() stageLayoutKey {
		a.docsRevSig.Get()
		a.sidebarTabSig.Get()
		a.rootSig.Get()
		a.review.revSig.Get()
		a.review.selectedSig.Get()
		a.history.revSig.Get()
		a.history.selectedSig.Get()
		treeRev := a.panes.treeRev.Get()
		k := stageLayoutKey{
			gitWorkspace: a.showsGitWorkspace(),
			change:       a.showsChange(),
			commit:       a.showsCommit(),
			split:        a.panes.isSplit(),
			treeRev:      treeRev,
		}
		if !k.gitWorkspace && !k.change && !k.commit && !k.split {
			if d := a.activeDocument(); d != nil {
				if d.markdownViewSig != nil {
					d.markdownViewSig.Get()
				}
				k.activePath = d.path
				k.mdSplit = d.showsMarkdownSplit()
			}
		}
		return k
	}
	ui.DynamicOn(keyFn, func(k stageLayoutKey) {
		if k.gitWorkspace {
			a.singleIsland(a.gitStageView)
			return
		}
		d := a.activeDocument()
		if k.change || k.commit {
			a.singleIsland(func() { a.singleIslandContentView(d) })
			return
		}
		if !k.split {
			if d != nil && k.mdSplit {
				a.markdownSplitIslandsView(d)
				return
			}
			a.singleIsland(func() { a.singleIslandContentView(d) })
			return
		}
		if leaf := a.panes.findLeaf(a.panes.zoomed); leaf != nil {
			a.paneTreeView(leaf, allPaneEdges)
			return
		}
		a.paneTreeView(a.panes.root, allPaneEdges)
	})
}

// paneTreeView builds a node of the pane tree: a split of two nodes, or an
// island with its own tab strip.
func (a *App) paneTreeView(n *paneNode, e paneEdges) {
	if n == nil {
		return
	}
	n.initSignals()
	if n.isLeaf() {
		a.themedBox(func() *ui.Theme { return a.currentLook().theme }).Key(n.id).Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Padding(func() s.Edges {
				top, right, bottom, left := a.panePadding(e)
				return s.Pad(top, right, bottom, left)
			}),
		).Children(func() {
			a.paneIsland(n)
		})
		return
	}
	firstEdges, secondEdges := e, e
	if n.axis == axisVertical {
		firstEdges.bottom, secondEdges.top = false, false
	} else {
		firstEdges.right, secondEdges.left = false, false
	}
	a.themedBox(a.shellTheme).Key(n.id).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		first := func() { a.paneTreeView(n.first, firstEdges) }
		second := func() { a.paneTreeView(n.second, secondEdges) }
		if n.axis == axisVertical {
			ui.SplitVerticalPercent(n.percentSig, first, second).Reset(initialSplitPercent).Style(s.Width(s.Fill), s.Height(s.Fill))
			return
		}
		ui.SplitPercent(n.percentSig, first, second).Reset(initialSplitPercent).Style(s.Width(s.Fill), s.Height(s.Fill))
	})
}

// zoneAt returns where in an island of w by h a pointer at (x, y) would drop.
func zoneAt(x, y, w, h float32) dropZone {
	if w <= 0 || h <= 0 {
		return dropCenter
	}
	left, right, top, bottom := x/w, 1-x/w, y/h, 1-y/h
	nearest := min(left, right, top, bottom)
	if nearest > dropEdgeBand {
		return dropCenter
	}
	switch nearest {
	case left:
		return dropLeft
	case right:
		return dropRight
	case top:
		return dropTop
	default:
		return dropBottom
	}
}

func (a *App) dropOverlayFor(leaf *paneNode) {
	ui.Show(func() bool { return leaf.dropZoneSig.Get() != dropNone }, func() {
		ui.Box().Style(
			s.Position(s.Absolute),
			s.Radius(radiusCard-4),
			s.Background(func() s.Color { return a.currentPalette().accent.Alpha(0.16) }),
			s.BorderWidth(2),
			s.BorderColor(func() s.Color { return a.currentPalette().accent.Alpha(0.7) }),
			s.Dynamic(func() s.Attr {
				switch leaf.dropZoneSig.Get() {
				case dropLeft:
					return s.Of(s.Top(4), s.Left(4), s.Bottom(4), s.Width(s.Percent(48)))
				case dropRight:
					return s.Of(s.Top(4), s.Right(4), s.Bottom(4), s.Width(s.Percent(48)))
				case dropTop:
					return s.Of(s.Top(4), s.Left(4), s.Right(4), s.Height(s.Percent(48)))
				case dropBottom:
					return s.Of(s.Bottom(4), s.Left(4), s.Right(4), s.Height(s.Percent(48)))
				default:
					return s.Of(s.Top(4), s.Left(4), s.Right(4), s.Bottom(4))
				}
			}),
		).PassThrough(true)
	})
}

// paneIsland builds one autonomous island: its tab strip, and its document.
func (a *App) paneIsland(leaf *paneNode) {
	isFocused := func() bool { return a.panes.focusedSig.Get() == leaf.id }
	island := a.islandShell(isFocused)
	a.wirePaneDrop(island, leaf)
	island.OnPressInside(func() {
		if a.panes.focused != leaf.id {
			a.focusPane(leaf.id)
		}
	})
	island.Children(func() {
		a.paneHeaderView(leaf)
		a.paneBodyView(leaf)
		a.dropOverlayFor(leaf)
	})
	ui.Effect(func() {
		island.Size().Get()
		leaf.bounds = island.Bounds()
	})
}

// paneHeaderView is the island's own tab strip, with a button closing the pane.
func (a *App) paneHeaderView(leaf *paneNode) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(paneStripHeight),
		s.NoShrink(true),
		s.Padding(0, 6, 0, 8),
		s.Gap(4),
		s.Align(s.Center),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		a.paneTabStrip(leaf, true)
		hovered := ui.NewSignal(false)
		btn := ui.ButtonBase().Style(
			s.Width(24), s.Height(24),
			s.Align(s.Center), s.Justify(s.Center),
			s.Radius(radiusSmall),
			s.NoShrink(true),
			hoverBg(func() s.Color { return a.currentPalette().glassHover }),
		).Role(ui.RoleButton).Label(locales.MenuClosePane()).Tooltip(locales.MenuClosePane()).
			OnHover(hovered.Set).OnClick(func() {
			a.closePane(leaf.id)
		})
		btn.Children(func() {
			chromeIconBound(symClose, 11, func() s.Color {
				if hovered.Get() {
					return a.currentPalette().text
				}
				return a.currentPalette().muted
			})
		})
	})
}

// paneTabStrip builds the tabs of a pane, with an overflow menu for those that
// do not fit.
func (a *App) paneTabStrip(leaf *paneNode, inIsland bool) {
	leaf.initSignals()
	strip := ui.Row().Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Gap(3), s.Align(s.Center))
	visibleMemo := ui.NewMemoFunc(func() []int {
		leaf.tabsRev.Get()
		active := leaf.activeSig.Get()
		width := strip.Size().Get().Width
		if width > 0 {
			leaf.tabBarW = width
		} else {
			width = leaf.tabBarW
		}
		return visibleTabIndices(width, len(leaf.tabs), active)
	}, nil)
	strip.Children(func() {
		ui.For(visibleMemo, func(i int) string {
			if i >= 0 && i < len(leaf.tabs) {
				return leaf.tabs[i].doc.path
			}
			return fmt.Sprintf("missing-%d", i)
		}, func(i int) {
			a.tabViewIn(leaf, i, inIsland)
		})
		ui.Show(func() bool {
			leaf.tabsRev.Get()
			return len(leaf.tabs) > len(visibleMemo.Get())
		}, func() {
			a.tabsOverflowButton(leaf, func() int {
				leaf.tabsRev.Get()
				return max(0, len(leaf.tabs)-len(visibleMemo.Get()))
			}, inIsland)
		})
		if !inIsland {
			a.newUntitledTabButton()
		}
	})
}

func (a *App) newUntitledTabButton() {
	plusHover := ui.NewSignal(false)
	tipFn := func() string {
		label := locales.MenuNewUntitled()
		if key := newUntitledKeys.binding(a.settingsSig.Get()).label(); key != "" {
			return label + "  " + key
		}
		return label
	}
	ui.ButtonBase().Role(ui.RoleButton).Label(locales.MenuNewUntitled()).Tooltip(tipFn).
		Style(
			s.Width(chromeControlHeight),
			s.Height(chromeControlHeight),
			s.Radius(radiusPill),
			s.NoShrink(true),
			s.Align(s.Center),
			s.Justify(s.Center),
			ui.Animate(motionMicro),
			s.Background(func() s.Color {
				if plusHover.Get() {
					return a.sidebarPillFill(true)
				}
				return s.Transparent
			}),
		).OnHover(plusHover.Set).OnClick(a.newUntitledDocument).Children(func() {
		chromeIconBound(symPlus, sidebarTabIconSize, func() s.Color {
			return a.vibrancyInk(plusHover.Get())
		})
	})
}

// visibleTabIndices picks the tabs that fit in width, keeping the shown one.
func visibleTabIndices(width float32, n int, active int) []int {
	all := func() []int {
		out := make([]int, n)
		for i := range n {
			out[i] = i
		}
		return out
	}
	if n == 0 || width <= 0 || float32(n)*104 <= width {
		return all()
	}
	maxTabs := max(1, int((width-54)/112))
	if n <= maxTabs {
		return all()
	}
	start := 0
	if active >= 0 {
		start = max(0, min(active-maxTabs/2, n-maxTabs))
	}
	out := make([]int, 0, maxTabs)
	for i := start; i < start+maxTabs && i < n; i++ {
		out = append(out, i)
	}
	return out
}

func (a *App) tabsOverflowButton(leaf *paneNode, hiddenFn func() int, inIsland bool) {
	labelFn := func() string { return fmt.Sprintf("+%d", hiddenFn()) }
	height := chromeControlHeight
	if inIsland {
		height = paneTabHeight
	}
	hovered := ui.NewSignal(false)
	activeHover := func() bool { return hovered.Get() || leaf.tabsMenuSig.Get() }
	btn := ui.ButtonBase().Style(
		s.Height(height),
		s.Padding(0, 9),
		s.Gap(3),
		s.Radius(height/2),
		s.NoShrink(true),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(func() s.Color {
			colors := a.currentPalette()
			h := activeHover()
			switch {
			case inIsland && h:
				return colors.glassSelected
			case inIsland:
				return colors.glassHover
			default:
				return a.sidebarPillFill(h)
			}
		}),
	).Role(ui.RoleButton).Label(labelFn).OnHover(hovered.Set).OnClick(func() {
		leaf.setTabsMenu(!leaf.tabsMenu)
	})
	tintFn := func() s.Color {
		h := activeHover()
		if inIsland {
			if h {
				return a.currentPalette().text
			}
			return a.currentPalette().muted
		}
		return a.vibrancyInk(h)
	}
	btn.Children(func() {
		ui.Text(labelFn).Style(s.FontSize(smallFontSize-1), s.FontWeight(500), s.TextColor(tintFn))
		chromeIconBound(symChevronDown, 10, tintFn)
	})
	ui.Popover(btn, leaf.tabsMenuSig, func(_ ui.Element) {
		itemsMemo := ui.NewMemoFunc(func() []int {
			leaf.tabsRev.Get()
			out := make([]int, len(leaf.tabs))
			for i := range leaf.tabs {
				out[i] = i
			}
			return out
		}, nil)
		ui.Column().Style(s.Width(240), s.Gap(2)).Children(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(300)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
					ui.For(itemsMemo, func(i int) int { return i }, func(i int) {
						a.tabsOverflowRow(leaf, i)
					})
				})
			})
		})
	})
}

func (a *App) tabsOverflowRow(leaf *paneNode, index int) {
	if index < 0 || index >= len(leaf.tabs) {
		return
	}
	d := leaf.tabs[index].doc
	hovered := ui.NewSignal(false)
	activeFn := func() bool { return index == leaf.activeSig.Get() }
	row := ui.Row().Style(
		s.Width(s.Fill),
		s.Height(28),
		s.Padding(0, 8),
		s.Gap(7),
		s.Radius(radiusSmall),
		s.Align(s.Center),
		s.Dynamic(func() s.Attr {
			colors := a.currentPalette()
			switch {
			case activeFn():
				return s.Background(colors.accent.Alpha(0.12))
			case hovered.Get():
				return s.Background(colors.glassHover)
			default:
				return s.Attr{}
			}
		}),
	).OnHover(hovered.Set).OnClick(func() {
		a.choosePaneTab(leaf, index)
		leaf.setTabsMenu(false)
	})
	row.Children(func() {
		a.fileIconView(d.path, tabIconSize)
		ui.Text(d.name()).Style(
			s.FontSize(smallFontSize),
			s.SingleLine(true),
			s.Grow(1),
			s.Shrink(1),
			s.MinWidth(0),
			s.FontWeight(func() s.Weight {
				if activeFn() {
					return 500
				}
				return 400
			}),
		)
		a.tabCloseView(d, func() bool { return hovered.Get() || activeFn() }, func() {
			a.requestClosePaneTab(leaf, index)
		})
	})
}

// tabViewIn builds a tab of a pane, flex-shrinking with an ellipsis rather than
// being cut mid-word. inIsland tabs sit on the island's own opaque surface;
// the others on the glass header.
func (a *App) tabViewIn(leaf *paneNode, index int, inIsland bool) {
	if index < 0 || index >= len(leaf.tabs) {
		return
	}
	d := leaf.tabs[index].doc
	hovered := ui.NewSignal(false)
	tabActiveFn := func() bool {
		a.sidebarTabSig.Get()
		a.rootSig.Get()
		a.review.revSig.Get()
		a.review.selectedSig.Get()
		a.history.revSig.Get()
		a.history.selectedSig.Get()
		inGitView := a.showsGitWorkspace() || a.showsChange() || a.showsCommit()
		return index == leaf.activeSig.Get() && !inGitView
	}
	paneFocusedFn := func() bool { return leaf.id == a.panes.focusedSig.Get() }
	modifiedFn := func() bool {
		if d.editor == nil {
			return false
		}
		d.editor.Version()
		return d.modified()
	}
	showAccessoryFn := func() bool {
		return tabActiveFn() || hovered.Get() || modifiedFn()
	}

	height := tabHeight
	if inIsland {
		height = paneTabHeight
	}
	tab := ui.Row().Style(
		s.Height(height),
		s.Gap(6),
		s.PaddingStart(10),
		s.Align(s.Center),
		s.Radius(height/2),
		s.Shrink(1),
		ui.Animate(motionMicro),
		s.Dynamic(func() s.Attr {
			colors := a.currentPalette()
			active := tabActiveFn()
			h := hovered.Get()
			var attrs s.Attr
			if active {
				attrs = s.Of(s.MinWidth(116), s.MaxWidth(210))
			} else {
				attrs = s.Of(s.MinWidth(84), s.MaxWidth(164))
			}
			if showAccessoryFn() {
				attrs = s.Of(attrs, s.PaddingEnd(6))
			} else {
				attrs = s.Of(attrs, s.PaddingEnd(10))
			}
			switch {
			case active && inIsland && paneFocusedFn():
				return s.Of(attrs, s.Background(a.activeAccent().Alpha(0.13)))
			case active && inIsland:
				return s.Of(attrs, s.Background(colors.glassSelected))
			case active:
				return s.Of(attrs, a.activeTabAttr())
			case h && inIsland:
				return s.Of(attrs, s.Background(colors.glassHover))
			case h:
				return s.Of(attrs, s.Background(a.sidebarPillFill(false)))
			default:
				return attrs
			}
		}),
	).Drag(paneDropPayload{sourcePaneID: leaf.id, doc: d}).
		ContextMenu(func(m *ui.Menu) { a.tabMenu(m, leaf, d, index) }).
		OnHover(hovered.Set).
		OnClick(func() { a.choosePaneTab(leaf, index) })
	tab.Children(func() {
		icon := a.fileIconView(d.path, tabIconSize)
		icon.Style(s.Opacity(func() float32 {
			if tabActiveFn() || hovered.Get() {
				return 1
			}
			return inactiveTabIconAlpha
		}))
		ui.Text(d.name()).Style(
			s.SingleLine(true),
			s.Shrink(1),
			s.MinWidth(0),
			s.Padding(0, 0, tabTextLift, 0),
			s.FontWeight(func() s.Weight {
				if tabActiveFn() {
					return 500
				}
				return 400
			}),
			s.TextColor(func() s.Color {
				colors := a.currentPalette()
				switch {
				case tabActiveFn(), hovered.Get():
					return colors.text
				case inIsland:
					return colors.muted
				default:
					return a.vibrancyInk(false)
				}
			}),
		)
		ui.Show(showAccessoryFn, func() {
			a.tabCloseView(d, func() bool { return hovered.Get() || tabActiveFn() }, func() {
				a.requestClosePaneTab(leaf, index)
			})
		})
	})
}

// tabMenu builds the context menu of a tab.
func (a *App) tabMenu(m *ui.Menu, leaf *paneNode, d *document, index int) {
	icons := menuIcons()
	m.Item(locales.CloseTab()).OnClick(func() {
		a.requestClosePaneTab(leaf, index)
	})
	if len(a.documents) > 1 {
		m.Item(locales.TabCloseOthers()).OnClick(func() {
			a.closeOtherTabs(d)
		})
	}
	if index < len(leaf.tabs)-1 {
		m.Item(locales.TabCloseRight()).OnClick(func() {
			a.closeTabsToRight(index)
		})
	}
	m.Item(locales.TabCloseAll()).OnClick(func() {
		a.closeAllTabs()
	})
	m.Separator()
	if len(leaf.tabs) > 1 {
		m.Item(locales.MoveToSplitRight()).OnClick(func() {
			a.moveTabToDrop(leaf.id, d, leaf.id, dropRight)
		})
		m.Item(locales.MoveToSplitDown()).OnClick(func() {
			a.moveTabToDrop(leaf.id, d, leaf.id, dropBottom)
		})
		m.Separator()
	}
	if d.outsideWorkspace() || d.untitled || a.root == "" {
		if !d.untitled {
			m.Item(locales.FileMenuCopyPath()).Icon(icons.copyPath).OnClick(func() {
				a.copyText(d.path)
			})
		}
		if d.isHTML() {
			m.Item(locales.OpenInBrowser()).Icon(icons.browser).OnClick(func() {
				a.openDocumentInBrowser(d)
			})
		}
		return
	}
	m.Item(locales.FileMenuCopyPath()).Icon(icons.copyPath).OnClick(func() {
		a.copyText(a.fullPath(d.path))
	})
	m.Item(locales.FileMenuCopyRelativePath()).Icon(icons.copyLink).OnClick(func() {
		a.copyText(d.path)
	})
	m.Item(locales.MenuRevealInTree()).Icon(icons.locate).OnClick(func() {
		a.revealInTree(d.path)
	})
	if d.isHTML() {
		m.Item(locales.OpenInBrowser()).Icon(icons.browser).OnClick(func() {
			a.openDocumentInBrowser(d)
		})
	}
}

// paneBodyView shows what a pane's shown tab holds. The pane with the keyboard
// has the full path bar and status bar; the others a quiet one, so that no
// command reaches a document the keyboard is not in.
func (a *App) paneBodyView(leaf *paneNode) {
	bodyKey := func() (key struct {
		focused bool
		docPath string
		tabIdx  int
	}) {
		leaf.tabsRev.Get()
		key.focused = leaf.id == a.panes.focusedSig.Get()
		key.tabIdx = leaf.activeSig.Get()
		if tab := leaf.activeTab(); tab != nil && tab.doc != nil {
			key.docPath = tab.doc.path
		}
		return
	}
	ui.DynamicOn(bodyKey, func(k struct {
		focused bool
		docPath string
		tabIdx  int
	}) {
		tab := leaf.activeTab()
		if tab == nil {
			a.emptyPaneView(leaf)
			return
		}
		d := tab.doc
		if k.focused {
			a.pathBarView(d)
			a.conflictView(d)
			ui.Box().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				a.documentView(d)
				a.floatingStatusHUD(d)
			})
			return
		}
		a.otherPathBarView(tab)
		a.conflictView(d)
		ui.Box().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			a.otherDocumentView(tab)
			a.otherStatusView(d, func() bool {
				mode := tab.markdownViewSig.Get()
				return (d.isMarkdown() && mode == markdownPreview) || (d.isSVG() && mode == markdownPreview)
			})
		})
	})
}

// emptyPaneView invites choosing a file for a pane that holds none.
func (a *App) emptyPaneView(leaf *paneNode) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(0, 24)).Children(func() {
		ui.Icon(iconPerch).Style(s.FontSize(30), s.TextColor(func() s.Color { return a.currentPalette().border }))
		ui.Text(locales.EmptyPaneTitle()).Style(s.TextColor(func() s.Color { return a.currentPalette().muted }), s.FontWeight(500))
		ui.Text(locales.EmptyPaneHint()).Style(s.FontSize(smallFontSize), s.TextColor(func() s.Color { return a.currentPalette().muted }), s.TextAlign(s.Center))
		ui.Box().Style(s.Height(4))
		a.glassActionButton(locales.QuickOpenHint(), func() {
			a.focusPane(leaf.id)
			a.showQuickOpen()
		})
	})
}

// otherPathBarView is the quiet path of a pane without the keyboard, with the
// Preview/Source switch of its own Markdown or SVG tab.
func (a *App) otherPathBarView(tab *paneTab) {
	d := tab.doc
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(pathBarHeight),
		s.NoShrink(true),
		s.Gap(6),
		s.Padding(0, 10, 0, 14),
		s.Align(s.Center),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Opacity(otherPaneTextAlpha)).Children(func() {
			a.pathCrumbsView(d.displayPath())
		})
		if d.isMarkdown() || d.isSVG() {
			a.otherPaneModeSwitch(tab)
		} else if d.isHTML() {
			a.pathBarButton(symBrowser, locales.OpenInBrowser(), func() bool { return false }, func() {
				a.openDocumentInBrowser(d)
			})
		}
	})
}

func (a *App) otherPaneModeSwitch(tab *paneTab) {
	options := []modeOption{
		{value: markdownPreview, label: locales.MarkdownPreview()},
		{value: markdownSource, label: locales.MarkdownSource()},
	}
	ui.Row().Style(
		s.NoShrink(true),
		s.Padding(2),
		s.Gap(1),
		s.Radius(radiusPill),
		s.Background(func() s.Color { return a.currentPalette().glassHover }),
		s.Align(s.Center),
	).Children(func() {
		for _, opt := range options {
			hovered := ui.NewSignal(false)
			activeFn := func() bool { return tab.markdownViewSig.Get() == opt.value }
			btn := ui.ButtonBase().Key("other-"+opt.label).Style(
				s.Height(20),
				s.Padding(0, 7),
				s.Radius(radiusPill-3),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Dynamic(func() s.Attr {
					if activeFn() {
						return s.Background(a.currentPalette().background)
					}
					return s.Attr{}
				}),
			).Role(ui.RoleButton).Label(opt.label).OnHover(hovered.Set).OnClick(func() {
				tab.setMarkdownView(opt.value)
			})
			btn.Children(func() {
				ui.Text(opt.label).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color {
						if activeFn() {
							return a.activeAccent()
						}
						if hovered.Get() {
							return a.currentPalette().text
						}
						return a.currentPalette().muted
					}),
				)
			})
		}
	})
}

// otherDocumentView shows a tab's document in the editor and the Markdown
// preview scroll that tab keeps, never the focused pane's.
func (a *App) otherDocumentView(tab *paneTab) {
	d := tab.doc
	ui.DynamicOn(func() int { return tab.markdownViewSig.Get() }, func(mode int) {
		switch {
		case d.isRasterImage():
			a.rasterImageView(d)
		case d.isSVG() && mode == markdownPreview:
			a.svgImageView(d)
		case d.isMarkdown() && mode == markdownPreview:
			a.markdownRenderedPane(d, tab.previewScroll)
		case tab.view == nil:
		case d.isMarkdown() && mode == markdownSplit:
			a.markdownSplitViewTab(d, tab)
		default:
			el := a.codeView(tab.view, &tab.focusEl)
			a.watchPendingScroll(el, tab.view, &tab.scrollPending, &tab.scrollTo)
		}
	})
}

// markdownSplitViewTab shows Markdown source beside its live preview in a pane
// without the keyboard, each with the state of that pane's tab.
func (a *App) markdownSplitViewTab(d *document, tab *paneTab) {
	ui.SplitPercent(d.markdownSplitSig, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.codeView(tab.view, &tab.focusEl)
		})
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.markdownRenderedPane(d, tab.previewScroll)
		})
	}).Style(s.Grow(1), s.Width(s.Fill))
}

// otherStatusView gives a pane without the keyboard a quiet floating pill,
// matching the focused pane's bottom-right Micro-HUD aesthetic.
func (a *App) otherStatusView(d *document, previewingFn func() bool) {
	item := func(textFn func() string) {
		ui.Text(textFn).Style(s.FontSize(smallFontSize-1), s.TextColor(func() s.Color { return a.currentPalette().muted }))
	}
	ui.Row().Style(
		s.Position(s.Absolute),
		s.Right(10),
		s.Bottom(10),
		s.Height(26),
		s.NoShrink(true),
		s.Gap(8),
		s.Padding(0, 10),
		s.Align(s.Center),
		s.Dynamic(a.floatingHUDAttr),
	).MaterialFunc(a.floatingHUDMaterial).Children(func() {
		ui.Show(func() bool { return d.isRasterImage() || (d.isSVG() && previewingFn()) }, func() {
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
			ui.Show(previewingFn, func() {
				item(locales.MarkdownPreview)
			}, func() {
				if d.external {
					item(locales.ReadOnly)
				}
			})
			item(func() string {
				d.editor.Version()
				return locales.LineCount(d.editor.Buffer.LineCount())
			})
			ui.Text(func() string {
				d.pathSig.Get()
				if l := d.editor.Buffer.Language(); l != nil {
					return l.Name
				}
				return locales.PlainText()
			}).Style(s.FontSize(smallFontSize-1), s.FontWeight(500), s.TextColor(func() s.Color { return a.currentPalette().muted }))
		})
	})
}

// splitButtonsView renders the split controls on the glass header: split
// right and down always, and with a split the equalize, zoom and swap ones.
func (a *App) splitButtonsView() {
	showFn := func() bool {
		a.docsRevSig.Get()
		a.panes.treeRev.Get()
		return a.activeDocument() != nil || a.panes.isSplit()
	}
	ui.Show(showFn, func() {
		ui.Row().Style(s.Height(chromeControlHeight), s.NoShrink(true), s.Gap(2), s.Align(s.Center)).Children(func() {
			a.splitCapsuleButton(symSplitRight, locales.MenuSplitRight(), splitRightKeys, func() bool { return false }, a.splitRight)
			a.splitCapsuleButton(symSplitDown, locales.MenuSplitDown(), splitDownKeys, func() bool { return false }, a.splitDown)
			ui.Show(func() bool {
				a.panes.treeRev.Get()
				return a.panes.isSplit()
			}, func() {
				a.splitCapsuleButton(symEqualize, locales.MenuEqualizePanes(), equalizePanesKeys, func() bool { return false }, a.equalizePanes)
				zoomedFn := func() bool { return a.panes.zoomedSig.Get() != 0 }
				a.splitCapsuleButtonDynamic(
					func() chromeIcon {
						if zoomedFn() {
							return symRestorePane
						}
						return symZoomPane
					},
					func() string {
						if zoomedFn() {
							return locales.MenuRestorePane()
						}
						return locales.MenuZoomPane()
					},
					zoomPaneKeys,
					zoomedFn,
					a.toggleZoomPane,
				)
				a.splitCapsuleButton(symSwap, locales.SwapPanes(), shortcutAction{}, func() bool { return false }, a.swapPanes)
			})
		})
	})
}

func (a *App) splitCapsuleButton(ico chromeIcon, label string, keys shortcutAction, activeFn func() bool, onClick func()) {
	a.splitCapsuleButtonDynamic(func() chromeIcon { return ico }, func() string { return label }, keys, activeFn, onClick)
}

func (a *App) splitCapsuleButtonDynamic(icoFn func() chromeIcon, labelFn func() string, keys shortcutAction, activeFn func() bool, onClick func()) {
	hovered := ui.NewSignal(false)
	tipFn := func() string {
		label := labelFn()
		if keys.id != "" {
			if key := keys.binding(a.settingsSig.Get()).label(); key != "" {
				return label + "  " + key
			}
		}
		return label
	}
	btn := ui.ButtonBase().Style(
		s.Width(30),
		s.Height(chromeControlHeight),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Radius(radiusPill),
		s.Dynamic(func() s.Attr {
			switch {
			case activeFn():
				return s.Background(a.activeAccent().Alpha(0.16))
			case hovered.Get():
				return s.Background(a.sidebarPillFill(true))
			default:
				return s.Attr{}
			}
		}),
	).Role(ui.RoleButton).Label(labelFn).Tooltip(tipFn).OnHover(hovered.Set).OnClick(onClick)
	btn.Children(func() {
		chromeIconDynamic(icoFn, 13, func() s.Color {
			switch {
			case activeFn():
				return a.activeAccent()
			case hovered.Get():
				return a.currentPalette().text
			default:
				return a.vibrancyInk(false)
			}
		})
	})
}
