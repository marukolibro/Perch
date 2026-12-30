package app

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/internal/review"
	"github.com/marukolibro/Perch/locales"
)

// gitTabLabel names the Git page, the same in every language.
const gitTabLabel = "Git"

const (
	// historyPage is how many commits the history reads at a time.
	historyPage       int     = 50
	commitRowHeight   float32 = 46
	commitFilesWidth  float32 = 260
	refChipFontSize   float32 = 10
	historyDotSize    float32 = 7
	compareRowPadding float32 = 10
	// initialMessageHeight is the room a commit message takes at first.
	initialMessageHeight float32 = 120
)

// historyPanel is the history of the project on the Git page, read a page at
// a time, and the commit the main area shows.
type historyPanel struct {
	commits []review.Commit
	// head is the commit the history was read from, and generation counts
	// the times it was read again from the start.
	head       string
	generation uint64
	loading    bool
	complete   bool
	failure    string

	// selected names the commit the main area shows, which commit is, and
	// preferred is the file to show of it first.
	selected   string
	commit     review.Commit
	preferred  string
	detail     *review.CommitDetail
	file       string
	diff       *editor.DiffState
	unreadable bool
	landing    changeLanding
	// messageHeight is the height of the commit message above its files.
	messageHeight float32

	revSig           *ui.Signal[uint64]
	selectedSig      *ui.Signal[string]
	fileSig          *ui.Signal[string]
	messageHeightSig *ui.Signal[float32]
}

func (h *historyPanel) initSignals() {
	if h.revSig == nil {
		h.revSig = ui.NewSignal[uint64](0)
	}
	if h.selectedSig == nil {
		h.selectedSig = ui.NewSignal(h.selected)
	}
	if h.fileSig == nil {
		h.fileSig = ui.NewSignal(h.file)
	}
	if h.messageHeightSig == nil {
		h.messageHeightSig = ui.NewSignal(initialMessageHeight)
	}
}

func (h *historyPanel) bump() {
	h.initSignals()
	h.revSig.Set(h.revSig.Peek() + 1)
}

func (h *historyPanel) setSelected(hash string) {
	h.initSignals()
	h.selected = hash
	h.selectedSig.Set(hash)
	h.bump()
}

func (h *historyPanel) setFile(relPath string) {
	h.initSignals()
	h.file = relPath
	h.fileSig.Set(relPath)
	h.bump()
}

// branchCandidates are the branches compared with first, when the work tree
// is on none of them.
var branchCandidates = []string{"main", "master", "origin/main", "origin/master"}

// headView shows the branch card on the glass sidebar: current branch,
// upstream ahead/behind, uncommitted count, and linked worktrees popover.
func (a *App) headView() {
	r := &a.review
	ui.Box().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(2, 10, 8, 10)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Gap(6),
			s.Padding(7, 10),
			s.Radius(radiusControl),
			s.Align(s.Center),
			s.Dynamic(func() s.Attr { return a.glassWellAttr(false) }),
		).Children(func() {
			chromeIconBound(symGit, 13, func() s.Color { return a.activeAccent() })
			ui.Text(func() string {
				r.revSig.Get()
				if r.head.Branch != "" {
					return r.head.Branch
				}
				return locales.DetachedAt(r.head.Commit)
			}).Style(s.FontSize(smallFontSize), s.FontWeight(600), s.MaxLines(1), s.Shrink(1))
			ui.Show(func() bool {
				r.revSig.Get()
				return r.head.Upstream != ""
			}, func() {
				ui.Text(func() string {
					r.revSig.Get()
					return fmt.Sprintf("↑%d ↓%d", r.head.Ahead, r.head.Behind)
				}).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.NoShrink(true),
				).Tooltip(func() string {
					r.revSig.Get()
					return r.head.Upstream
				})
			})
			ui.Spacer()
			ui.Show(func() bool {
				r.revSig.Get()
				return r.head.Uncommitted > 0
			}, func() {
				ui.Text(func() string {
					r.revSig.Get()
					return locales.UncommittedCount(r.head.Uncommitted)
				}).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.NoShrink(true),
				)
			})
			ui.Show(func() bool {
				r.revSig.Get()
				return len(r.worktrees) > 1
			}, func() {
				a.worktreesButtonView()
			})
		})
	})
}

