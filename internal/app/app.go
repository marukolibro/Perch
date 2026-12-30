// Package app is Perch's window: a file tree, tabs of code and rendered
// Markdown, and the rules that keep edits safe while agents change the same
// files.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/internal/settings"
	"github.com/marukolibro/Perch/internal/workspace"
	"github.com/marukolibro/Perch/locales"
)

const (
	initialSidebarWidth float32 = 264
	noRow               int     = -1
	noDocument          int     = -1
)

// errUnresolvedConflict reports a save of a document that disagrees with the
// file on disk until the person chooses a version.
var errUnresolvedConflict = errors.New("resolve the conflict with the file on disk first")

// App is the state of one window and its project. Its methods run on the main
// thread.
type App struct {
	desktop *Desktop
	window  *mygo.Window
	root    string
	branch  string

	entries          map[string]workspace.Entry
	children         map[string][]string
	ignored          ignoreMarks
	treeExpanded     *ui.Set[string]
	treeSelected     *ui.Signal[string]
	treeRow          int
	pendingReveal    string
	pendingRevealSig *ui.Signal[string]
	sidebarWidth     float32
	sidebarTab       int
	sidebarHidden    bool
	windowHidden     bool

	rootSig           *ui.Signal[string]
	branchSig         *ui.Signal[string]
	sidebarWidthSig   *ui.Signal[float32]
	sidebarTabSig     *ui.Signal[int]
	sidebarHiddenSig  *ui.Signal[bool]
	treeVersion       *ui.Signal[uint64]
	ignoreVersion     *ui.Signal[uint64]
	gitStatusVersion  *ui.Signal[uint64]
	docsRevSig        *ui.Signal[uint64]
	recentCheckedSig  *ui.Signal[bool]
	recentRevSig      *ui.Signal[uint64]
	settingsSig       *ui.Signal[settings.Settings]
	settingsOpenSig   *ui.Signal[bool]
	settingsPageSig   *ui.Signal[settingsPage]
	askCloseTabSig    *ui.Signal[bool]
	askCloseWindowSig *ui.Signal[bool]
	noticeSig         *ui.Signal[toast]
	briefSig          *ui.Signal[toast]
	cliPathSig        *ui.Signal[string]
	cliCheckedSig     *ui.Signal[bool]
	shortcutRevSig    *ui.Signal[uint64]
	langRevSig        *ui.Signal[uint64]
	updaterRevSig     *ui.Signal[uint64]
	fileAssocRevSig   *ui.Signal[uint64]
	pathPopoverOpen   *ui.Signal[bool]

	quick   quickOpen
	palette commandPalette
	outline outlineState
	// outlineRequest invalidates answers of a closed finder or an older
	// request.
	outlineRequest uint64
	breadcrumb     breadcrumbState
	folderList     folderListState
	find           findInFiles
	files          fileTreeState
	session        sessionState
	// pathPopover is the open signal of the popover drawn on the current path bar.
	pathPopover *ui.Signal[bool]
	// recentProjects are the recent projects the welcome screen lists, known
	// once recentChecked has been answered.
	recentProjects []recentProject
	recentChecked  bool
	review         changesPanel
	history        historyPanel
	status         treeStatus
	fileHistory    fileHistory
	fileIcons      fileIconCache
	definition     definitionState
	hover          hoverState
	references     referencesState
	// projectSymbols is the finder of symbols across the project.
	projectSymbols projectSymbolsState

	settings       settings.Settings
	settingsOpen   bool
	settingsPage   settingsPage
	editorBindings []editor.Binding
	shortcutEdit   shortcutEdit
	languages      languagesPage
	fileAssoc      fileAssocState
	// languageFile is the person's configuration of language servers, empty
	// when there is no place for one.
	languageFile string
	lspCache     lspStatusCache
	// chosenLanguage and setLanguage read and change the language the person
	// chose, empty while Perch follows the system.
	chosenLanguage func() string
	setLanguage    func(string)
	updater        *updaterController
	cliPath        string
	cliChecked     bool

	documents []*document
	active    int
	// panes is the recursive tree of independent editor islands.
	panes paneManager
	// caretWord is where the other places of the word at the caret show.
	caretWord caretWordState
	// notice is a failure that stays until it is dismissed.
	notice toast
	// brief is a message that goes away by itself.
	brief        toast
	briefID      uint64
	briefHovered bool

	look *look
	// looks are the looks that have shown, built once each.
	looks map[lookKey]*look

	closingDocument *document
	pendingClose    []*document
	askCloseTab     bool
	askCloseWindow  bool
	closeConfirmed  bool

	closedTabs  []closedTab
	recentFiles []string
	untitledSeq int

	stopWatch context.CancelFunc

	// trashItem moves a path to the system Trash. Tests replace it.
	trashItem func(string) error
	// copyText writes text to the system clipboard. Tests replace it.
	copyText func(string)
	// saveDialog prompts for a destination path when saving an untitled scratchpad.
	saveDialog func(mygo.SaveDialogOptions) (string, error)
	// openFileDialog prompts for one or more standalone files to open.
	openFileDialog func(mygo.OpenDialogOptions) ([]string, error)
	// setWindowTitle updates the native window title when attached.
	setWindowTitle func(string)
	// openInBrowser opens a local HTML file in the system's default web browser.
	// Tests replace it.
	openInBrowser func(string) error
	// post runs a function on the main thread and redraws.
	post func(func())
	// after runs a function on the main thread once a delay has passed.
	after func(time.Duration, func())
}

