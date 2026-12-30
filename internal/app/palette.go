package app

import (
	"context"
	"path"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/fileassoc"
	"github.com/marukolibro/Perch/internal/search"
	"github.com/marukolibro/Perch/internal/settings"
	"github.com/marukolibro/Perch/locales"
)

const paletteResultLimit int = 40

type paletteEntryKind uint8

const (
	paletteCommand paletteEntryKind = iota
	paletteFile
)

type paletteEntry struct {
	key      string
	kind     paletteEntryKind
	title    string
	detail   string
	category string
	keywords string
	icon     chromeIcon
	shortcut shortcutAction
	run      func()
	relPath  string
}

type indexedPaletteEntry struct {
	index int
	entry paletteEntry
}

// commandPalette holds the state of Perch's unified ⌘K Command Palette.
// Workspace file listings are held only while open so closed palettes cost zero RAM.
type commandPalette struct {
	open    bool
	query   string
	items   []paletteEntry
	listing search.Listing
	loaded  bool
	chosen  int
	inputEl ui.Element
	listEl  *ui.ListElement[indexedPaletteEntry, string]
	cancel  context.CancelFunc

	openSig   *ui.Signal[bool]
	querySig  *ui.Signal[string]
	chosenSig *ui.Signal[int]
	revSig    *ui.Signal[uint64]
}

func (p *commandPalette) initSignals() {
	if p.openSig == nil {
		p.openSig = ui.NewSignal(p.open)
	}
	if p.querySig == nil {
		p.querySig = ui.NewSignal(p.query)
	}
	if p.chosenSig == nil {
		p.chosenSig = ui.NewSignal(p.chosen)
	}
	if p.revSig == nil {
		p.revSig = ui.NewSignal[uint64](0)
	}
}

func (p *commandPalette) bump() {
	p.initSignals()
	p.revSig.Set(p.revSig.Peek() + 1)
}

func (p *commandPalette) setOpen(open bool) {
	p.initSignals()
	p.open = open
	p.openSig.Set(open)
	p.bump()
}

func (p *commandPalette) setChosen(index int) {
	p.initSignals()
	p.chosen = index
	p.chosenSig.Set(index)
}

func (p *commandPalette) reset() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.initSignals()
	p.query = ""
	p.querySig.Set("")
	p.items = nil
	p.listing = search.Listing{}
	p.loaded = false
	p.listEl = nil
	p.setChosen(0)
	p.setOpen(false)
}