const worktreeListWidth float32 = 280

func (a *App) worktreesButtonView() {
	r := &a.review
	ui.Watch(r.worktreesOpenSig.Get, func(open bool, _ bool) {
		r.worktreesOpen = open
	})
	button := ui.ButtonBase().
		Label(locales.WorktreesLabel()).Tooltip(locales.WorktreesLabel()).
		Style(
			s.Height(22),
			s.Padding(0, 6),
			s.Gap(4),
			s.Radius(radiusSmall),
			s.Align(s.Center),
			s.NoShrink(true),
			s.Background(func() s.Color {
				if r.worktreesOpenSig.Get() {
					return a.currentPalette().accent.Alpha(0.16)
				}
				return s.Transparent
			}),
			hoverBg(func() s.Color {
				if r.worktreesOpenSig.Get() {
					return a.currentPalette().accent.Alpha(0.16)
				}
				return a.currentPalette().glassSelected
			}),
		).
		OnClick(func() {
			r.setWorktreesOpen(!r.worktreesOpenSig.Peek())
		})
	button.Children(func() {
		tintFn := func() s.Color {
			if r.worktreesOpenSig.Get() {
				return a.activeAccent()
			}
			return a.currentPalette().muted
		}
		chromeIconBound(symWorktrees, 12, tintFn)
		ui.Text(func() string {
			r.revSig.Get()
			return fmt.Sprint(len(r.worktrees))
		}).Style(s.FontSize(smallFontSize-1), s.TextColor(tintFn))
	})
	ui.Popover(button, r.worktreesOpenSig, func(_ ui.Element) {
		a.worktreesListView()
	})
}

func (a *App) worktreesListView() {
	r := &a.review
	ui.Column().Style(s.Width(worktreeListWidth), s.Gap(2)).Children(func() {
		ui.Text(locales.WorktreesLabel()).Style(
			s.FontSize(smallFontSize-1),
			s.FontWeight(600),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.Padding(2, 8, 4, 8),
		)
		ui.For(func() []review.Worktree {
			r.revSig.Get()
			return r.worktrees
		}, func(wt review.Worktree) string {
			return wt.Path
		}, func(wt review.Worktree) {
			a.worktreeRowView(wt)
		})
	})
}

func (a *App) worktreeRowView(wt review.Worktree) {
	title := wt.Branch
	if title == "" {
		title = locales.DetachedAt(wt.Head)
	}
	ui.ButtonBase().Key(wt.Path).Label(title).
		Style(
			s.Width(s.Fill),
			s.Padding(6, 8),
			s.Radius(radiusControl),
			s.Justify(s.Start),
			s.Align(s.Center),
			s.Background(func() s.Color {
				if wt.Current {
					return a.currentPalette().accent.Alpha(0.1)
				}
				return s.Transparent
			}),
			hoverBg(func() s.Color {
				if wt.Current {
					return a.currentPalette().accent.Alpha(0.1)
				}
				return a.currentPalette().hover
			}),
		).
		OnClick(func() {
			a.review.setWorktreesOpen(false)
			if !wt.Current {
				a.openWorktree(wt.Path)
			}
		}).
		Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(title).Style(s.FontSize(smallFontSize), s.FontWeight(600), s.MaxLines(1), s.Shrink(1))
					if wt.Current {
						ui.Spacer()
						ui.Text(locales.CurrentWorktree()).Style(
							s.FontSize(refChipFontSize),
							s.TextColor(func() s.Color { return a.currentPalette().accent }),
							s.NoShrink(true),
						)
					}
				})
				ui.Text(shortenProjectPath(wt.Path)).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.MaxLines(1),
				)
			})
		})
}

func (a *App) openWorktree(path string) {
	if a.desktop != nil {
		a.desktop.openFolder(a, path)
		return
	}
	a.openFolder(path)
}