// New returns the app with no folder open.
func New() *App {
	defaults := settings.Default()
	a := &App{
		entries:           map[string]workspace.Entry{},
		children:          map[string][]string{},
		treeExpanded:      ui.NewSet[string](),
		treeSelected:      ui.NewSignal(""),
		pendingRevealSig:  ui.NewSignal(""),
		treeRow:           noRow,
		sidebarWidth:      initialSidebarWidth,
		rootSig:           ui.NewSignal(""),
		branchSig:         ui.NewSignal(""),
		sidebarWidthSig:   ui.NewSignal(initialSidebarWidth),
		sidebarTabSig:     ui.NewSignal(0),
		sidebarHiddenSig:  ui.NewSignal(false),
		treeVersion:       ui.NewSignal(uint64(0)),
		ignoreVersion:     ui.NewSignal(uint64(0)),
		gitStatusVersion:  ui.NewSignal(uint64(0)),
		docsRevSig:        ui.NewSignal(uint64(0)),
		recentCheckedSig:  ui.NewSignal(false),
		recentRevSig:      ui.NewSignal(uint64(0)),
		settingsSig:       ui.NewSignalFunc(defaults, nil),
		settingsOpenSig:   ui.NewSignal(false),
		settingsPageSig:   ui.NewSignal(settingsAppearance),
		askCloseTabSig:    ui.NewSignal(false),
		askCloseWindowSig: ui.NewSignal(false),
		noticeSig:         ui.NewSignal(toast{}),
		briefSig:          ui.NewSignal(toast{}),
		cliPathSig:        ui.NewSignal(""),
		cliCheckedSig:     ui.NewSignal(false),
		shortcutRevSig:    ui.NewSignal(uint64(0)),
		langRevSig:        ui.NewSignal(uint64(0)),
		updaterRevSig:     ui.NewSignal(uint64(0)),
		fileAssocRevSig:   ui.NewSignal(uint64(0)),
		pathPopoverOpen:   ui.NewSignal(false),
		active:            noDocument,
		looks:             map[lookKey]*look{},
		settings:          defaults,
		trashItem:         mygo.Shell.TrashItem,
		copyText:          mygo.Clipboard.WriteText,
		saveDialog:        mygo.Dialog.Save,
		openFileDialog:    mygo.Dialog.Open,
		openInBrowser:     openFileInBrowser,
	}
	a.post = func(action func()) { a.window.Update(action) }
	a.after = func(time.Duration, func()) {}
	a.session.init()
	a.panes.reset()
	a.review.initSignals()
	a.history.initSignals()
	a.find.initSignals()
	a.files.initSignals()
	a.quick.initSignals()
	a.palette.initSignals()
	a.outline.initSignals()
	a.projectSymbols.initSignals()
	a.references.initSignals()
	a.breadcrumb.initSignals()
	a.definition.initSignals()
	a.folderList.initSignals()
	a.languages.initSignals()
	a.fileAssoc.initSignals()
	a.shortcutEdit.initSignals()
	a.fileHistory.initSignals()
	language := ""
	a.chosenLanguage = func() string { return language }
	a.setLanguage = func(tag string) { language = tag }
	return a
}