// showCommandPalette opens the unified ⌘K palette for commands and workspace files.
func (a *App) showCommandPalette() {
	a.hideQuickOpen()
	a.closeOutline()
	a.closeProjectSymbols()
	a.closeReferences()
	a.hideCommandPalette()
	p := &a.palette
	p.setOpen(true)
	a.rankCommandPalette()
	if p.inputEl.Valid() {
		p.inputEl.Focus()
	}
	if a.root == "" {
		p.loaded = true
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	root := a.root
	go func() {
		listing, err := search.ListFiles(ctx, root)
		a.post(func() {
			if ctx.Err() != nil || err != nil {
				return
			}
			a.palette.listing = listing
			a.palette.loaded = true
			a.rankCommandPalette()
		})
	}()
}

// hideCommandPalette closes the palette and releases its temporary file listing.
func (a *App) hideCommandPalette() {
	a.palette.reset()
}

func (a *App) paletteCommands() []paletteEntry {
	toggleSetting := func(fn func(*settings.Settings)) {
		next := a.settings
		fn(&next)
		a.updateSettings(next)
	}
	cmds := make([]paletteEntry, 0, 28)
	add := func(key, title, category, keywords string, icon chromeIcon, shortcut shortcutAction, run func()) {
		cmds = append(cmds, paletteEntry{
			key:      "cmd:" + key,
			kind:     paletteCommand,
			title:    title,
			category: category,
			keywords: keywords,
			icon:     icon,
			shortcut: shortcut,
			run:      run,
		})
	}
	add("openfiledialog", locales.MenuOpenFile(), locales.CommandCategoryFiles(), "open file standalone disk", symFileDoc, openFileKeys, a.chooseFile)
	add("openfolderdialog", locales.MenuOpenFolder(), locales.CommandCategoryFiles(), "open folder workspace project", symFolder, openFolderKeys, a.chooseFolder)
	if fileassoc.Supported() {
		add("fileassoc", locales.SectionFileTypes(), locales.CommandCategoryFiles(), "default app file association extension double click md go yaml", symFileDoc, shortcutAction{}, func() {
			a.showSettingsPage(settingsFileTypes)
		})
	}
	add("newuntitled", locales.MenuNewUntitled(), locales.CommandCategoryFiles(), "new blank scratchpad file untitled", symFilePlus, newUntitledKeys, a.newUntitledDocument)
	if a.root != "" {
		add("newfile", locales.MenuNewWorkspaceFile(), locales.CommandCategoryFiles(), "new file tree create", symFilePlus, newWorkspaceFileKeys, a.newWorkspaceFile)
	}
	if d := a.activeTextDocument(); d != nil && !d.external && d.editor != nil && !d.editor.ReadOnly && !d.isMarkdown() && !d.showsSVGPreview() {
		add("format", locales.MenuFormatDocument(), locales.CommandCategoryEditor(), "format lsp prettier gofmt", symCode, formatDocumentKeys, a.formatActiveDocument)
	}
	if d := a.activeTextDocument(); a.hasInlineDiffChanges(d) {
		add("inlinediff", locales.MenuToggleInlineDiff(), locales.CommandCategoryGit(), "inline diff lens baseline", symGit, toggleInlineDiffKeys, a.toggleInlineDiff)
	}
	if a.root != "" {
		add("openfile", locales.MenuGoToFile(), locales.CommandCategoryNavigate(), "open file quick", symFiles, goToFileKeys, a.showQuickOpen)
		add("search", locales.MenuFindInFiles(), locales.CommandCategoryNavigate(), "search project grep find", symSearch, findInFilesKeys, a.showFindInFiles)
		add("gotoline", locales.MenuGoToLine(), locales.CommandCategoryNavigate(), "line jump goto", symCode, goToLineKeys, a.showGoToLine)
		add("symbols", locales.MenuGoToSymbol(), locales.CommandCategoryNavigate(), "symbol outline @", symOutline, goToSymbolKeys, a.showOutline)
		add("psymbols", locales.MenuGoToProjectSymbol(), locales.CommandCategoryNavigate(), "workspace symbol #", symOutline, goToProjectSymbolKeys, a.showProjectSymbols)
		add("changes", locales.MenuShowChanges(), locales.CommandCategoryGit(), "git changes review diff", symGit, showChangesKeys, a.showChanges)
		add("sidebar", locales.MenuToggleSidebar(), locales.CommandCategoryView(), "sidebar hide show", symSidebar, toggleSidebarKeys, a.toggleSidebar)
		add("reveal", locales.MenuRevealInTree(), locales.CommandCategoryFiles(), "reveal tree locate", symLocate, revealInTreeKeys, a.revealActiveFile)
		add("collapse", locales.CollapseAll(), locales.CommandCategoryFiles(), "collapse fold tree", symCollapse, collapseAllKeys, a.collapseFileTree)
		add("splitr", locales.MenuSplitRight(), locales.CommandCategoryView(), "split right horizontal pane", symSplitRight, splitRightKeys, a.splitRight)
		add("splitd", locales.MenuSplitDown(), locales.CommandCategoryView(), "split down vertical pane", symSplitDown, splitDownKeys, a.splitDown)
		add("zoom", locales.MenuZoomPane(), locales.CommandCategoryView(), "zoom maximize restore pane", symZoomPane, zoomPaneKeys, a.toggleZoomPane)
		add("equalize", locales.MenuEqualizePanes(), locales.CommandCategoryView(), "equalize balance panes", symEqualize, equalizePanesKeys, a.equalizePanes)
		add("closepane", locales.MenuClosePane(), locales.CommandCategoryView(), "close pane split", symClose, closePaneKeys, a.closeFocusedPane)
	}
	if d := a.activeDocument(); d != nil && (d.isMarkdown() || d.isSVG()) {
		add("markdown", locales.MenuToggleMarkdown(), locales.CommandCategoryView(), "markdown preview edit split", symBook, toggleMarkdownKeys, a.toggleMarkdownView)
	}
	add("wrap", locales.CommandToggleWrap(), locales.CommandCategoryEditor(), "wrap soft line", symWrap, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.WordWrap = !cfg.WordWrap })
	})
	add("minimap", locales.CommandToggleMinimap(), locales.CommandCategoryEditor(), "minimap overview map", symCode, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Minimap = !cfg.Minimap })
	})
	add("brackets", locales.CommandToggleBracketColors(), locales.CommandCategoryEditor(), "bracket rainbow color", symBraces, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.BracketColors = !cfg.BracketColors })
	})
	add("smoothcaret", locales.CommandToggleSmoothCaret(), locales.CommandCategoryEditor(), "caret cursor smooth animation", symCode, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.SmoothCaret = !cfg.SmoothCaret })
	})
	add("appsys", locales.CommandAppearanceSystem(), locales.CommandCategoryAppearance(), "appearance system auto", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Appearance = settings.AppearanceSystem })
	})
	add("applight", locales.CommandAppearanceLight(), locales.CommandCategoryAppearance(), "appearance light day", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Appearance = settings.AppearanceLight })
	})
	add("appdark", locales.CommandAppearanceDark(), locales.CommandCategoryAppearance(), "appearance dark night", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Appearance = settings.AppearanceDark })
	})
	add("themealabaster", locales.CommandThemeAlabaster(), locales.CommandCategoryAppearance(), "theme alabaster light default", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Theme = settings.ThemeAlabaster })
	})
	add("themeeditorial", locales.CommandThemeEditorial(), locales.CommandCategoryAppearance(), "theme editorial paper warm grain", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Theme = settings.ThemeEditorial })
	})
	add("themenordic", locales.CommandThemeNordic(), locales.CommandCategoryAppearance(), "theme nordic frost cool", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Theme = settings.ThemeNordic })
	})
	add("themerose", locales.CommandThemeRose(), locales.CommandCategoryAppearance(), "theme rose mist", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Theme = settings.ThemeRose })
	})
	add("themematcha", locales.CommandThemeMatcha(), locales.CommandCategoryAppearance(), "theme matcha green moss", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Theme = settings.ThemeMatcha })
	})
	add("themenoir", locales.CommandThemeNoir(), locales.CommandCategoryAppearance(), "theme noir mono black", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Theme = settings.ThemeNoir })
	})
	add("matglass", locales.CommandMaterialGlass(), locales.CommandCategoryAppearance(), "material liquid glass vibrancy", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Material = settings.MaterialGlass })
	})
	add("matsidebar", locales.CommandMaterialSidebar(), locales.CommandCategoryAppearance(), "material sidebar frosted", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Material = settings.MaterialSidebar })
	})
	add("matsolid", locales.CommandMaterialSolid(), locales.CommandCategoryAppearance(), "material solid opaque", symPalette, shortcutAction{}, func() {
		toggleSetting(func(cfg *settings.Settings) { cfg.Material = settings.MaterialSolid })
	})
	add("settings", locales.MenuSettings(), locales.CommandCategoryView(), "settings preferences", symSettings, settingsKeys, a.showSettings)
	return cmds
}

