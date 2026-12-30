package app

import (
	"cmp"
	"errors"
	"io/fs"
	"math"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/marukolibro/Perch/internal/workspace"
	"github.com/marukolibro/Perch/locales"
)

// inlineCreateItem is a virtual tree node used while creating a file or folder inline.
const inlineCreateItem = "\x00inline-create"

// fileAction is what the open file tree dialog does.
type fileAction uint8

const (
	fileActionNone fileAction = iota
	fileActionNewFile
	fileActionNewFolder
	fileActionRename
	fileActionTrash
)

// fileTreeState is the dialog the file tree opens.
type fileTreeState struct {
	action fileAction
	// target is the row's path, or "." for the project root.
	target string
	// isDir is the kind of target when the dialog opened, to notice a target
	// that changed before the operation runs.
	isDir   bool
	open    bool
	name    string
	failure string
	inputEl ui.Element
	// selectName selects the prefilled name once the field has the keyboard,
	// so that typing replaces it.
	selectName bool
	// unsaved counts the open tabs with edits that a trash would discard.
	unsaved int

	openSig    *ui.Signal[bool]
	nameSig    *ui.Signal[string]
	failureSig *ui.Signal[string]
	revSig     *ui.Signal[uint64]
}

func (f *fileTreeState) initSignals() {
	if f.openSig == nil {
		f.openSig = ui.NewSignal(f.open)
	}
	if f.nameSig == nil {
		f.nameSig = ui.NewSignal(f.name)
	}
	if f.failureSig == nil {
		f.failureSig = ui.NewSignal(f.failure)
	}
	if f.revSig == nil {
		f.revSig = ui.NewSignal[uint64](0)
	}
}

func (f *fileTreeState) bump() {
	f.initSignals()
	f.revSig.Set(f.revSig.Peek() + 1)
}

func (f *fileTreeState) setOpen(open bool) {
	f.initSignals()
	f.open = open
	f.openSig.Set(open)
	f.bump()
}

func (f *fileTreeState) setName(name string) {
	f.initSignals()
	f.name = name
	f.nameSig.Set(name)
}

func (f *fileTreeState) setFailure(failure string) {
	f.initSignals()
	f.failure = failure
	f.failureSig.Set(failure)
}

func (f *fileTreeState) reset() {
	f.initSignals()
	f.action = fileActionNone
	f.target = ""
	f.isDir = false
	f.selectName = false
	f.unsaved = 0
	f.setOpen(false)
	f.setName("")
	f.setFailure("")
}

var (
	errNameEmpty   = errors.New("the name is empty")
	errNameInvalid = errors.New("the name contains a path separator or a NUL byte")
	errNameDot     = errors.New("the name is a dot path")
)

// validFileName checks a name typed in the file tree dialog.
func validFileName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errNameEmpty
	case strings.ContainsRune(name, '/'), strings.ContainsRune(name, 0),
		filepath.Separator != '/' && strings.ContainsRune(name, filepath.Separator):
		return errNameInvalid
	case name == ".", name == "..":
		return errNameDot
	default:
		return nil
	}
}

// nameFailure says in plain words why a typed name is refused.
func nameFailure(err error) string {
	switch {
	case errors.Is(err, errNameEmpty):
		return locales.NameEmpty()
	case errors.Is(err, errNameInvalid):
		return locales.NameInvalid()
	case errors.Is(err, errNameDot):
		return locales.NameDot()
	case errors.Is(err, fs.ErrExist):
		return locales.NameExists()
	default:
		return ""
	}
}

// fileMenuIcons are the pictures of the file tree's menu.
type fileMenuIcons struct {
	newFile   *mygo.MenuIcon
	newFolder *mygo.MenuIcon
	rename    *mygo.MenuIcon
	trash     *mygo.MenuIcon
	copyPath  *mygo.MenuIcon
	copyLink  *mygo.MenuIcon
	reveal    *mygo.MenuIcon
	locate    *mygo.MenuIcon
	browser   *mygo.MenuIcon
}

// menuIcons makes the menu's pictures the first time the menu opens.
var menuIcons = sync.OnceValue(func() fileMenuIcons {
	return fileMenuIcons{
		newFile: mustMenuIcon(iconFilePlus), newFolder: mustMenuIcon(iconFolderPlus), rename: mustMenuIcon(iconPencil),
		trash: mustMenuIcon(iconTrash), copyPath: mustMenuIcon(iconCopy), copyLink: mustMenuIcon(iconLink),
		reveal: mustMenuIcon(iconReveal), locate: mustMenuIcon(iconLocate), browser: mustMenuIcon(iconBrowser),
	}
})