func (a *App) setRoot(root string) {
	a.root = root
	a.rootSig.Set(root)
}

func (a *App) setBranch(branch string) {
	a.branch = branch
	a.branchSig.Set(branch)
}

func (a *App) setSidebarWidth(w float32) {
	a.sidebarWidth = w
	a.sidebarWidthSig.Set(w)
}

func (a *App) setSidebarTab(tab int) {
	a.sidebarTab = tab
	a.sidebarTabSig.Set(tab)
}

func (a *App) setSidebarHidden(hidden bool) {
	a.sidebarHidden = hidden
	a.sidebarHiddenSig.Set(hidden)
}

func (a *App) setSettingsOpen(open bool) {
	a.settingsOpen = open
	a.settingsOpenSig.Set(open)
}

func (a *App) setSettingsPage(page settingsPage) {
	a.settingsPage = page
	a.settingsPageSig.Set(page)
}

func (a *App) setAskCloseTab(open bool) {
	a.askCloseTab = open
	a.askCloseTabSig.Set(open)
}

func (a *App) setAskCloseWindow(open bool) {
	a.askCloseWindow = open
	a.askCloseWindowSig.Set(open)
}

func (a *App) setNotice(t toast) {
	a.notice = t
	a.noticeSig.Set(t)
}

func (a *App) setBrief(t toast) {
	a.brief = t
	a.briefSig.Set(t)
}

func (a *App) setCLIStatus(path string, checked bool) {
	a.cliPath = path
	a.cliChecked = checked
	a.cliPathSig.Set(path)
	a.cliCheckedSig.Set(checked)
}

func (a *App) setRecentProjects(projects []recentProject, checked bool) {
	a.recentProjects = projects
	a.recentChecked = checked
	a.recentCheckedSig.Set(checked)
	bumpSignal(a.recentRevSig)
}

func bumpSignal(sig *ui.Signal[uint64]) {
	if sig != nil {
		sig.Update(func(v uint64) uint64 { return v + 1 })
	}
}

func (a *App) setPendingReveal(relPath string) {
	a.pendingReveal = relPath
	a.pendingRevealSig.Set(relPath)
}

func (a *App) bumpDocs() {
	bumpSignal(a.docsRevSig)
}

func (a *App) bumpTree() {
	bumpSignal(a.treeVersion)
}

func (a *App) bumpIgnore() {
	bumpSignal(a.ignoreVersion)
}

func (a *App) bumpGitStatus() {
	bumpSignal(a.gitStatusVersion)
}

// loadFolder makes root the workspace, closing the documents of the last one.
func (a *App) loadFolder(root string) error {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("open folder %q: %w", root, err)
	}
	if _, err := workspace.ListDir(absolute, "."); err != nil {
		return fmt.Errorf("open folder %q: %w", absolute, err)
	}
	a.prepareSessionForFolder()
	a.hideQuickOpen()
	a.closeOutline()
	a.clearBreadcrumb()
	a.folderList = folderListState{}
	a.folderList.initSignals()
	a.closeProjectSymbols()
	a.stopSearch()
	a.stopChanges()
	a.stopDefinitions()
	a.stopIgnoreMarks()
	a.stopTreeStatus()
	a.stopFileHistory()
	a.find.reset()
	a.files.reset()
	a.setSidebarWidth(initialSidebarWidth)
	a.setSidebarTab(sidebarFiles)
	a.setSidebarHidden(false)
	a.setRoot(absolute)
	a.setBranch(readGitBranch(absolute))
	a.entries = map[string]workspace.Entry{}
	a.children = map[string][]string{}
	a.fileIcons = fileIconCache{}
	a.treeExpanded.Clear()
	a.treeSelected.Set("")
	a.setPendingReveal("")
	a.closingDocument = nil
	a.pendingClose = nil
	a.setAskCloseTab(false)
	a.setAskCloseWindow(false)
	a.closeConfirmed = false
	a.closedTabs = nil
	a.recentFiles = nil
	a.documents = nil
	a.active = noDocument
	a.panes.reset()
	a.caretWord = caretWordState{}
	a.setNotice(toast{})
	a.setBrief(toast{})
	a.bumpTree()
	a.bumpIgnore()
	a.bumpGitStatus()
	a.bumpDocs()
	a.restoreSession()
	return nil
}

