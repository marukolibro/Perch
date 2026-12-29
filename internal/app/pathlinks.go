package app

import (
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/locales"
)

const (
	folderListWidth     float32 = 280
	folderListRowHeight float32 = 28
	folderListMaxHeight float32 = 340
)

// folderListState is the list a part of the path bar opens: the folder it
// shows, which a click on a folder in it changes, and the part it opened from.
type folderListState struct {
	openSig   *ui.Signal[bool]
	anchorSig *ui.Signal[string]
	folderSig *ui.Signal[string]
}

func (f *folderListState) initSignals() {
	if f.openSig == nil {
		f.openSig = ui.NewSignal(false)
	}
	if f.anchorSig == nil {
		f.anchorSig = ui.NewSignal("")
	}
	if f.folderSig == nil {
		f.folderSig = ui.NewSignal("")
	}
}

func (f *folderListState) close() {
	f.initSignals()
	f.openSig.Set(false)
	f.anchorSig.Set("")
	f.folderSig.Set("")
}

// pathLinksView shows a project file's path as parts that open the folder
// they are in, as the file tree lists it, with the part chosen marked.
func (a *App) pathLinksView(relPath string) {
	parts := strings.Split(relPath, "/")
	ui.Row().Style(style.MinWidth(0), style.Overflow(style.ClipX), style.Gap(1), style.Align(style.Center)).Children(func() {
		for index := range parts {
			if index > 0 {
				ui.Text("›").Style(style.FontSize(smallFontSize), style.TextColor(func() style.Color { return a.currentPalette().muted }), style.Margin(0, 3))
			}
			a.pathLinkView(strings.Join(parts[:index+1], "/"), index == len(parts)-1)
		}
	})
}

// pathLinkView builds one part of the path and the folder list it opens.
func (a *App) pathLinkView(partPath string, isFile bool) {
	f := &a.folderList
	f.initSignals()
	button := ui.ButtonBase().Key(partPath).Style(
		style.Shrink(1),
		style.MinWidth(0),
		style.Padding(2, 4),
		style.Radius(radiusSmall),
		hoverBg(func() style.Color { return a.currentPalette().hover }),
		style.Dynamic(func() style.Attr {
			if f.openSig.Get() && f.anchorSig.Get() == partPath {
				return style.Background(a.currentPalette().hover)
			}
			return style.Attr{}
		}),
	).Label(path.Base(partPath)).OnClick(func() {
		a.openFolderList(partPath)
	})
	button.Children(func() {
		ui.Text(path.Base(partPath)).Style(
			style.FontSize(smallFontSize),
			style.TextColor(func() style.Color {
				if isFile {
					return a.currentPalette().text
				}
				return a.currentPalette().muted
			}),
			style.MinWidth(0),
			style.MaxLines(1),
		)
	})
	ui.Show(func() bool { return f.openSig.Get() && f.anchorSig.Get() == partPath }, func() {
		a.pathPopover = f.openSig
		ui.OnCleanup(func() {
			if a.pathPopover == f.openSig {
				a.pathPopover = nil
			}
		})
		ui.Popover(button, f.openSig, func(_ ui.Element) {
			a.folderListView()
		})
	})
}

// openFolderList lists the folder a part of the path is in.
func (a *App) openFolderList(partPath string) {
	f := &a.folderList
	f.initSignals()
	f.anchorSig.Set(partPath)
	f.folderSig.Set(path.Dir(partPath))
	f.openSig.Set(true)
}

// folderListView shows the listed folder's name, a way up, and its entries.
func (a *App) folderListView() {
	f := &a.folderList
	f.initSignals()
	entriesMemo := ui.NewMemoFunc(func() []string {
		a.treeVersion.Get()
		folder := f.folderSig.Get()
		if folder == "" {
			return nil
		}
		return a.childPaths(folder)
	}, nil)
	ui.Column().Style(style.Width(folderListWidth)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Padding(2, 4, 6, 4), style.Align(style.Center)).Children(func() {
			ui.Show(func() bool { return f.folderSig.Get() != "." && f.folderSig.Get() != "" }, func() {
				up := ui.ButtonBase().Style(
					style.Width(20), style.Height(20),
					style.Align(style.Center), style.Justify(style.Center),
					style.Radius(radiusSmall),
					hoverBg(func() style.Color { return a.currentPalette().hover }),
				).Label(locales.ParentFolder()).Tooltip(locales.ParentFolder()).OnClick(func() {
					f.folderSig.Set(path.Dir(f.folderSig.Peek()))
				})
				up.Children(func() {
					ui.Text("‹").Style(style.FontSize(smallFontSize+2), style.TextColor(func() style.Color { return a.currentPalette().muted }))
				})
			})
			ui.Text(a.folderListTitle).Style(
				style.FontSize(smallFontSize-1),
				style.FontWeight(600),
				style.TextColor(func() style.Color { return a.currentPalette().muted }),
				style.MaxLines(1),
				style.Shrink(1),
			)
		})
		ui.Show(func() bool { return len(entriesMemo.Get()) == 0 }, func() {
			ui.Text(locales.EmptyFolder()).Style(
				style.FontSize(smallFontSize-1),
				style.TextColor(func() style.Color { return a.currentPalette().muted }),
				style.Padding(8),
			)
		}, func() {
			ui.List(entriesMemo, func(entry string) string { return entry }, func(entry string, _ ui.ListRow) {
				a.folderListRow(entry)
			}).RowHeight(folderListRowHeight).Style(
				style.Width(style.Fill),
				style.Height(func() style.Length {
					return style.Px(min(folderListMaxHeight, float32(len(entriesMemo.Get()))*folderListRowHeight))
				}),
			)
		})
	})
}

// folderListTitle names the listed folder, the project by its folder's name.
func (a *App) folderListTitle() string {
	folder := a.folderList.folderSig.Get()
	if folder == "." {
		return filepath.Base(a.rootSig.Get())
	}
	return folder
}

// folderListRow builds one entry, marked when it is the part the list opened from.
func (a *App) folderListRow(entry string) {
	isDir := a.entries[entry].IsDir
	row := ui.ButtonBase().Style(
		style.Width(style.Fill),
		style.Height(folderListRowHeight),
		style.Gap(7),
		style.Padding(0, 8),
		style.Radius(radiusControl),
		style.Justify(style.Start),
		style.Align(style.Center),
		hoverBg(func() style.Color { return a.currentPalette().hover }),
		style.Dynamic(func() style.Attr {
			if entry == a.folderList.anchorSig.Get() {
				return style.Background(a.currentPalette().hover)
			}
			return style.Attr{}
		}),
	).Label(path.Base(entry)).OnClick(func() {
		a.chooseFolderListEntry(entry)
	})
	row.Children(func() {
		a.treeIconView(entry, isDir)
		ui.Text(path.Base(entry)).Style(style.FontSize(smallFontSize), style.MaxLines(1), style.Shrink(1))
		if isDir {
			ui.Spacer()
			ui.Text("›").Style(style.FontSize(smallFontSize), style.TextColor(func() style.Color { return a.currentPalette().muted }))
		}
	})
}

// chooseFolderListEntry goes into a folder, or opens a file and closes the list.
func (a *App) chooseFolderListEntry(entry string) {
	if a.entries[entry].IsDir {
		a.folderList.folderSig.Set(entry)
		return
	}
	a.folderList.close()
	a.openFile(entry)
}