// mustMenuIcon makes a menu picture of an icon built into Perch.
func mustMenuIcon(icon *ui.SVG) *mygo.MenuIcon {
	made, err := mygo.NewMenuIconSVG(icon, true)
	if err != nil {
		panic("app: make a menu icon: " + err.Error())
	}
	return made
}

// fileMenu fills the context menu of a tree row, or of the project root.
func (a *App) fileMenu(m *ui.Menu, target string) {
	icons := menuIcons()
	if target != "." && !a.entries[target].IsDir {
		m.Item(locales.OpenInSplitRight()).OnClick(func() {
			a.openFileInSplit(target, axisHorizontal)
		})
		m.Item(locales.OpenInSplitDown()).OnClick(func() {
			a.openFileInSplit(target, axisVertical)
		})
		m.Separator()
	}
	m.Item(locales.FileMenuNewFile()).Icon(icons.newFile).OnClick(func() {
		a.startCreate(fileActionNewFile, target)
	})
	m.Item(locales.FileMenuNewFolder()).Icon(icons.newFolder).OnClick(func() {
		a.startCreate(fileActionNewFolder, target)
	})
	m.Separator()
	m.Item(locales.FileMenuCopyPath()).Icon(icons.copyPath).OnClick(func() {
		a.copyText(a.fullPath(target))
	})
	if target != "." {
		m.Item(locales.FileMenuCopyRelativePath()).Icon(icons.copyLink).OnClick(func() {
			a.copyText(target)
		})
	}
	m.Item(revealLabel(runtime.GOOS)).Icon(icons.reveal).OnClick(func() {
		a.revealInFolder(target)
	})
	if target != "." && !a.entries[target].IsDir && isHTMLPath(target) {
		m.Item(locales.OpenInBrowser()).Icon(icons.browser).OnClick(func() {
			a.openPathInBrowser(target)
		})
	}
	if target == "." {
		return
	}
	m.Separator()
	m.Item(locales.FileMenuRename()).Icon(icons.rename).OnClick(func() {
		a.startRename(target)
	})
	m.Item(locales.FileMenuTrash()).Icon(icons.trash).IconColor(a.currentPalette().danger).Danger().OnClick(func() {
		a.askTrash(target)
	})
}

// fullPath returns where a path relative to the workspace is on the machine.
func (a *App) fullPath(target string) string {
	if target == "." {
		return a.root
	}
	return filepath.Join(a.root, filepath.FromSlash(target))
}

// revealLabel names the file manager of the platform.
func revealLabel(goos string) string {
	switch goos {
	case "darwin":
		return locales.FileMenuReveal()
	case "windows":
		return locales.FileMenuRevealExplorer()
	default:
		return locales.FileMenuRevealFolder()
	}
}

// revealInFolder shows a file or folder in the system's file manager.
func (a *App) revealInFolder(target string) {
	if target != "." {
		if _, err := workspace.Stat(a.root, target); err != nil {
			a.tell(openFailure(target, err))
			return
		}
	}
	mygo.Shell.ShowItemInFolder(a.fullPath(target))
}

// startCreate opens the name dialog for a new file or folder, checking that the
// row it belongs to still is what it was.
func (a *App) startCreate(action fileAction, target string) {
	entry, err := workspace.Stat(a.root, target)
	if err != nil {
		a.tell(openFailure(target, err))
		return
	}
	a.openNameDialog(action, target, entry.IsDir, "")
}

// fileTreeToolbarView builds the buttons over the file tree: new items go in
// the chosen folder, or beside the chosen file, or at the top.
func (a *App) fileTreeToolbarView() {
	neverActive := func() bool { return false }
	a.pathBarButton(symFilePlus, locales.FileMenuNewFile(), neverActive, func() {
		a.startCreate(fileActionNewFile, cmp.Or(a.selectedTreePath(), "."))
	})
	a.pathBarButton(symFolderPlus, locales.FileMenuNewFolder(), neverActive, func() {
		a.startCreate(fileActionNewFolder, cmp.Or(a.selectedTreePath(), "."))
	})
	ui.Show(func() bool {
		a.docsRevSig.Get()
		d := a.activeDocument()
		return d != nil && !d.outsideWorkspace() && !d.untitled
	}, func() {
		a.pathBarButton(symLocate, locales.MenuRevealInTree(), neverActive, func() {
			if d := a.activeDocument(); d != nil && !d.outsideWorkspace() && !d.untitled {
				a.revealInTree(d.path)
			}
		})
	})
	a.pathBarButton(symRefresh, locales.RefreshFileTree(), neverActive, func() {
		a.refreshFileTree()
	})
	a.pathBarButton(symCollapse, locales.CollapseAll(), neverActive, func() {
		a.collapseFileTree()
	})
}