// compareView chooses what the work tree is compared with.
func (a *App) compareView() {
	r := &a.review
	ui.Watch(r.compareSig.Get, func(next int, prev int) {
		if next != prev && next != r.compare {
			r.compare = next
			a.chooseCompare()
		}
	})
	ui.Watch(r.branchSig.Get, func(next string, prev string) {
		if next != prev && next != r.branch {
			r.branch = next
			a.chooseCompare()
		}
	})
	ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(6), s.Padding(0, compareRowPadding, 8, compareRowPadding)).Children(func() {
		a.compareSwitchView(r.compareSig)
		ui.Show(func() bool {
			r.revSig.Get()
			return r.compareSig.Get() == compareBranch && len(r.branches) > 0
		}, func() {
			ui.Select(r.branchSig, func() []string {
				r.revSig.Get()
				return otherBranches(r.branches, r.head.Branch)
			}).Style(s.Width(s.Fill))
		})
	})
}

// compareSwitchView is a glass-adapted switch whose choices share the
// sidebar's width evenly, however narrow it is.
func (a *App) compareSwitchView(selected *ui.Signal[int]) {
	labels := []string{locales.CompareReview(), locales.CompareUncommitted(), locales.CompareBranch()}
	parts := ui.SegmentedBase(selected)
	parts.Group.Key("compare").Style(
		s.Width(s.Fill),
		s.Height(chromeControlHeight),
		s.Padding(3),
		s.Gap(2),
		s.Radius(radiusPill),
		s.Background(func() s.Color { return a.sidebarPillFill(false) }),
	).Children(func() {
		for index, label := range labels {
			idx := index
			segment := parts.Segment().Style(
				s.Grow(1),
				s.Shrink(1),
				s.MinWidth(0),
				s.Height(s.Fill),
				s.Padding(0, 4),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Radius(radiusPill-3),
				s.Dynamic(func() s.Attr {
					if idx == selected.Get() {
						return a.activePillAttr()
					}
					return s.Of()
				}),
				hoverBg(func() s.Color {
					if idx == selected.Get() {
						return s.Transparent
					}
					return a.currentPalette().glassHover
				}),
			).Label(label)
			segment.Children(func() {
				ui.Text(label).Style(
					s.FontSize(smallFontSize),
					s.FontWeight(func() s.Weight {
						if idx == selected.Get() {
							return 500
						}
						return 400
					}),
					s.TextColor(func() s.Color {
						if idx == selected.Get() {
							return a.currentPalette().text
						}
						return a.vibrancyInk(false)
					}),
					s.SingleLine(true),
				)
			})
		}
	})
}

// chooseCompare lists the changes again against what was just chosen.
func (a *App) chooseCompare() {
	r := &a.review
	a.closeChange()
	if r.compare == compareBranch && r.branch == "" {
		r.setBranch(defaultBranch(r.branches, r.head.Branch))
	}
	r.listing = review.Listing{}
	r.loaded = false
	r.failure = ""
	r.bump()
	a.refreshChanges()
}

// otherBranches are the branches besides current.
func otherBranches(branches []string, current string) []string {
	return slices.DeleteFunc(slices.Clone(branches), func(b string) bool { return b == current })
}

// defaultBranch picks the branch to compare with: the usual main line, or the
// first other branch, or none.
func defaultBranch(branches []string, current string) string {
	others := otherBranches(branches, current)
	for _, candidate := range branchCandidates {
		if slices.Contains(others, candidate) {
			return candidate
		}
	}
	if len(others) > 0 {
		return others[0]
	}
	return ""
}

// followHead reads the history again once HEAD has moved.
func (a *App) followHead() {
	h := &a.history
	if a.review.head.Commit == h.head && (h.commits != nil || h.loading || h.complete) {
		return
	}
	h.head = a.review.head.Commit
	h.commits, h.complete, h.failure = nil, false, ""
	h.loading = false
	h.generation++
	h.bump()
	a.loadMoreHistory()
}

// loadMoreHistory reads the next page of the history off the main thread.
func (a *App) loadMoreHistory() {
	h := &a.history
	if h.loading || h.complete {
		return
	}
	h.loading = true
	h.bump()
	ctx, root, skip, generation := a.review.ctx, a.root, len(h.commits), h.generation
	go func() {
		commits, err := review.Log(ctx, root, skip, historyPage)
		a.post(func() {
			if ctx.Err() == nil && a.history.generation == generation {
				a.historyLoaded(commits, err)
			}
		})
	}()
}

