package app

import (
	"log/slog"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/internal/review"
	"github.com/marukolibro/Perch/locales"
)

const (
	blameCardWidth    float32 = 340
	fileHistoryWidth  float32 = 380
	fileHistoryHeight float32 = 360
	// fileHistoryTitleHeight is the room of the popover's title.
	fileHistoryTitleHeight float32 = 30
	fileHistoryEmptyHeight float32 = 120
	pathBarButtonSize      float32 = 26
	pathBarIconFontSize    float32 = 15
)

// blameState is who last changed each line of a document, read while the
// person asks for it and let go when they stop.
type blameState struct {
	blame review.Blame
	// version is the version of the text the blame was read for.
	version uint64
	loading bool
	// pending is the hover waiting for the blame being read.
	pending *editor.HoverRequest
}

// fileHistory is the list of commits that changed one file, read a page at a
// time while its popover is open.
type fileHistory struct {
	open       bool
	path       string
	commits    []review.Commit
	loading    bool
	complete   bool
	failure    string
	generation uint64

	openSig *ui.Signal[bool]
	revSig  *ui.Signal[uint64]
}

func (h *fileHistory) initSignals() {
	if h.openSig == nil {
		h.openSig = ui.NewSignal(h.open)
	}
	if h.revSig == nil {
		h.revSig = ui.NewSignal[uint64](0)
	}
}

func (h *fileHistory) bump() {
	h.initSignals()
	h.revSig.Set(h.revSig.Peek() + 1)
}

func (h *fileHistory) setOpen(open bool) {
	h.initSignals()
	h.open = open
	h.openSig.Set(open)
	h.bump()
}

// inGit reports whether the open folder is in a Git work tree.
func (a *App) inGit() bool {
	return a.status.kinds != nil
}

// toggleBlame turns on or off the commit that shows when the pointer rests on a
// line of a document.
func (a *App) toggleBlame(d *document) {
	if d.blame != nil {
		d.blame = nil
		d.bumpBlameRev()
		return
	}
	d.blame = &blameState{}
	d.bumpBlameRev()
	a.readBlame(d)
}

// readBlame reads the blame of the document's text as it is now, off the main
// thread. The goroutine is owned by the open folder: closing it cancels the
// context.
func (a *App) readBlame(d *document) {
	state := d.blame
	if state == nil || state.loading || a.status.ctx == nil {
		return
	}
	state.loading = true
	ctx, root, relPath := a.status.ctx, a.root, d.path
	text, version := d.editor.Buffer.String(), d.editor.Buffer.Version()
	go func() {
		blame, err := review.BlameText(ctx, root, relPath, text)
		a.post(func() {
			if ctx.Err() == nil && d.blame == state {
				a.blameRead(d, blame, version, err)
			}
		})
	}()
}

func (a *App) blameRead(d *document, blame review.Blame, version uint64, err error) {
	state := d.blame
	state.loading = false
	if err != nil {
		slog.Warn("read blame", "path", d.path, "error", err)
		a.tell(toast{title: locales.BlameFailed(), detail: err.Error()})
		a.toggleBlame(d)
		return
	}
	state.blame, state.version = blame, version
	if pending := state.pending; pending != nil {
		state.pending = nil
		a.blameHover(d, *pending)
	}
}

// blameHover answers the editor's hover with the commit that last changed the
// line under the pointer, reading the blame again once the text has changed.
func (a *App) blameHover(d *document, request editor.HoverRequest) {
	state := d.blame
	if state == nil {
		return
	}
	if state.version != request.Version {
		state.pending = &request
		a.readBlame(d)
		return
	}
	buffer := d.editor.Buffer
	line := buffer.Pos(request.Offset).Line
	if line >= len(state.blame.Lines) {
		return
	}
	commit := state.blame.Commits[state.blame.Lines[line]]
	start := buffer.Offset(editor.Pos{Line: line})
	end := start + len(buffer.Line(line))
	d.editor.ShowHover(start, end, "", func() { a.blameCardView(commit, d.path) })
}