// revealActiveFile shows and selects the active workspace file in the file tree.
func (a *App) revealActiveFile() {
	if a.root == "" {
		return
	}
	d := a.activeDocument()
	if d == nil || d.outsideWorkspace() || d.untitled {
		return
	}
	a.revealInTree(d.path)
}

// revealInTree opens the sidebar's file tree, expands every folder above
// relPath, and schedules selection and scrolling once the outline builds.
func (a *App) revealInTree(relPath string) {
	if a.root == "" || relPath == "" || relPath == "." {
		return
	}
	a.switchSidebarTab(sidebarFiles)
	a.expandTreeTo(path.Dir(relPath))
	a.setPendingReveal(relPath)
}

// startRename opens the name dialog with the current name, selected.
func (a *App) startRename(target string) {
	if target == "." {
		return
	}
	entry, err := workspace.Stat(a.root, target)
	if err != nil {
		a.tell(openFailure(target, err))
		return
	}
	a.openNameDialog(fileActionRename, target, entry.IsDir, path.Base(target))
}

// inlineCreateDir returns the folder showing an inline create input, if any.
func (a *App) inlineCreateDir() (string, bool) {
	f := &a.files
	if !f.open || (f.action != fileActionNewFile && f.action != fileActionNewFolder) {
		return "", false
	}
	if f.isDir {
		return f.target, true
	}
	return path.Dir(f.target), true
}

func (a *App) isRenamingItem(item string) bool {
	f := &a.files
	return f.open && f.action == fileActionRename && f.target == item
}

// cancelFileEdit dismisses an active inline file-tree create or rename input.
func (a *App) cancelFileEdit() {
	f := &a.files
	if f.action == fileActionTrash {
		return
	}
	f.action = fileActionNone
	f.selectName = false
	f.setFailure("")
	f.setOpen(false)
	a.bumpTree()
}

// openNameDialog starts an inline file-tree input for creating or renaming.
func (a *App) openNameDialog(action fileAction, target string, isDir bool, name string) {
	a.switchSidebarTab(sidebarFiles)
	switch {
	case action == fileActionRename:
		a.expandTreeTo(path.Dir(target))
	case isDir:
		a.expandTreeTo(target)
	default:
		a.expandTreeTo(path.Dir(target))
	}
	f := &a.files
	f.initSignals()
	f.action = action
	f.target = target
	f.isDir = isDir
	f.selectName = name != ""
	f.unsaved = 0
	f.setName(name)
	f.setFailure("")
	f.setOpen(true)
	a.bumpTree()
}

// askTrash confirms moving a file or folder to the Trash, naming the tabs whose
// edits the move would discard.
func (a *App) askTrash(target string) {
	if target == "." {
		return
	}
	if _, err := workspace.Stat(a.root, target); err != nil {
		a.tell(openFailure(target, err))
		return
	}
	f := &a.files
	f.initSignals()
	f.action = fileActionTrash
	f.target = target
	f.isDir = false
	f.selectName = false
	f.unsaved = a.unsavedTabs(target)
	f.setName("")
	f.setFailure("")
	f.setOpen(true)
}

// removesDocument reports whether trashing target would remove an open file.
func removesDocument(target string, documentPath string) bool {
	return documentPath == target || strings.HasPrefix(documentPath, target+"/")
}

// unsavedTabs counts the open tabs with edits that trashing target would
// discard.
func (a *App) unsavedTabs(target string) int {
	count := 0
	for _, d := range a.documents {
		if !d.outsideWorkspace() && !d.untitled && d.modified() && removesDocument(target, d.path) {
			count++
		}
	}
	return count
}