func (a *App) historyLoaded(commits []review.Commit, err error) {
	h := &a.history
	h.loading = false
	if err != nil {
		slog.Warn("read history", "root", a.root, "skip", len(h.commits), "error", err)
		h.failure = locales.HistoryFailed()
		h.bump()
		return
	}
	h.commits = append(h.commits, commits...)
	h.complete = len(commits) < historyPage
	h.bump()
}

func (a *App) historyView() {
	h := &a.history
	ui.Row().Style(
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Padding(10, 14, 4, 14),
		s.BorderColor(func() s.Color { return a.currentPalette().chromeBorder }),
		s.BorderWidth(1, 0, 0, 0),
	).Children(func() {
		ui.Text(locales.History()).Style(
			s.FontSize(smallFontSize-1),
			s.FontWeight(600),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
		)
	})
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
			a.panelMessageView(locales.NoCommits())
		default:
			now := time.Now()
			ui.List(func() []review.Commit {
				h.revSig.Get()
				return h.commits
			}, func(commit review.Commit) string {
				return commit.Hash
			}, func(commit review.Commit, _ ui.ListRow) {
				a.commitRowView(commit, now)
			}).EndReached(func(_ int) {
				a.loadMoreHistory()
			}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(2, 6))
		}
	})
}

func (a *App) commitRowView(commit review.Commit, now time.Time) {
	selectedFn := func() bool { return commit.Hash == a.history.selectedSig.Get() }
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(commitRowHeight),
		s.Gap(9),
		s.Padding(0, 8),
		s.Radius(radiusControl),
		s.Align(s.Center),
		s.Overflow(s.Clip),
		s.Background(func() s.Color {
			if selectedFn() {
				return a.currentPalette().glassSelected
			}
			return s.Transparent
		}),
		hoverBg(func() s.Color {
			if selectedFn() {
				return a.currentPalette().glassSelected
			}
			return a.currentPalette().glassHover
		}),
	).Label(commit.Subject).Tooltip(commit.Author).OnClick(func() {
		a.selectCommit(commit, "")
	}).Children(func() {
		ui.Box().Style(
			s.Width(historyDotSize),
			s.Height(historyDotSize),
			s.Radius(historyDotSize/2),
			s.Background(func() s.Color {
				colors := a.currentPalette()
				if slices.Contains(commit.Refs, "HEAD") {
					return colors.accent
				}
				return colors.border
			}),
			s.NoShrink(true),
		)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(commit.Subject).Style(s.MaxLines(1))
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(commit.Short).Style(
					s.Font("monospace"),
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.NoShrink(true),
				)
				ui.Text(relativeTime(commit.When, now)).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.MaxLines(1),
					s.NoShrink(true),
				)
				a.refChipsView(commit.Refs)
			})
		})
	})
}

// refChipsView shows the branches and tags at a commit, HEAD among them.
func (a *App) refChipsView(refs []string) {
	for _, ref := range refs {
		chipRef := ref
		colorFn := func() s.Color {
			colors := a.currentPalette()
			if chipRef == "HEAD" {
				return colors.accent
			}
			return colors.muted
		}
		ui.Text(chipRef).Style(
			s.FontSize(refChipFontSize),
			s.TextColor(colorFn),
			s.Padding(0, 5),
			s.Radius(radiusSmall),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color { return colorFn().Alpha(0.4) }),
			s.MaxLines(1),
			s.NoShrink(true),
		)
	}
}

// relativeTime says how long ago a moment was, or its date once it is old.
func relativeTime(when time.Time, now time.Time) string {
	elapsed := now.Sub(when)
	switch {
	case elapsed < time.Minute:
		return locales.JustNow()
	case elapsed < time.Hour:
		return locales.MinutesAgo(int(elapsed / time.Minute))
	case elapsed < 24*time.Hour:
		return locales.HoursAgo(int(elapsed / time.Hour))
	case elapsed < 30*24*time.Hour:
		return locales.DaysAgo(int(elapsed / (24 * time.Hour)))
	default:
		return when.Format(time.DateOnly)
	}
}

// selectCommit shows a commit in the main area, at preferred when it changed
// that file, or else at its first file.
func (a *App) selectCommit(commit review.Commit, preferred string) {
	a.closeChange()
	a.closeCommit()
	h := &a.history
	hash := commit.Hash
	h.commit, h.preferred = commit, preferred
	h.setSelected(hash)
	ctx, root := a.review.ctx, a.root
	go func() {
		detail, err := review.ReadCommit(ctx, root, hash)
		a.post(func() {
			if ctx.Err() == nil && a.history.selected == hash {
				a.commitLoaded(detail, err)
			}
		})
	}()
}