// childPaths lists a directory the first time it is asked for.
func (a *App) childPaths(dir string) []string {
	if paths, listed := a.children[dir]; listed {
		return paths
	}
	entries, err := workspace.ListDir(a.root, dir)
	if err != nil {
		a.setNotice(toast{title: locales.FolderReadFailed(), detail: err.Error()})
		a.children[dir] = nil
		return nil
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		a.entries[entry.Path] = entry
		paths = append(paths, entry.Path)
	}
	a.children[dir] = paths
	a.askIgnored(dir)
	return paths
}

// openFile shows a file in a tab, reusing the tab it already has.
func (a *App) openFile(relPath string) {
	a.closeOutline()
	a.leaveGitView()
	if a.session.restoring {
		a.session.preserveActive = true
	}
	index := slices.IndexFunc(a.documents, func(d *document) bool { return d.path == relPath })
	if index != noDocument {
		a.attachDocToFocusedPane(a.documents[index])
		a.recordRecentFile(relPath)
		a.setBrief(toast{})
		return
	}
	switch imageKindOf(relPath) {
	case imageKindRaster:
		a.openRasterImage(relPath)
		return
	case imageKindSVG:
		a.openSVGFile(relPath)
		return
	}
	file, err := workspace.ReadText(a.root, relPath)
	if err != nil {
		a.tell(openFailure(relPath, err))
		return
	}
	a.setBrief(toast{})
	d := newDocument(a.root, relPath, file)
	a.attachMarkdownActions(d)
	a.attachDefinitions(d)
	a.attachEditorMenu(d)
	if a.settings.MarkdownView == settings.MarkdownSource {
		d.setMarkdownView(markdownSource)
	}
	a.documents = append(a.documents, d)
	a.attachDocToFocusedPane(d)
	a.recordRecentFile(relPath)
	a.bumpDocs()
}

// openAt shows a file with the range from start to end selected.
func (a *App) openAt(relPath string, start editor.Pos, end editor.Pos) {
	a.openFile(relPath)
	d := a.activeDocument()
	if d == nil || d.path != relPath {
		return
	}
	a.chooseTab(a.active)
	d.reveal(start, end)
}

// openStandaloneFile opens a file outside a workspace root as an editable
// tab (or routes it into the open workspace when it sits inside a.root).
func (a *App) openStandaloneFile(rawPath string) {
	absPath, err := filepath.Abs(rawPath)
	if err != nil {
		a.tell(openFailure(rawPath, err))
		return
	}
	absPath = filepath.Clean(absPath)
	if a.root != "" {
		if relPath, ok := insideProject(a.root, absPath); ok {
			a.openFile(relPath)
			return
		}
	}
	a.closeOutline()
	a.leaveGitView()
	if a.session.restoring {
		a.session.preserveActive = true
	}
	for _, d := range a.documents {
		if !d.outsideWorkspace() || !sameFolder(d.path, absPath) {
			continue
		}
		if d.external {
			d.external = false
			d.savedOutside = true
			if d.editor != nil {
				d.editor.ReadOnly = false
			}
		}
		a.attachDocToFocusedPane(d)
		a.setBrief(toast{})
		a.bumpDocs()
		return
	}
	switch imageKindOf(absPath) {
	case imageKindRaster:
		a.openStandaloneRasterImage(absPath)
		return
	case imageKindSVG:
		a.openStandaloneSVGFile(absPath)
		return
	}
	file, err := workspace.ReadExternalText(absPath)
	if err != nil {
		a.tell(openFailure(absPath, err))
		return
	}
	d := newDocument(filepath.Dir(absPath), filepath.Base(absPath), file)
	d.setPath(absPath)
	d.savedOutside = true
	d.editor.Label = absPath
	a.attachMarkdownActions(d)
	a.attachDefinitions(d)
	a.attachEditorMenu(d)
	if a.settings.MarkdownView == settings.MarkdownSource {
		d.setMarkdownView(markdownSource)
	}
	a.setBrief(toast{})
	a.documents = append(a.documents, d)
	a.attachDocToFocusedPane(d)
	a.bumpDocs()
}