// fileDialogView shows the file tree's trash confirmation dialog. Create and
// rename edit directly inline inside the file tree rows.
func (a *App) fileDialogView() {
	ui.Watch(a.files.openSig.Get, func(open bool, _ bool) {
		a.files.open = open
	})
	ui.Watch(a.files.nameSig.Get, func(name string, _ string) {
		a.files.name = name
	})
	ui.DynamicOn(func() bool {
		a.files.revSig.Get()
		return a.files.action == fileActionTrash
	}, func(trash bool) {
		if trash {
			a.trashDialogView()
		}
	})
}

// inlineFileNameInput renders the compact in-place text input inside a file tree row.
func (a *App) inlineFileNameInput() {
	ui.Shortcut(0, ui.KeyEscape, func() {
		a.cancelFileEdit()
	})
	input := ui.TextInput(a.files.nameSig).
		Placeholder(locales.FileNameLabel()).
		OnSubmit(func() { a.submitFileName() })
	input.Ref(&a.files.inputEl)
	input.Label(locales.FileNameLabel()).AutoFocus().Style(
		s.Grow(1),
		s.Shrink(1),
		s.MinWidth(0),
		s.Height(24),
		s.FontSize(smallFontSize+0.5),
		s.Padding(0, 6),
		s.Radius(radiusSmall),
	)
	ui.Effect(func() {
		a.files.revSig.Get()
		if a.files.openSig.Get() && a.files.selectName {
			a.files.selectName = false
			input.SetTextSelection(0, math.MaxInt)
		}
	})
}

// trashDialogView asks before moving an item to the Trash.
func (a *App) trashDialogView() {
	titleFn := func() string {
		a.files.revSig.Get()
		return locales.TrashConfirmTitle(path.Base(a.files.target))
	}
	detailFn := func() string {
		a.files.revSig.Get()
		detail := locales.TrashConfirmDetail()
		if a.files.unsaved > 0 {
			detail += " " + locales.TrashUnsaved(a.files.unsaved)
		}
		return detail
	}
	ui.AlertDialog(a.files.openSig, titleFn, detailFn,
		ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.TrashAction(), Destructive: true, OnClick: func() {
			a.trashTarget()
		}},
	)
}

// submitFileName checks a typed name and runs the dialog's operation.
func (a *App) submitFileName() {
	name := strings.TrimSpace(a.files.nameSig.Peek())
	a.files.setName(name)
	if err := validFileName(name); err != nil {
		a.files.setFailure(nameFailure(err))
		a.files.inputEl.Focus()
		return
	}
	a.files.setFailure("")
	switch a.files.action {
	case fileActionNewFile:
		a.createFile(name)
	case fileActionNewFolder:
		a.createFolder(name)
	case fileActionRename:
		a.renameTarget(name)
	}
}

// openDocumentAt returns the open workspace document at relPath, or nil.
func (a *App) openDocumentAt(relPath string) *document {
	for _, d := range a.documents {
		if !d.outsideWorkspace() && !d.untitled && d.path == relPath {
			return d
		}
	}
	return nil
}

// destinationOpen reports whether a tab other than the renamed item's own
// shows relPath or a file inside it.
func (a *App) destinationOpen(oldPath string, relPath string) bool {
	for _, d := range a.documents {
		if d.outsideWorkspace() || d.untitled || removesDocument(oldPath, d.path) {
			continue
		}
		if removesDocument(relPath, d.path) {
			return true
		}
	}
	return false
}

// createFile creates a file in the target's folder and opens it.
func (a *App) createFile(name string) {
	dir, ok := a.createDir()
	if !ok {
		return
	}
	relPath := path.Join(dir, name)
	if a.openDocumentAt(relPath) != nil {
		a.files.setFailure(locales.FileAlreadyOpen())
		a.files.inputEl.Focus()
		return
	}
	if err := workspace.CreateFile(a.root, relPath); err != nil {
		a.createFailed(relPath, err)
		return
	}
	a.finishFileChange(dir)
	a.openFile(relPath)
	a.files.setOpen(false)
}

// createFolder creates a folder in the target's folder.
func (a *App) createFolder(name string) {
	dir, ok := a.createDir()
	if !ok {
		return
	}
	relPath := path.Join(dir, name)
	if a.openDocumentAt(relPath) != nil {
		a.files.setFailure(locales.FileAlreadyOpen())
		a.files.inputEl.Focus()
		return
	}
	if err := workspace.CreateDir(a.root, relPath); err != nil {
		a.createFailed(relPath, err)
		return
	}
	a.finishFileChange(dir)
	a.files.setOpen(false)
}