func (a *App) commitLoaded(detail review.CommitDetail, err error) {
	h := &a.history
	if err != nil {
		slog.Warn("read commit", "root", a.root, "commit", h.selected, "error", err)
		h.failure = locales.HistoryFailed()
		h.setSelected("")
		return
	}
	h.detail = &detail
	h.bump()
	if slices.ContainsFunc(detail.Changes, func(change review.Change) bool { return change.Path == h.preferred }) {
		a.selectCommitFile(h.preferred)
		return
	}
	if len(detail.Changes) > 0 {
		a.selectCommitFile(detail.Changes[0].Path)
	}
}

// selectCommitFile shows what the shown commit changed in a file.
func (a *App) selectCommitFile(relPath string) {
	h := &a.history
	if h.detail == nil {
		return
	}
	index := slices.IndexFunc(h.detail.Changes, func(change review.Change) bool { return change.Path == relPath })
	if index < 0 {
		return
	}
	h.diff, h.unreadable, h.landing = nil, false, landNowhere
	h.setFile(relPath)
	ctx, root, detail, change := a.review.ctx, a.root, *h.detail, h.detail.Changes[index]
	go func() {
		sides, err := review.CommitSides(ctx, root, detail, change)
		a.post(func() {
			if ctx.Err() == nil && a.history.selected == detail.Hash && a.history.file == relPath {
				a.commitSidesLoaded(relPath, sides, err)
			}
		})
	}()
}

func (a *App) commitSidesLoaded(relPath string, sides review.Sides, err error) {
	h := &a.history
	if err != nil {
		slog.Warn("read commit change", "commit", h.selected, "path", relPath, "error", err)
		h.unreadable = true
		h.bump()
		return
	}
	h.unreadable = sides.Unreadable
	if !sides.Unreadable {
		h.diff = a.newChangeDiff(relPath, sides)
	}
	h.bump()
}

// closeCommit puts the shown commit away and lets go of its texts.
func (a *App) closeCommit() {
	h := &a.history
	h.commit, h.preferred = review.Commit{}, ""
	h.detail, h.diff = nil, nil
	h.unreadable = false
	h.landing = landNowhere
	h.setFile("")
	h.setSelected("")
}

func (a *App) showsCommit() bool {
	return a.sidebarTab == sidebarChanges && a.history.selected != ""
}

// commitView shows a commit: its message, the files it changed, and the change
// of the chosen one.
func (a *App) commitView() {
	h := &a.history
	ui.Watch(h.messageHeightSig.Get, func(height float32, _ float32) {
		h.messageHeight = height
	})
	ui.DynamicOn(h.selectedSig.Get, func(selected string) {
		if selected == "" {
			return
		}
		h.landing = landDiff(h.diff, h.unreadable, h.landing)
		ui.Column().Key(selected).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.commitHeaderView(h.commit)
			ui.DynamicOn(func() bool {
				h.revSig.Get()
				return h.detail != nil
			}, func(loaded bool) {
				if !loaded {
					a.changeNoteView(locales.ReadingChange())
					return
				}
				body := commitBody(h.detail.Message)
				if body == "" {
					a.commitChangesView()
					return
				}
				ui.SplitVertical(h.messageHeightSig, func() {
					ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 16, 10, 16)).Children(func() {
						ui.Text(body).Style(
							s.FontSize(smallFontSize),
							s.TextColor(func() s.Color { return a.currentPalette().muted }),
							s.Width(s.Fill),
						).Selectable()
					})
				}, func() {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.commitChangesView() })
				}).Style(s.Grow(1), s.Width(s.Fill))
			})
		})
	})
}

// commitBody is a commit message without its subject line.
func commitBody(message string) string {
	_, body, _ := strings.Cut(message, "\n")
	return strings.TrimSpace(body)
}