// openStandaloneFileAtLine opens a standalone file requested from the OS or
// Finder, dismissing transient overlays and optionally jumping to line/col.
func (a *App) openStandaloneFileAtLine(rawPath string, line int, col int) {
	absPath, err := filepath.Abs(rawPath)
	if err != nil {
		a.tell(openFailure(rawPath, err))
		return
	}
	absPath = filepath.Clean(absPath)
	a.dismissOverlaysForOpen()
	a.openStandaloneFile(absPath)
	d := a.activeDocument()
	if d == nil || !sameFolder(d.path, absPath) {
		return
	}
	a.chooseTab(a.active)
	if line > 0 && d.editor != nil {
		d.scrollPending = false
		pos := positionForLineCol(d.editor.Buffer, line, col)
		d.reveal(pos, pos)
		if tab := a.focusedPane().activeTab(); tab != nil && tab.doc == d {
			tab.markdownView = d.markdownView
		}
		return
	}
	if !d.showsPreview() && !d.showsSVGPreview() {
		a.focusActiveEditor()
	}
}

// openFileAtLine opens a workspace file requested from the CLI or OS,
// dismissing transient overlays and optionally jumping to a 1-based line and
// column.
func (a *App) openFileAtLine(relPath string, line int, col int) {
	a.dismissOverlaysForOpen()
	a.openFile(relPath)
	d := a.activeDocument()
	if d == nil || d.path != relPath {
		return
	}
	a.chooseTab(a.active)
	if line > 0 && d.editor != nil {
		d.scrollPending = false
		pos := positionForLineCol(d.editor.Buffer, line, col)
		d.reveal(pos, pos)
		if tab := a.focusedPane().activeTab(); tab != nil && tab.doc == d {
			tab.markdownView = d.markdownView
		}
		return
	}
	a.focusActiveEditor()
}

// dismissOverlaysForOpen clears popovers and modals so a file opened from the
// CLI or OS is immediately visible.
func (a *App) dismissOverlaysForOpen() {
	a.setSettingsOpen(false)
	a.files.setOpen(false)
	a.hideQuickOpen()
	a.closeOutline()
	a.closeProjectSymbols()
	a.closeReferences()
	if a.pathPopover != nil {
		a.pathPopover.Set(false)
	}
	for _, leaf := range a.panes.leaves() {
		leaf.setTabsMenu(false)
	}
}

// refreshWindow asks the native window to redraw after state changes made on
// the main thread outside an input event.
func (a *App) refreshWindow() {
	bumpSignal(a.updaterRevSig)
	if a.window != nil {
		a.window.Update(func() {})
	}
}

func (a *App) activeDocument() *document {
	if a.active == noDocument {
		return nil
	}
	return a.documents[a.active]
}

// activeTextDocument returns the shown document when it has an editor.
func (a *App) activeTextDocument() *document {
	d := a.activeDocument()
	if d == nil || d.editor == nil {
		return nil
	}
	return d
}

// save writes a document, refusing to replace a version it has not seen.
func (a *App) save(d *document) error {
	if d.external || d.editor == nil || d.untitled {
		return nil
	}
	if d.conflict != conflictNone {
		return fmt.Errorf("save %q: %w", d.path, errUnresolvedConflict)
	}
	data, err := d.content()
	if err != nil {
		return err
	}
	if d.savedOutside {
		digest, err := workspace.OverwriteExternalText(d.path, data)
		if err != nil {
			return err
		}
		d.markSaved(digest)
		if d.isSVG() {
			d.image.size = int64(len(data))
		}
		return nil
	}
	digest, err := workspace.WriteText(a.root, d.path, data, d.digest)
	if errors.Is(err, workspace.ErrChangedOnDisk) {
		a.reconcile(d)
		return err
	}
	if err != nil {
		return err
	}
	d.markSaved(digest)
	if d.isSVG() {
		d.image.size = int64(len(data))
	}
	return nil
}