// createDir returns the folder a new item goes in, checking that the target
// still has the kind it had when the menu opened.
func (a *App) createDir() (string, bool) {
	entry, err := workspace.Stat(a.root, a.files.target)
	if err != nil {
		a.tell(openFailure(a.files.target, err))
		a.files.setOpen(false)
		return "", false
	}
	if entry.IsDir != a.files.isDir {
		name := path.Base(a.files.target)
		a.tell(toast{title: locales.TargetChanged(name), detail: locales.TargetChangedDetail()})
		a.files.setOpen(false)
		return "", false
	}
	if entry.IsDir {
		return a.files.target, true
	}
	return path.Dir(a.files.target), true
}

// createFailed says why a new item was not created, inline for a name that
// exists and in a toast for anything else.
func (a *App) createFailed(relPath string, err error) {
	if errors.Is(err, fs.ErrExist) {
		a.files.setFailure(locales.NameExists())
		a.files.inputEl.Focus()
		return
	}
	if errors.Is(err, fs.ErrNotExist) {
		a.tell(openFailure(a.files.target, err))
		a.files.setOpen(false)
		return
	}
	a.fileOperationFailed(locales.CreateFailed(path.Base(relPath)), err)
}

// renameTarget renames the dialog's target and moves its open tabs.
func (a *App) renameTarget(name string) {
	oldPath := a.files.target
	if oldPath == "." {
		return
	}
	newPath := path.Join(path.Dir(oldPath), name)
	if newPath == oldPath {
		a.files.setOpen(false)
		return
	}
	if _, err := workspace.Stat(a.root, oldPath); err != nil {
		a.tell(openFailure(oldPath, err))
		a.files.setOpen(false)
		return
	}
	if a.destinationOpen(oldPath, newPath) {
		a.files.setFailure(locales.FileAlreadyOpen())
		a.files.inputEl.Focus()
		return
	}
	if err := workspace.Rename(a.root, oldPath, newPath); err != nil {
		if errors.Is(err, fs.ErrExist) {
			a.files.setFailure(locales.NameExists())
			a.files.inputEl.Focus()
			return
		}
		if errors.Is(err, fs.ErrNotExist) {
			a.tell(openFailure(oldPath, err))
			a.files.setOpen(false)
			return
		}
		a.fileOperationFailed(locales.RenameFailed(path.Base(oldPath)), err)
		return
	}
	a.renameDocuments(oldPath, newPath)
	a.renameTreePaths(oldPath, newPath)
	a.finishFileChange(path.Dir(newPath))
	a.files.setOpen(false)
}

// renameDocuments makes open tabs follow a renamed file or folder, keeping
// their buffers and unsaved edits.
func (a *App) renameDocuments(oldPath string, newPath string) {
	for _, d := range a.documents {
		if d.outsideWorkspace() || d.untitled || !removesDocument(oldPath, d.path) {
			continue
		}
		previous := d.path
		d.setPath(newPath + strings.TrimPrefix(d.path, oldPath))
		if d.editor != nil {
			d.editor.Label = d.path
		}
		if d.markdownOptions != nil {
			dir := filepath.Join(a.root, filepath.FromSlash(path.Dir(d.path)))
			d.markdownOptions.LoadImage = markdown.FileImages(dir)
		}
		a.followFileKind(d, previous)
	}
	a.definition.back = renamedPlaces(a.definition.back, oldPath, newPath)
	a.definition.forward = renamedPlaces(a.definition.forward, oldPath, newPath)
	a.renameTrackedPaths(oldPath, newPath)
	a.bumpDocs()
}

// followFileKind shows a renamed document as what its new name says it is. A
// picture and a text cannot share a tab, so that change opens the file again,
// unless that would lose unsaved edits.
func (a *App) followFileKind(d *document, previous string) {
	if d.editor != nil && path.Base(previous) != path.Base(d.path) {
		text := d.editor.Buffer.String()
		d.editor.Buffer.SetLanguage(editor.LanguageForText(path.Base(d.path), text))
	}
	kind := imageKindOf(d.path)
	switch {
	case imageKindOf(previous) == kind:
	case d.editor == nil, kind == imageKindRaster && !d.modified():
		a.closeTabUnrecorded(d)
		a.openFile(d.path)
	case kind == imageKindSVG:
		d.image = &imageView{kind: imageKindSVG, size: int64(d.editor.Buffer.Len())}
		d.watchSVGBuffer()
	default:
		d.image = nil
	}
}