func (a *App) rankCommandPalette() {
	p := &a.palette
	raw := strings.TrimSpace(p.query)
	commandsOnly := strings.HasPrefix(raw, ">")
	filter := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(raw, ">")))

	allCmds := a.paletteCommands()
	var results []paletteEntry
	for _, cmd := range allCmds {
		if filter == "" || matchesPaletteQuery(filter, cmd.title, cmd.category, cmd.keywords) {
			results = append(results, cmd)
		}
		if len(results) >= paletteResultLimit {
			break
		}
	}

	if !commandsOnly && filter != "" && a.root != "" && len(p.listing.Paths) > 0 && len(results) < paletteResultLimit {
		room := paletteResultLimit - len(results)
		for _, m := range search.RankPaths(p.listing.Paths, filter, room) {
			dir := path.Dir(m.Path)
			if dir == "." {
				dir = ""
			}
			results = append(results, paletteEntry{
				key:      "file:" + m.Path,
				kind:     paletteFile,
				title:    path.Base(m.Path),
				detail:   dir,
				category: locales.CommandCategoryFiles(),
				relPath:  m.Path,
			})
		}
	}

	p.items = results
	p.setChosen(0)
	if p.listEl != nil {
		p.listEl.ScrollTo(0, s.Start)
	}
	p.bump()
}

func matchesPaletteQuery(query string, fields ...string) bool {
	tokens := strings.Fields(query)
	if len(tokens) == 0 {
		return true
	}
	combined := strings.ToLower(strings.Join(fields, " "))
	for _, tok := range tokens {
		if !strings.Contains(combined, tok) {
			return false
		}
	}
	return true
}

func (a *App) movePaletteChoice(step int) {
	count := len(a.palette.items)
	if count == 0 {
		return
	}
	next := (a.palette.chosen + step + count) % count
	a.palette.setChosen(next)
	if a.palette.listEl != nil {
		a.palette.listEl.ScrollTo(next, s.Center)
	}
}