func (a *App) saveActive() {
	d := a.activeDocument()
	if d == nil {
		return
	}
	if d.untitled {
		a.promptSaveUntitled(d, false)
		return
	}
	if err := a.save(d); err != nil {
		a.setNotice(saveFailure(d.name(), err))
	}
}

// saveAll saves every modified document and reports whether all were saved.
func (a *App) saveAll() bool {
	saved := true
	for _, d := range a.documents {
		if !d.modified() {
			continue
		}
		if err := a.save(d); err != nil {
			a.setNotice(saveFailure(d.name(), err))
			saved = false
		}
	}
	return saved
}

// closeActiveTab handles the File menu's close command. Dismiss dialogs in
// reverse drawing order, then the visible panel, before touching a document.
func (a *App) closeActiveTab() {
	switch {
	case a.askCloseWindow:
		a.setAskCloseWindow(false)
	case a.askCloseTab:
		a.setAskCloseTab(false)
		a.closingDocument = nil
		a.pendingClose = nil
	case a.files.open:
		a.files.setOpen(false)
	case a.settingsOpen:
		a.setSettingsOpen(false)
	case a.root != "" && a.references.open:
		a.closeReferences()
	case a.root != "" && a.projectSymbols.open:
		a.closeProjectSymbols()
	case a.outline.open:
		a.dismissOutline()
	case a.quick.open:
		a.hideQuickOpen()
	case a.showsChange():
		a.closeChange()
	case a.showsCommit():
		a.closeCommit()
	case a.pathPopover != nil && a.pathPopover.Peek():
		a.pathPopover.Set(false)
	default:
		pane := a.focusedPane()
		if pane.activeDoc() == nil {
			if a.panes.isSplit() {
				a.closePane(pane.id)
			}
			return
		}
		a.requestClosePaneTab(pane, pane.active)
	}
}

func (a *App) closeTab(d *document) {
	a.recordClosedTab(d)
	a.closeTabUnrecorded(d)
}

func (a *App) closeTabUnrecorded(d *document) {
	a.closeOutline()
	index := slices.Index(a.documents, d)
	if index == noDocument {
		return
	}
	a.documents = slices.Delete(slices.Clone(a.documents), index, index+1)
	a.removeDocFromAllPanes(d)
	if len(a.documents) == 0 {
		a.panes.reset()
		a.active = noDocument
	}
	a.treeSelected.Set("")
	a.notifyDocumentClosed(d)
	if d.image != nil {
		d.image.release()
	}
	a.bumpDocs()
}

// activeAfterClose returns the tab to show after the tab at closed went away.
func activeAfterClose(active int, closed int, remaining int) int {
	if remaining == 0 {
		return noDocument
	}
	if closed < active {
		return active - 1
	}
	return min(active, remaining-1)
}

// keepMine resolves a conflict by writing the buffer over the file on disk.
func (a *App) keepMine(d *document) {
	data, err := d.content()
	if err != nil {
		a.setNotice(saveFailure(d.name(), err))
		return
	}
	digest, err := workspace.OverwriteText(a.root, d.path, data)
	if err != nil {
		a.setNotice(saveFailure(d.name(), err))
		return
	}
	d.markSaved(digest)
	if d.isSVG() {
		d.image.size = int64(len(data))
	}
}

// useDisk resolves a conflict by dropping the buffer's edits for the file on
// disk, or closing the tab when the file is gone.
func (a *App) useDisk(d *document) {
	if d.conflict == conflictRemoved {
		a.closeTab(d)
		return
	}
	d.reload(d.disk)
}

// applyFileEvents brings the tree and the open documents up to date with
// changes on disk.
func (a *App) applyFileEvents(events []mygo.FileEvent) {
	if slices.ContainsFunc(events, changesTree) {
		a.invalidateFileTree()
	}
	for _, d := range a.documents {
		a.reconcile(d)
	}
	a.scheduleChangesRefresh()
	a.scheduleTreeStatus()
}