// blameCardView shows the commit that last changed a line.
func (a *App) blameCardView(commit review.BlameCommit, relPath string) {
	ui.Column().Style(s.Width(blameCardWidth), s.Gap(5), s.Padding(2, 0)).Children(func() {
		if commit.Uncommitted {
			ui.Text(locales.NotCommittedYet()).Style(s.FontWeight(600))
			return
		}
		ui.Text(commit.Summary).Style(s.FontWeight(600), s.MaxLines(2))
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(commit.Short).Style(
				s.Font("monospace"),
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.NoShrink(true),
			)
			ui.Text(commit.Author+" · "+relativeTime(commit.When, time.Now())).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
				s.Shrink(1),
			)
			ui.Spacer()
			ui.Button(locales.ViewCommit()).OnClick(func() {
				a.showCommitOf(review.Commit{
					Hash: commit.Hash, Short: commit.Short, Author: commit.Author, When: commit.When, Subject: commit.Summary,
				}, relPath)
			})
		})
	})
}

// showCommitOf turns to the Git page and shows a commit at one of its files.
func (a *App) showCommitOf(commit review.Commit, relPath string) {
	a.fileHistory.setOpen(false)
	a.showChanges()
	a.selectCommit(commit, relPath)
}

// openFileHistory lists the commits that changed a file.
func (a *App) openFileHistory(relPath string) {
	h := &a.fileHistory
	h.initSignals()
	h.generation++
	h.path = relPath
	h.commits = nil
	h.loading = false
	h.complete = false
	h.failure = ""
	h.setOpen(true)
	a.loadMoreFileHistory()
}

// loadMoreFileHistory reads the next page of a file's history off the main
// thread. The goroutine is owned by the open folder.
func (a *App) loadMoreFileHistory() {
	h := &a.fileHistory
	if h.loading || h.complete || a.status.ctx == nil {
		return
	}
	h.loading = true
	h.bump()
	ctx, root, relPath, skip, generation := a.status.ctx, a.root, h.path, len(h.commits), h.generation
	go func() {
		commits, err := review.FileLog(ctx, root, relPath, skip, historyPage)
		a.post(func() {
			if ctx.Err() == nil && a.fileHistory.generation == generation {
				a.fileHistoryLoaded(commits, err)
			}
		})
	}()
}

func (a *App) fileHistoryLoaded(commits []review.Commit, err error) {
	h := &a.fileHistory
	h.loading = false
	if err != nil {
		slog.Warn("read file history", "path", h.path, "error", err)
		h.failure = locales.HistoryFailed()
		h.bump()
		return
	}
	h.commits = append(h.commits, commits...)
	h.complete = len(commits) < historyPage
	h.bump()
}

// gitButtonsView puts the document's blame switch and history on its path bar.
func (a *App) gitButtonsView(d *document) {
	if d.outsideWorkspace() || d.untitled || a.root == "" || d.editor == nil || d.isRasterImage() {
		return
	}
	ui.Show(func() bool {
		a.gitStatusVersion.Get()
		return a.inGit()
	}, func() {
		a.pathBarButton(symBlame, locales.BlameLines(), func() bool {
			d.blameRevSig.Get()
			return d.blame != nil
		}, func() {
			a.toggleBlame(d)
		})
		h := &a.fileHistory
		ui.Watch(h.openSig.Get, func(open bool, _ bool) {
			h.open = open
		})
		button := a.pathBarButton(symHistory, locales.FileHistory(), func() bool {
			h.revSig.Get()
			d.pathSig.Get()
			return h.openSig.Get() && h.path == d.path
		}, func() {
			a.openFileHistory(d.path)
		})
		ui.Popover(button, h.openSig, func(_ ui.Element) {
			a.pathPopover = h.openSig
			a.fileHistoryView()
		})
	})
}