// renamedPlaces returns the places of a history with a rename applied.
func renamedPlaces(places []place, oldPath string, newPath string) []place {
	renamed := slices.Clone(places)
	for index, at := range renamed {
		if !at.external && removesDocument(oldPath, at.path) {
			renamed[index].path = newPath + strings.TrimPrefix(at.path, oldPath)
		}
	}
	return renamed
}

// renameTreePaths makes the tree's open folders follow a rename.
func (a *App) renameTreePaths(oldPath string, newPath string) {
	open := a.openTreePaths()
	a.treeExpanded.Clear()
	for _, dir := range open {
		if removesDocument(oldPath, dir) {
			dir = newPath + strings.TrimPrefix(dir, oldPath)
		}
		a.treeExpanded.Add(dir)
	}
	a.bumpTree()
}

// finishFileChange refreshes the tree at once rather than waiting for the
// watcher, and shows dir's new children.
func (a *App) finishFileChange(dir string) {
	a.expandTreeTo(dir)
	a.invalidateFileTree()
	a.treeSelected.Set("")
}

// refreshFileTree reads the tree again from disk, with its Git colors, for a
// change the watcher missed.
func (a *App) refreshFileTree() {
	a.invalidateFileTree()
	a.scheduleTreeStatus()
}

// invalidateFileTree leaves relisting and its ignore checks to the next read.
func (a *App) invalidateFileTree() {
	clear(a.children)
	clear(a.entries)
	a.bumpTree()
}

// collapseFileTree closes every folder, and lets go of a chosen row that the
// folders it was in now hide.
func (a *App) collapseFileTree() {
	a.treeExpanded.Clear()
	if path.Dir(a.selectedTreePath()) != "." {
		a.treeSelected.Set("")
	}
	a.bumpTree()
}

// pruneOpenTreePaths forgets missing folders without reading closed branches.
func (a *App) pruneOpenTreePaths() {
	for _, dir := range a.treeExpanded.Keys() {
		for item := dir; item != "."; item = path.Dir(item) {
			if a.children[path.Dir(item)] != nil && !a.entries[item].IsDir {
				a.treeExpanded.Delete(dir)
				break
			}
		}
	}
}

// expandTreeTo opens dir and its parent folders, so that a new item shows.
func (a *App) expandTreeTo(dir string) {
	for dir != "." && dir != "/" {
		a.treeExpanded.Add(dir)
		dir = path.Dir(dir)
	}
	a.bumpTree()
}

// openTreePaths returns the tree's open folders.
func (a *App) openTreePaths() []string {
	return a.treeExpanded.Keys()
}

// fileOperationFailed shows the toast of a file tree operation that failed
// after its name was accepted.
func (a *App) fileOperationFailed(title string, err error) {
	a.files.setOpen(false)
	detail := err.Error()
	if errors.Is(err, fs.ErrPermission) {
		detail = locales.CheckPermissions()
	}
	a.tell(toast{title: title, detail: detail})
}

// trashTarget moves the dialog's target to the system Trash and closes its
// tabs.
func (a *App) trashTarget() {
	target := a.files.target
	a.files.setOpen(false)
	if target == "." {
		return
	}
	if _, err := workspace.Stat(a.root, target); err != nil {
		a.tell(openFailure(target, err))
		return
	}
	if err := a.trashItem(a.fullPath(target)); err != nil {
		a.tell(toast{title: locales.TrashFailed(path.Base(target)), detail: err.Error()})
		return
	}
	a.closeTrashedDocuments(target)
	a.removeTreePaths(target)
	a.invalidateFileTree()
	a.treeSelected.Set("")
}

// closeTrashedDocuments closes the tabs of a trashed file or folder.
func (a *App) closeTrashedDocuments(target string) {
	var removed []*document
	for _, d := range a.documents {
		if !d.outsideWorkspace() && !d.untitled && removesDocument(target, d.path) {
			removed = append(removed, d)
		}
	}
	for _, d := range removed {
		a.closeTabUnrecorded(d)
	}
	a.removeTrackedPaths(target)
}

// removeTreePaths drops a trashed file or folder and its children from the
// tree's open folders.
func (a *App) removeTreePaths(target string) {
	open := a.openTreePaths()
	a.treeExpanded.Clear()
	for _, dir := range open {
		if !removesDocument(target, dir) {
			a.treeExpanded.Add(dir)
		}
	}
	a.bumpTree()
}