func (a *App) acceptPaletteEntry(index int) {
	if index < 0 || index >= len(a.palette.items) {
		return
	}
	entry := a.palette.items[index]
	a.hideCommandPalette()
	if entry.kind == paletteFile {
		a.openFile(entry.relPath)
		return
	}
	if entry.run != nil {
		entry.run()
	}
}

func (a *App) commandPaletteView() {
	ui.Watch(a.palette.openSig.Get, func(open bool, prev bool) {
		if !open && prev && a.palette.open {
			a.hideCommandPalette()
		}
	})
	a.finderPanel(a.palette.openSig, func() { a.commandPaletteContent() })
}

func (a *App) commandPaletteContent() {
	finderMoveShortcuts(a.movePaletteChoice)
	p := &a.palette
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(13, 16), s.Gap(9), s.Align(s.Center)).Children(func() {
			chromeIconBound(symSearch, 14, func() s.Color { return a.currentPalette().muted })
			input := ui.TextInputBase(p.querySig).
				Placeholder(locales.CommandPalettePlaceholder()).
				OnChange(func() {
					q := p.querySig.Peek()
					switch q {
					case "@":
						a.hideCommandPalette()
						a.showOutline()
						return
					case "#":
						a.hideCommandPalette()
						a.showProjectSymbols()
						return
					case ":":
						a.hideCommandPalette()
						a.showGoToLine()
						return
					}
					p.query = q
					a.rankCommandPalette()
				}).
				OnSubmit(func() {
					a.acceptPaletteEntry(p.chosen)
				})
			input.Ref(&p.inputEl)
			input.Label(locales.MenuCommandPalette()).AutoFocus().Style(s.Grow(1), s.FontSize(15))
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(func() s.Color { return a.currentPalette().border }))
		ui.DynamicOn(func() bool {
			p.revSig.Get()
			return len(p.items) == 0
		}, func(empty bool) {
			if empty {
				a.finderNote(locales.CommandNoResults(), "")
				return
			}
			list := ui.List(func() []indexedPaletteEntry {
				p.revSig.Get()
				out := make([]indexedPaletteEntry, len(p.items))
				for i, entry := range p.items {
					out[i] = indexedPaletteEntry{index: i, entry: entry}
				}
				return out
			}, func(it indexedPaletteEntry) string {
				return it.entry.key
			}, func(it indexedPaletteEntry, _ ui.ListRow) {
				a.commandPaletteRow(it.index, it.entry)
			}).Style(
				s.Width(s.Fill),
				s.Height(func() s.Length {
					p.revSig.Get()
					return s.Px(finderHeightFor(len(p.items)))
				}),
				s.Padding(finderListInset),
			)
			p.listEl = list
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(func() s.Color { return a.currentPalette().border.Alpha(0.75) }))
		ui.Row().Style(s.Width(s.Fill), s.Padding(7, 14), s.Align(s.Center)).Children(func() {
			ui.Text(locales.CommandPaletteFooter()).Style(
				s.FontSize(smallFontSize-1.5),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
			)
		})
	})
}

func (a *App) commandPaletteRow(index int, entry paletteEntry) {
	row := a.finderRow(a.palette.chosenSig.Get, index).OnClick(func() {
		a.acceptPaletteEntry(index)
	})
	row.Children(func() {
		if entry.kind == paletteFile {
			a.fileIconView(entry.relPath, tabIconSize)
		} else {
			chromeIconBound(entry.icon, 13, func() s.Color {
				if index == a.palette.chosenSig.Get() {
					return a.activeAccent()
				}
				return a.currentPalette().muted
			})
		}
		ui.Text(entry.title).Style(
			s.FontSize(smallFontSize+0.5),
			s.FontWeight(500),
			s.MaxLines(1),
			s.Shrink(1),
		)
		if entry.detail != "" {
			ui.Text(entry.detail).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
				s.Shrink(1),
				s.MinWidth(0),
			)
		}
		ui.Spacer()
		if entry.kind == paletteCommand && entry.shortcut.id != "" {
			a.keycapDynamic(func() string {
				return entry.shortcut.binding(a.settingsSig.Get()).label()
			})
		} else if entry.category != "" {
			ui.Text(entry.category).Style(
				s.FontSize(smallFontSize-1.5),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.NoShrink(true),
			)
		}
	})
}