// pathBarButton builds a compact icon button shared by the path bar and file tree.
func (a *App) pathBarButton(icon chromeIcon, label string, activeFn func() bool, onClick func()) ui.Element {
	button := ui.ButtonBase().
		Role(ui.RoleButton).Label(label).Tooltip(label).
		Style(
			s.Width(pathBarButtonSize),
			s.Height(pathBarButtonSize),
			s.Radius(radiusSmall),
			s.Background(func() s.Color {
				if activeFn() {
					return a.currentPalette().accent.Alpha(0.14)
				}
				return s.Transparent
			}),
			hoverBg(func() s.Color {
				if activeFn() {
					return a.currentPalette().accent.Alpha(0.14)
				}
				return a.currentPalette().glassHover
			}),
			focusVisibleBorder(func() s.Color { return a.currentPalette().accent }),
		).
		OnClick(onClick)
	button.Children(func() {
		chromeIconBound(icon, pathBarIconFontSize-1, func() s.Color {
			if activeFn() {
				return a.activeAccent()
			}
			return a.currentPalette().muted
		})
	})
	return button
}

func (a *App) fileHistoryView() {
	h := &a.fileHistory
	ui.Column().Style(
		s.Width(fileHistoryWidth),
		s.Height(func() s.Length {
			h.revSig.Get()
			return s.Px(fileHistoryHeightFor(len(h.commits)))
		}),
	).Children(func() {
		ui.Text(locales.FileHistory()).Style(
			s.FontSize(smallFontSize-1),
			s.FontWeight(600),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.Padding(4, 8, 6, 8),
		)
		ui.DynamicOn(func() int {
			h.revSig.Get()
			switch {
			case h.failure != "":
				return 1
			case len(h.commits) == 0 && h.loading:
				return 2
			case len(h.commits) == 0:
				return 3
			default:
				return 0
			}
		}, func(state int) {
			switch state {
			case 1:
				a.panelMessageView(h.failure)
			case 2:
				a.panelMessageView(locales.ReadingHistory())
			case 3:
				a.panelMessageView(locales.NoFileHistory())
			default:
				now := time.Now()
				ui.List(func() []review.Commit {
					h.revSig.Get()
					return h.commits
				}, func(c review.Commit) string {
					return c.Hash
				}, func(commit review.Commit, _ ui.ListRow) {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Height(commitRowHeight),
						s.Gap(3),
						s.Padding(0, 8),
						s.Radius(radiusControl),
						s.Align(s.Start),
						s.Justify(s.Center),
						hoverBg(func() s.Color { return a.currentPalette().hover }),
					).Label(commit.Subject).OnClick(func() {
						a.showCommitOf(commit, h.path)
					}).Children(func() {
						ui.Text(commit.Subject).Style(s.MaxLines(1))
						ui.Text(commit.Short+" · "+commit.Author+" · "+relativeTime(commit.When, now)).
							Style(
								s.FontSize(smallFontSize-1),
								s.TextColor(func() s.Color { return a.currentPalette().muted }),
								s.MaxLines(1),
							)
					})
				}).EndReached(func(_ int) {
					a.loadMoreFileHistory()
				}).Style(s.Grow(1), s.Width(s.Fill))
			}
		})
	})
}

// fileHistoryHeightFor fits the popover to its commits, up to
// fileHistoryHeight, keeping room for a message when there are none.
func fileHistoryHeightFor(commits int) float32 {
	if commits == 0 {
		return fileHistoryEmptyHeight
	}
	return min(fileHistoryHeight, fileHistoryTitleHeight+float32(commits)*commitRowHeight)
}

// stopFileHistory forgets the file history, whose reading ends with the
// folder's context.
func (a *App) stopFileHistory() {
	h := &a.fileHistory
	h.initSignals()
	h.generation++
	h.path = ""
	h.commits = nil
	h.loading = false
	h.complete = false
	h.failure = ""
	h.setOpen(false)
}