// commitChangesView lists the files a commit changed beside the change of the
// chosen one.
func (a *App) commitChangesView() {
	h := &a.history
	ui.Row().Style(
		s.Grow(1),
		s.Width(s.Fill),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(1, 0, 0, 0),
	).Children(func() {
		ui.Column().Style(
			s.Width(commitFilesWidth),
			s.Height(s.Fill),
			s.NoShrink(true),
			s.BorderColor(func() s.Color { return a.currentPalette().border }),
			s.BorderWidth(0, 1, 0, 0),
		).Children(func() {
			ui.List(func() []review.Change {
				h.revSig.Get()
				if h.detail == nil {
					return nil
				}
				return h.detail.Changes
			}, func(change review.Change) string {
				return change.Path
			}, func(change review.Change, _ ui.ListRow) {
				a.fileChangeRowView(change, func() bool {
					return change.Path == h.fileSig.Get()
				}, false, func() {
					a.selectCommitFile(change.Path)
				}, nil)
			}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(6, 6))
		})
		ui.Column().Style(s.Grow(1), s.Height(s.Fill)).Children(func() {
			ui.DynamicOn(func() diffViewKey {
				h.revSig.Get()
				h.fileSig.Get()
				if h.detail == nil || len(h.detail.Changes) == 0 {
					return diffViewKey{kind: diffViewEmpty}
				}
				if h.unreadable {
					return diffViewKey{kind: diffViewUnreadable}
				}
				if h.diff == nil {
					return diffViewKey{kind: diffViewLoading}
				}
				return diffViewKey{kind: diffViewReady, diff: h.diff, layout: a.settingsSig.Get().DiffLayout}
			}, func(key diffViewKey) {
				switch key.kind {
				case diffViewEmpty:
					a.changeNoteView(locales.CommitChangesNothingHere())
				case diffViewUnreadable:
					a.changeNoteView(locales.CannotShowAsText())
				case diffViewLoading:
					a.changeNoteView(locales.ReadingChange())
				default:
					diff := key.diff
					ui.Effect(func() {
						diff.Theme = a.currentLook().code
						a.settingsSig.Get()
						a.applyDiffSettings(diff)
						diff.Refresh()
					})
					editor.DiffView(diff).Style(s.Grow(1), s.Width(s.Fill)).ContextMenu(a.diffMenu)
				}
			})
		})
	})
}

// commitHeaderView shows a commit's subject, who made it and when.
func (a *App) commitHeaderView(commit review.Commit) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Gap(6),
		s.PaddingTop(10),
		s.PaddingBottom(10),
		s.PaddingEnd(16),
		s.PaddingStart(16),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(commit.Subject).Style(s.FontWeight(600), s.MaxLines(2), s.Grow(1), s.Shrink(1))
			ui.Show(func() bool {
				a.history.revSig.Get()
				return a.history.diff != nil && !a.history.unreadable
			}, func() {
				a.diffLayoutButtonView()
			})
			a.glassActionButton(locales.CloseCommit(), func() {
				a.closeCommit()
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(commit.Short).Style(
				s.Font("monospace"),
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
			a.refChipsView(commit.Refs)
			ui.Text(commit.Author+" · "+commit.When.Format("2006-01-02 15:04")).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
		})
	})
}

// moveThroughCommit goes to a neighbouring change of the commit on screen, or
// to the first or last change of its neighbouring file.
func (a *App) moveThroughCommit(step int) {
	h := &a.history
	if h.detail == nil || (h.diff == nil && !h.unreadable) {
		return
	}
	if stepDiff(h.diff, step) {
		return
	}
	next := neighbourChange(h.detail.Changes, h.file, step)
	if next == "" {
		a.tellEndOfChanges(step)
		return
	}
	a.selectCommitFile(next)
	h.landing = landingFor(step)
}

// stopHistory forgets the history, whose reading ends with the review's
// context.
func (a *App) stopHistory() {
	h := &a.history
	h.initSignals()
	h.commits = nil
	h.head = ""
	h.generation++
	h.loading = false
	h.complete = false
	h.failure = ""
	h.commit = review.Commit{}
	h.preferred = ""
	h.detail = nil
	h.diff = nil
	h.unreadable = false
	h.landing = landNowhere
	h.messageHeight = initialMessageHeight
	h.messageHeightSig.Set(initialMessageHeight)
	h.setFile("")
	h.setSelected("")
}