func changesTree(event mygo.FileEvent) bool {
	return event.Op != mygo.FileWrite
}

// reconcile compares a document with its file: a document without unsaved
// edits follows the file, and one with unsaved edits shows a conflict rather
// than losing either version.
func (a *App) reconcile(d *document) {
	if d.outsideWorkspace() || d.untitled {
		return
	}
	if d.isRasterImage() {
		a.reconcileImage(d)
		return
	}
	file, err := workspace.ReadText(a.root, d.path)
	if errors.Is(err, fs.ErrNotExist) {
		d.setConflict(conflictRemoved)
		return
	}
	if err != nil {
		a.setNotice(toast{title: locales.FileReadFailed(d.name()), detail: err.Error()})
		return
	}
	if d.isSVG() {
		d.image.size = int64(len(file.Text))
	}
	if file.Digest == d.digest {
		d.setConflict(conflictNone)
		d.disk = workspace.TextFile{}
		return
	}
	data, err := d.content()
	if err != nil {
		a.setNotice(toast{title: locales.FileReadFailed(d.name()), detail: err.Error()})
		return
	}
	switch {
	case workspace.DigestOf(data) == file.Digest:
		d.markSaved(file.Digest)
	case d.modified():
		d.setConflict(conflictChanged)
		d.disk = file
	default:
		d.reload(file)
	}
}

// watch follows the workspace until ctx ends. It asks only for hints, which
// keep no snapshot of the tree in memory: any hint re-reads the open documents
// and the directories shown. The goroutine it starts is owned by the open
// folder: opening another folder cancels ctx, and quitting the app stops the
// watcher.
func (a *App) watch(ctx context.Context, root string) error {
	watcher, err := mygo.WatchFiles(ctx, root, mygo.FileWatchOptions{
		Recursive: true,
		HintsOnly: true,
		Ignore: func(relPath string, _ bool) bool {
			return workspace.IsIgnored(relPath)
		},
	})
	if err != nil {
		return fmt.Errorf("watch folder %q: %w", root, err)
	}
	go a.followWatcher(ctx, watcher)
	return nil
}

func (a *App) followWatcher(ctx context.Context, watcher *mygo.FileWatcher) {
	for {
		events, err := watcher.Next(ctx)
		if err != nil {
			a.watchEnded(ctx, watcher.Root(), err)
			return
		}
		a.window.Update(func() {
			if ctx.Err() == nil {
				a.applyFileEvents(events)
			}
		})
	}
}

// watchEnded reports a watch that stopped while its folder is still open.
func (a *App) watchEnded(ctx context.Context, root string, err error) {
	if ctx.Err() != nil || errors.Is(err, io.EOF) {
		return
	}
	a.window.Update(func() {
		a.setNotice(toast{title: locales.LiveUpdatesStopped(), detail: fmt.Sprintf("%s: %v", root, err)})
	})
}

func (a *App) displayBranch() string {
	if a.review.head.Branch != "" {
		return a.review.head.Branch
	}
	return a.branch
}

// readGitBranch reads the repository's current branch name directly from
// .git/HEAD (handling subdirectories and linked worktrees) without spawning git.
func readGitBranch(root string) string {
	dir := root
	for {
		gitPath := filepath.Join(dir, ".git")
		info, err := os.Stat(gitPath)
		if err == nil {
			gitDir := gitPath
			if !info.IsDir() {
				raw, err := os.ReadFile(gitPath)
				if err != nil {
					return ""
				}
				line := strings.TrimSpace(string(raw))
				target, ok := strings.CutPrefix(line, "gitdir:")
				if !ok {
					return ""
				}
				target = strings.TrimSpace(target)
				if !filepath.IsAbs(target) {
					target = filepath.Join(dir, target)
				}
				gitDir = target
			}
			headBytes, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
			if err != nil {
				return ""
			}
			head := strings.TrimSpace(string(headBytes))
			if branch, ok := strings.CutPrefix(head, "ref: refs/heads/"); ok {
				return branch
			}
			if len(head) >= 7 {
				return head[:7]
			}
			return ""
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
