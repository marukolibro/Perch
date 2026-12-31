package app

import (
	"fmt"
	"log/slog"
	"path"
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
	historyPage             int     = 50
	commitRowHeight         float32 = 46
	commitFilesWidth        float32 = 260
	initialCommitFilesWidth float32 = 276
	initialInspectorShare   float32 = 54
	historyToolbarHeight    float32 = 38
	graphHeaderHeight       float32 = 26
	commitAuthorColWidth    float32 = 124
	commitTimeColWidth      float32 = 84
	commitHashColWidth      float32 = 72
	refChipFontSize         float32 = 10
	historyDotSize          float32 = 7
	compareRowPadding       float32 = 10
	commitSearchDelay               = 200 * time.Millisecond
	maxGraphRefBadges       int     = 4
	// initialMessageHeight is the room a commit message takes at first.
	initialMessageHeight float32 = 120
	worktreeListWidth    float32 = 280
)

// historyPanel is the history of the project on the Git page, read a page at
// a time, and the commit the inspector shows.
type historyPanel struct {
	commits []review.Commit
	graph   commitGraphLayout
	// head is the commit the history was read from, and generation counts
	// the times it was read again from the start.
	head       string
	scope      review.LogScope
	ref        string
	query      string
	searchGen  uint64
	generation uint64
	loading    bool
	complete   bool
	failure    string

	// selected names the commit the inspector shows, which commit is, and
	// preferred is the file to show of it first.
	selected            string
	commit              review.Commit
	preferred           string
	detail              *review.CommitDetail
	file                string
	diff                *editor.DiffState
	unreadable          bool
	landing             changeLanding
	inspectorHidden     bool
	inspectorSplit      float32
	filesWidth          float32
	commitTreeView      bool
	commitCollapsedDirs map[string]bool
	commitFileFilter    string
	// messageHeight is the height of the commit message above its files.
	messageHeight float32
	listEl        *ui.ListElement[indexedCommit, string]

	revSig              *ui.Signal[uint64]
	selectedSig         *ui.Signal[string]
	fileSig             *ui.Signal[string]
	scopeSig            *ui.Signal[review.LogScope]
	refSig              *ui.Signal[string]
	querySig            *ui.Signal[string]
	inspectorHiddenSig  *ui.Signal[bool]
	inspectorSplitSig   *ui.Signal[float32]
	filesWidthSig       *ui.Signal[float32]
	commitTreeViewSig   *ui.Signal[bool]
	commitFileFilterSig *ui.Signal[string]
	messageHeightSig    *ui.Signal[float32]
}

type indexedCommit struct {
	index  int
	commit review.Commit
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
	if h.scopeSig == nil {
		h.scopeSig = ui.NewSignal(h.scope)
	}
	if h.refSig == nil {
		h.refSig = ui.NewSignal(h.ref)
	}
	if h.querySig == nil {
		h.querySig = ui.NewSignal(h.query)
	}
	if h.inspectorHiddenSig == nil {
		h.inspectorHiddenSig = ui.NewSignal(h.inspectorHidden)
	}
	if h.inspectorSplitSig == nil {
		h.inspectorSplit = initialInspectorShare
		h.inspectorSplitSig = ui.NewSignal(initialInspectorShare)
	}
	if h.filesWidthSig == nil {
		h.filesWidth = initialCommitFilesWidth
		h.filesWidthSig = ui.NewSignal(initialCommitFilesWidth)
	}
	if h.commitTreeViewSig == nil {
		h.commitTreeViewSig = ui.NewSignal(h.commitTreeView)
	}
	if h.commitFileFilterSig == nil {
		h.commitFileFilterSig = ui.NewSignal(h.commitFileFilter)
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

func (h *historyPanel) setScope(scope review.LogScope, ref string) {
	h.initSignals()
	h.scope = scope
	h.ref = ref
	h.scopeSig.Set(scope)
	h.refSig.Set(ref)
	h.bump()
}

func (h *historyPanel) setQuery(query string) {
	h.initSignals()
	h.query = query
	h.querySig.Set(query)
	h.bump()
}

func (h *historyPanel) setInspectorHidden(hidden bool) {
	h.initSignals()
	h.inspectorHidden = hidden
	h.inspectorHiddenSig.Set(hidden)
	h.bump()
}

func (h *historyPanel) setCommitTreeView(on bool) {
	h.initSignals()
	h.commitTreeView = on
	h.commitTreeViewSig.Set(on)
	h.bump()
}

func (h *historyPanel) setCommitFileFilter(query string) {
	h.initSignals()
	h.commitFileFilter = query
	h.commitFileFilterSig.Set(query)
	h.bump()
}

// branchCandidates are the branches compared with first, when the work tree
// is on none of them.
var branchCandidates = []string{"main", "master", "origin/main", "origin/master"}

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

// compareSwitchView is a glass-adapted switch whose choices share the
// container's width evenly.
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
				s.Padding(0, 6),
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

// openGitHistory shows the History & Commit Graph workspace scoped to scope/ref.
func (a *App) openGitHistory(scope review.LogScope, ref string) {
	h := &a.history
	a.review.setSection(gitSectionHistory)
	if h.scope != scope || h.ref != ref {
		h.setScope(scope, ref)
		a.reloadHistory()
	}
}

func (a *App) scheduleCommitSearch(query string) {
	h := &a.history
	h.setQuery(query)
	h.searchGen++
	gen := h.searchGen
	ctx := a.review.ctx
	a.after(commitSearchDelay, func() {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		if a.history.searchGen == gen {
			a.reloadHistory()
		}
	})
}

// reloadHistory clears loaded commits and fetches the first page again.
func (a *App) reloadHistory() {
	h := &a.history
	h.head = a.review.head.Commit
	h.commits = nil
	h.graph = commitGraphLayout{maxLanes: 1}
	h.complete = false
	h.failure = ""
	h.loading = false
	h.generation++
	h.bump()
	a.loadMoreHistory()
}

// followHead reads the history again once HEAD has moved.
func (a *App) followHead() {
	h := &a.history
	if a.review.head.Commit == h.head && (h.commits != nil || h.loading || h.complete) {
		return
	}
	a.reloadHistory()
}

// loadMoreHistory reads the next page of the history off the main thread.
func (a *App) loadMoreHistory() {
	h := &a.history
	if h.loading || h.complete {
		return
	}
	if a.review.ctx == nil {
		return
	}
	h.loading = true
	h.bump()
	ctx, root, skip, generation := a.review.ctx, a.root, len(h.commits), h.generation
	opts := review.LogOptions{
		Scope: h.scope,
		Ref:   h.ref,
		Query: h.query,
		Skip:  skip,
		Count: historyPage,
	}
	go func() {
		commits, err := review.LogFiltered(ctx, root, opts)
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
	isFirstPage := len(h.commits) == 0
	h.commits = append(h.commits, commits...)
	h.graph = buildCommitGraph(h.commits)
	h.complete = len(commits) < historyPage
	h.bump()
	if isFirstPage && len(h.commits) > 0 && h.selected == "" && !h.inspectorHidden &&
		a.showsGitWorkspace() && a.review.section == gitSectionHistory && strings.TrimSpace(h.query) == "" {
		a.selectCommit(h.commits[0], "")
	}
}

func (a *App) jumpToHeadCommit() {
	h := &a.history
	if h.scope == review.LogRef {
		h.setScope(review.LogAllRefs, "")
		a.reloadHistory()
		return
	}
	idx := slices.IndexFunc(h.commits, func(c review.Commit) bool {
		return slices.Contains(c.Refs, "HEAD") || (a.review.head.Commit != "" && c.Short == a.review.head.Commit)
	})
	if idx < 0 && len(h.commits) > 0 {
		idx = 0
	}
	if idx >= 0 {
		a.selectCommit(h.commits[idx], "")
		if h.listEl != nil {
			h.listEl.ScrollTo(idx, s.Center)
		}
	}
}

func (a *App) toggleCommitInspector() {
	h := &a.history
	if h.inspectorHiddenSig.Peek() {
		h.setInspectorHidden(false)
		if h.selected == "" && len(h.commits) > 0 {
			a.selectCommit(h.commits[0], "")
		}
		return
	}
	h.setInspectorHidden(true)
}

func (a *App) dismissCommitInspector() {
	a.closeCommit()
	a.history.setInspectorHidden(true)
}

// gitHistoryStageView renders the History & Commit Graph workspace: a compact
// toolbar above a resizable [DAG commit graph table | commit inspector] split.
func (a *App) gitHistoryStageView() {
	h := &a.history
	ui.Watch(h.inspectorSplitSig.Get, func(share float32, _ float32) {
		h.inspectorSplit = share
	})
	ui.Watch(h.filesWidthSig.Get, func(width float32, _ float32) {
		h.filesWidth = width
	})
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.historyToolbarView()
		ui.SplitVerticalPercent(h.inspectorSplitSig, a.commitGraphPaneView, a.commitInspectorPaneView).
			Second().
			Collapsed(h.inspectorHiddenSig).
			Reset(initialInspectorShare).
			Limits(ui.SplitLimits{FirstMin: 140, SecondMin: 180}).
			Style(s.Grow(1), s.Width(s.Fill))
	})
}

func (a *App) historyToolbarView() {
	h := &a.history
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(historyToolbarHeight),
		s.NoShrink(true),
		s.Gap(8),
		s.Padding(0, 12),
		s.Align(s.Center),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		// Commit search input.
		ui.Row().Style(
			s.Width(240),
			s.Height(26),
			s.NoShrink(true),
			s.Padding(0, 7),
			s.Gap(6),
			s.Align(s.Center),
			s.Radius(radiusControl),
			s.Background(func() s.Color { return a.currentPalette().elevated }),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color { return a.currentPalette().border }),
			focusWithinBorder(a.activeAccent),
		).Children(func() {
			chromeIconBound(symSearch, 12, func() s.Color { return a.currentPalette().muted })
			ui.TextInputBase(h.querySig).
				Placeholder(locales.GitSearchCommitsPlaceholder()).
				OnChange(func() {
					a.scheduleCommitSearch(h.querySig.Peek())
				}).
				OnSubmit(func() {
					h.setQuery(h.querySig.Peek())
					a.reloadHistory()
				}).
				Label(locales.GitSearchCommitsPlaceholder()).
				Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(smallFontSize-1))
			ui.Show(func() bool { return h.querySig.Get() != "" }, func() {
				ui.ButtonBase().Role(ui.RoleButton).Label(locales.ClearSearch()).
					Style(
						s.Width(16), s.Height(16),
						s.Align(s.Center), s.Justify(s.Center),
						s.Radius(radiusSmall),
						s.NoShrink(true),
						hoverBg(func() s.Color { return a.currentPalette().glassHover }),
					).
					OnClick(func() {
						h.setQuery("")
						a.reloadHistory()
					}).
					Children(func() {
						chromeIconBound(symClose, 9.5, func() s.Color { return a.currentPalette().muted })
					})
			})
		})

		// Scope control: dismissible ref pill or All/Current toggle.
		ui.DynamicOn(func() struct {
			scope review.LogScope
			ref   string
		} {
			return struct {
				scope review.LogScope
				ref   string
			}{scope: h.scopeSig.Get(), ref: h.refSig.Get()}
		}, func(sc struct {
			scope review.LogScope
			ref   string
		}) {
			if sc.scope == review.LogRef {
				ui.ButtonBase().Role(ui.RoleButton).Label(sc.ref).
					Style(
						s.Height(24),
						s.Padding(0, 8),
						s.Gap(5),
						s.Radius(radiusPill),
						s.Align(s.Center),
						s.NoShrink(true),
						s.Background(func() s.Color { return a.activeAccent().Alpha(0.14) }),
						s.BorderWidth(1),
						s.BorderColor(func() s.Color { return a.activeAccent().Alpha(0.36) }),
						hoverBg(func() s.Color { return a.activeAccent().Alpha(0.22) }),
					).
					OnClick(func() {
						a.openGitHistory(review.LogAllRefs, "")
					}).
					Children(func() {
						chromeIconBound(symGit, 11, a.activeAccent)
						ui.Text(sc.ref).Style(
							s.FontSize(smallFontSize-1),
							s.FontWeight(500),
							s.TextColor(a.activeAccent),
							s.MaxWidth(160),
							s.SingleLine(true),
						)
						chromeIconBound(symClose, 9.5, a.activeAccent)
					})
				return
			}
			a.scopeSwitchView(sc.scope)
		})

		ui.Spacer()
		ui.Text(func() string {
			h.revSig.Get()
			return locales.GitCommitCount(len(h.commits))
		}).Style(
			s.FontSize(smallFontSize-1),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.NoShrink(true),
		)
		a.pathBarButton(symLocate, locales.GitJumpToHead(), func() bool { return false }, a.jumpToHeadCommit)
		a.pathBarButton(symSplitDown, locales.GitToggleInspector(), func() bool {
			return !h.inspectorHiddenSig.Get()
		}, a.toggleCommitInspector)
	})
}

func (a *App) scopeSwitchView(current review.LogScope) {
	options := []struct {
		scope review.LogScope
		label string
	}{
		{review.LogAllRefs, locales.GitScopeAll()},
		{review.LogHeadOnly, locales.GitScopeHead()},
	}
	ui.Row().Style(
		s.Height(26),
		s.Padding(2),
		s.Gap(2),
		s.Radius(radiusPill),
		s.Align(s.Center),
		s.NoShrink(true),
		s.Background(func() s.Color { return a.sidebarPillFill(false) }),
	).Children(func() {
		for _, opt := range options {
			active := opt.scope == current
			hovered := ui.NewSignal(false)
			ui.ButtonBase().Role(ui.RoleButton).Label(opt.label).
				Style(
					s.Height(22),
					s.Padding(0, 9),
					s.Radius(11),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.Dynamic(func() s.Attr {
						if active {
							return a.activePillAttr()
						}
						if hovered.Get() {
							return s.Background(a.currentPalette().glassHover)
						}
						return s.Of()
					}),
				).OnHover(hovered.Set).OnClick(func() {
				a.openGitHistory(opt.scope, "")
			}).Children(func() {
				ui.Text(opt.label).Style(
					s.FontSize(smallFontSize-1),
					s.FontWeight(func() s.Weight {
						if active {
							return 500
						}
						return 400
					}),
					s.TextColor(func() s.Color {
						if active || hovered.Get() {
							return a.currentPalette().text
						}
						return a.currentPalette().muted
					}),
					s.SingleLine(true),
				)
			})
		}
	})
}

func (a *App) commitGraphPaneView() {
	h := &a.history
	r := &a.review
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// Sticky table column header.
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(graphHeaderHeight),
			s.NoShrink(true),
			s.Padding(0, 12, 0, 8),
			s.Gap(8),
			s.Align(s.Center),
			s.Background(func() s.Color { return a.currentPalette().elevated.Alpha(0.65) }),
			s.BorderColor(func() s.Color { return a.currentPalette().border }),
			s.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			ui.Text(locales.GitColGraphCommit()).Style(
				s.Grow(1), s.Shrink(1), s.MinWidth(0),
				s.FontSize(smallFontSize-1), s.FontWeight(600),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
			ui.Text(locales.GitColAuthor()).Style(
				s.Width(commitAuthorColWidth), s.NoShrink(true),
				s.FontSize(smallFontSize-1), s.FontWeight(600),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
			ui.Text(locales.GitColTime()).Style(
				s.Width(commitTimeColWidth), s.NoShrink(true),
				s.TextAlign(s.End),
				s.FontSize(smallFontSize-1), s.FontWeight(600),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
			ui.Text(locales.GitColHash()).Style(
				s.Width(commitHashColWidth), s.NoShrink(true),
				s.TextAlign(s.End),
				s.FontSize(smallFontSize-1), s.FontWeight(600),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
		})

		showWorkTreeFn := func() bool {
			r.revSig.Get()
			h.revSig.Get()
			return (r.head.Uncommitted > 0 || r.unread > 0) && strings.TrimSpace(h.query) == "" && h.scope != review.LogRef
		}
		ui.Show(showWorkTreeFn, a.workTreeGraphRowView)

		ui.DynamicOn(func() int {
			h.revSig.Get()
			switch {
			case h.failure != "":
				return 1
			case len(h.commits) == 0 && h.loading:
				return 2
			case len(h.commits) == 0 && strings.TrimSpace(h.query) != "":
				return 4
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
			case 4:
				a.panelMessageView(locales.GitNoMatchingCommits())
			default:
				now := time.Now()
				h.listEl = ui.List(func() []indexedCommit {
					h.revSig.Get()
					out := make([]indexedCommit, len(h.commits))
					for i, c := range h.commits {
						out[i] = indexedCommit{index: i, commit: c}
					}
					return out
				}, func(it indexedCommit) string {
					return it.commit.Hash
				}, func(it indexedCommit, _ ui.ListRow) {
					a.commitGraphRowView(it.index, it.commit, now, showWorkTreeFn)
				}).EndReached(func(_ int) {
					a.loadMoreHistory()
				}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(0))
			}
		})
	})
}

func (a *App) workTreeGraphRowView() {
	r := &a.review
	h := &a.history
	hovered := ui.NewSignal(false)
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(commitGraphRowHeight),
		s.NoShrink(true),
		s.Padding(0, 12, 0, 0),
		s.Gap(8),
		s.Align(s.Center),
		s.BorderColor(func() s.Color { return a.currentPalette().border.Alpha(0.6) }),
		s.BorderWidth(0, 0, 1, 0),
		s.Background(func() s.Color {
			if hovered.Get() {
				return a.currentPalette().glassHover
			}
			return a.currentPalette().warning.Alpha(0.05)
		}),
	).OnHover(hovered.Set).OnClick(func() {
		if r.head.Uncommitted > 0 {
			a.openGitChanges(compareUncommitted)
		} else {
			a.openGitChanges(compareReview)
		}
	}).Children(func() {
		ui.Box().Style(
			s.Width(func() s.Length {
				h.revSig.Get()
				return s.Px(graphColumnWidth(h.graph.maxLanes))
			}),
			s.Height(s.Fill),
			s.NoShrink(true),
		).Draw(func(p *ui.Painter, rect ui.Rect) {
			colors := a.currentPalette()
			rowBg := blendOver(colors.background, colors.warning.Alpha(0.05))
			if hovered.Get() {
				rowBg = blendOver(colors.background, colors.glassHover)
			}
			headCol := 0
			for _, row := range h.graph.rows {
				if row.isHead {
					headCol = row.col
					break
				}
			}
			paintWorkTreeGraphCell(p, rect, headCol, rowBg, colors)
		})
		ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(locales.GitWorkingTreeChanges()).Style(
				s.FontSize(smallFontSize),
				s.FontWeight(600),
				s.SingleLine(true),
			)
			ui.Show(func() bool {
				r.revSig.Get()
				return r.head.Uncommitted > 0
			}, func() {
				ui.ButtonBase().Role(ui.RoleButton).Label(func() string {
					r.revSig.Get()
					return locales.UncommittedCount(r.head.Uncommitted)
				}).Style(
					s.Padding(1, 7),
					s.Radius(radiusPill),
					s.Background(func() s.Color { return a.currentPalette().warning.Alpha(0.14) }),
					hoverBg(func() s.Color { return a.currentPalette().warning.Alpha(0.24) }),
				).OnClick(func() {
					a.openGitChanges(compareUncommitted)
				}).Children(func() {
					ui.Text(func() string {
						r.revSig.Get()
						return locales.UncommittedCount(r.head.Uncommitted)
					}).Style(
						s.FontSize(refChipFontSize),
						s.FontWeight(500),
						s.TextColor(func() s.Color { return a.currentPalette().warning }),
					)
				})
			})
			ui.Show(func() bool {
				return r.unreadSig.Get() > 0
			}, func() {
				ui.ButtonBase().Role(ui.RoleButton).Label(func() string {
					return locales.UnreadChangesCount(r.unreadSig.Get())
				}).Style(
					s.Padding(1, 7),
					s.Radius(radiusPill),
					s.Background(func() s.Color { return a.activeAccent().Alpha(0.14) }),
					hoverBg(func() s.Color { return a.activeAccent().Alpha(0.24) }),
				).OnClick(func() {
					a.openGitChanges(compareReview)
				}).Children(func() {
					ui.Text(func() string {
						return locales.UnreadChangesCount(r.unreadSig.Get())
					}).Style(
						s.FontSize(refChipFontSize),
						s.FontWeight(500),
						s.TextColor(a.activeAccent),
					)
				})
			})
		})
	})
}

func (a *App) commitGraphRowView(index int, commit review.Commit, now time.Time, connectTopFn func() bool) {
	h := &a.history
	selectedFn := func() bool { return commit.Hash == h.selectedSig.Get() }
	hovered := ui.NewSignal(false)
	isHead := slices.Contains(commit.Refs, "HEAD")

	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(commitGraphRowHeight),
		s.Padding(0, 12, 0, 0),
		s.Gap(8),
		s.Radius(0),
		s.Align(s.Center),
		s.Overflow(s.Clip),
		s.Background(func() s.Color {
			if selectedFn() {
				return a.currentPalette().accent.Alpha(0.11)
			}
			if hovered.Get() {
				return a.currentPalette().glassHover
			}
			return s.Transparent
		}),
	).Label(commit.Subject).
		Tooltip(commit.Short + " · " + commit.Author + " · " + commit.Subject).
		OnHover(hovered.Set).
		OnClick(func() {
			a.selectCommit(commit, "")
		}).
		ContextMenu(func(m *ui.Menu) {
			m.Item(locales.GitCopyShortHash()).OnClick(func() {
				a.copyText(commit.Short)
				a.tell(toast{tone: toneInfo, title: locales.CopiedToClipboard(), detail: commit.Short})
			})
			m.Item(locales.GitCopyHash()).OnClick(func() {
				a.copyText(commit.Hash)
				a.tell(toast{tone: toneInfo, title: locales.CopiedToClipboard(), detail: commit.Hash})
			})
			m.Item(locales.GitCopySubject()).OnClick(func() {
				a.copyText(commit.Subject)
				a.tell(toast{tone: toneInfo, title: locales.CopiedToClipboard(), detail: commit.Subject})
			})
		}).
		Children(func() {
			// Crisp left selection indicator bar.
			ui.Box().Style(
				s.Position(s.Absolute),
				s.Left(0), s.Top(0), s.Bottom(0),
				s.Width(2.5),
				s.Background(func() s.Color {
					if selectedFn() {
						return a.activeAccent()
					}
					return s.Transparent
				}),
			).IgnoreInput(true).AccessHidden(true)

			// Vector swimlane graph cell.
			ui.Box().Style(
				s.Width(func() s.Length {
					h.revSig.Get()
					return s.Px(graphColumnWidth(h.graph.maxLanes))
				}),
				s.Height(s.Fill),
				s.NoShrink(true),
			).Draw(func(p *ui.Painter, rect ui.Rect) {
				if index < 0 || index >= len(h.graph.rows) {
					return
				}
				colors := a.currentPalette()
				rowBg := colors.background
				if selectedFn() {
					rowBg = blendOver(colors.background, colors.accent.Alpha(0.11))
				} else if hovered.Get() {
					rowBg = blendOver(colors.background, colors.glassHover)
				}
				paintCommitGraphCell(p, rect, h.graph.rows[index], rowBg, colors, connectTopFn())
			})

			// Ref badges + commit subject.
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(5), s.Align(s.Center), s.Overflow(s.ClipX)).Children(func() {
				a.commitRefBadgesView(commit.RefList, maxGraphRefBadges)
				ui.Text(commit.Subject).Style(
					s.FontSize(smallFontSize),
					s.FontWeight(func() s.Weight {
						if isHead {
							return 600
						}
						return 400
					}),
					s.SingleLine(true),
					s.Shrink(1),
					s.MinWidth(0),
				)
			})

			// Author column.
			ui.Text(commit.Author).Style(
				s.Width(commitAuthorColWidth),
				s.NoShrink(true),
				s.FontSize(smallFontSize-0.5),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
			)

			// Relative time column.
			ui.Text(relativeTime(commit.When, now)).Style(
				s.Width(commitTimeColWidth),
				s.NoShrink(true),
				s.TextAlign(s.End),
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
			)

			// Short hash column.
			ui.Text(commit.Short).Style(
				s.Width(commitHashColWidth),
				s.NoShrink(true),
				s.TextAlign(s.End),
				s.Font("monospace"),
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
			)
		})
}

// commitRefBadgesView renders color-coded badges for typed Git references.
func (a *App) commitRefBadgesView(refs []review.CommitRef, maxShown int) {
	if len(refs) == 0 {
		return
	}
	limit := len(refs)
	if maxShown > 0 && limit > maxShown {
		limit = maxShown
	}
	for _, ref := range refs[:limit] {
		item := ref
		colorFn := func() s.Color {
			colors := a.currentPalette()
			switch item.Kind {
			case review.RefHead:
				return a.activeAccent()
			case review.RefLocal:
				return colors.added
			case review.RefRemote:
				return colors.function
			case review.RefTag:
				return colors.warning
			default:
				return colors.muted
			}
		}
		bgAlpha := float32(0.12)
		borderAlpha := float32(0.36)
		weight := s.Weight(500)
		switch item.Kind {
		case review.RefHead:
			bgAlpha = 0.16
			borderAlpha = 0.48
			weight = 600
		case review.RefRemote:
			bgAlpha = 0.10
			borderAlpha = 0.28
			weight = 400
		}
		ui.Text(item.Name).Style(
			s.FontSize(refChipFontSize),
			s.FontWeight(weight),
			s.TextColor(colorFn),
			s.Background(func() s.Color { return colorFn().Alpha(bgAlpha) }),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color { return colorFn().Alpha(borderAlpha) }),
			s.Padding(1, 5),
			s.Radius(radiusSmall-1),
			s.SingleLine(true),
			s.MaxWidth(132),
			s.NoShrink(true),
		)
	}
	if maxShown > 0 && len(refs) > maxShown {
		ui.Textf("+%d", len(refs)-maxShown).Style(
			s.FontSize(refChipFontSize),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.Background(func() s.Color { return a.sidebarPillFill(false) }),
			s.Padding(1, 5),
			s.Radius(radiusSmall-1),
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

// selectCommit shows a commit in the inspector, at preferred when it changed
// that file, or else at its first file.
func (a *App) selectCommit(commit review.Commit, preferred string) {
	a.closeChange()
	a.closeCommit()
	a.review.setSection(gitSectionHistory)
	h := &a.history
	h.setInspectorHidden(false)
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

// selectCommitByHash jumps to hash in the commit graph or loads it directly.
func (a *App) selectCommitByHash(hash string) {
	h := &a.history
	if idx := slices.IndexFunc(h.commits, func(c review.Commit) bool { return c.Hash == hash }); idx >= 0 {
		a.selectCommit(h.commits[idx], "")
		if h.listEl != nil {
			h.listEl.ScrollTo(idx, s.Center)
		}
		return
	}
	a.selectCommit(review.Commit{
		Hash:  hash,
		Short: hash[:min(len(hash), 7)],
	}, "")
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
	if h.commit.Subject == "" {
		subject, _, _ := strings.Cut(detail.Message, "\n")
		h.commit.Subject = strings.TrimSpace(subject)
	}
	if h.commit.Short == "" {
		h.commit.Short = detail.Short
	}
	if h.commit.Author == "" {
		h.commit.Author = detail.Author
	}
	if h.commit.When.IsZero() {
		h.commit.When = detail.When
	}
	if len(h.commit.Parents) == 0 {
		h.commit.Parents = detail.Parents
	}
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

func (a *App) commitInspectorPaneView() {
	h := &a.history
	ui.DynamicOn(h.selectedSig.Get, func(selected string) {
		if selected == "" {
			a.changeNoteView(locales.GitSelectCommitHint())
			return
		}
		a.commitView()
	})
}

// commitView shows a commit: its header, optional body, filterable changed
// files, and the diff of the chosen one.
func (a *App) commitView() {
	h := &a.history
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
				if body := commitBody(h.detail.Message); body != "" {
					ui.ScrollView().Style(
						s.Width(s.Fill),
						s.MaxHeight(84),
						s.NoShrink(true),
						s.Padding(6, 14, 8, 14),
						s.Background(func() s.Color { return a.currentPalette().elevated.Alpha(0.28) }),
						s.BorderColor(func() s.Color { return a.currentPalette().border }),
						s.BorderWidth(0, 0, 1, 0),
					).Children(func() {
						ui.Text(body).Style(
							s.FontSize(smallFontSize),
							s.TextColor(func() s.Color { return a.currentPalette().muted }),
							s.Width(s.Fill),
						).Selectable()
					})
				}
				a.commitChangesView()
			})
		})
	})
}

// commitBody is a commit message without its subject line.
func commitBody(message string) string {
	_, body, _ := strings.Cut(message, "\n")
	return strings.TrimSpace(body)
}

func (a *App) toggleCommitChangeDir(dir string) {
	h := &a.history
	if h.commitCollapsedDirs == nil {
		h.commitCollapsedDirs = map[string]bool{}
	}
	if h.commitCollapsedDirs[dir] {
		delete(h.commitCollapsedDirs, dir)
	} else {
		h.commitCollapsedDirs[dir] = true
	}
	h.bump()
}

// commitChangesView splits the commit inspector horizontally between the
// filterable flat/tree changed files list and the diff viewer.
func (a *App) commitChangesView() {
	h := &a.history
	ui.Split(h.filesWidthSig, a.commitFilesPaneView, a.commitDiffPaneView).
		Reset(initialCommitFilesWidth).
		Limits(ui.SplitLimits{FirstMin: 190, FirstMax: 460, SecondMin: 260}).
		Style(s.Grow(1), s.Width(s.Fill))
}

func (a *App) commitFilesPaneView() {
	h := &a.history
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 1, 0, 0),
	).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(32),
			s.NoShrink(true),
			s.Gap(4),
			s.Padding(0, 6, 0, 8),
			s.Align(s.Center),
			s.BorderColor(func() s.Color { return a.currentPalette().border }),
			s.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			a.inlineFilterBox(h.commitFileFilterSig, locales.GitFilterFilesPlaceholder(), h.setCommitFileFilter)
			a.pathBarButton(symTree, locales.ChangeViewTree(), h.commitTreeViewSig.Get, func() {
				h.setCommitTreeView(!h.commitTreeViewSig.Peek())
			})
		})
		ui.DynamicOn(func() int {
			h.revSig.Get()
			if h.detail == nil {
				return 1
			}
			shown := filterChanges(h.detail.Changes, h.commitFileFilter)
			if len(shown) == 0 {
				return 3
			}
			if h.commitTreeViewSig.Get() {
				return 2
			}
			return 0
		}, func(mode int) {
			switch mode {
			case 1:
				a.changeNoteView(locales.ReadingChange())
			case 3:
				a.panelMessageView(locales.GitNoMatchingFiles())
			case 2:
				ui.List(func() []changeTreeRow {
					h.revSig.Get()
					if h.detail == nil {
						return nil
					}
					return buildChangeTreeRows(filterChanges(h.detail.Changes, h.commitFileFilter), h.commitCollapsedDirs)
				}, func(row changeTreeRow) string {
					if row.isDir {
						return "d:" + row.dir
					}
					return "f:" + row.change.Path
				}, func(row changeTreeRow, _ ui.ListRow) {
					a.commitTreeRowView(row)
				}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(4, 6))
			default:
				ui.List(func() []review.Change {
					h.revSig.Get()
					if h.detail == nil {
						return nil
					}
					return filterChanges(h.detail.Changes, h.commitFileFilter)
				}, func(change review.Change) string {
					return change.Path
				}, func(change review.Change, _ ui.ListRow) {
					a.fileChangeRowView(change, func() bool {
						return change.Path == h.fileSig.Get()
					}, false, func() {
						a.selectCommitFile(change.Path)
					}, nil)
				}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(4, 6))
			}
		})
	})
}

func (a *App) commitTreeRowView(item changeTreeRow) {
	h := &a.history
	if item.isDir {
		collapsed := h.commitCollapsedDirs[item.dir]
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(changeRowHeight),
			s.Gap(6),
			s.Padding(0, 8, 0, 8+float32(item.depth)*changeTreeIndent),
			s.Radius(radiusControl),
			s.Align(s.Center),
			hoverBg(func() s.Color { return a.currentPalette().glassHover }),
		).OnClick(func() {
			a.toggleCommitChangeDir(item.dir)
		}).Children(func() {
			chevron := symChevronDown
			if collapsed {
				chevron = symChevronRight
			}
			chromeIconBound(chevron, 11, func() s.Color { return a.currentPalette().muted })
			a.folderIconView(path.Base(item.dir), !collapsed)
			ui.Text(item.label).Style(s.FontSize(smallFontSize), s.MaxLines(1), s.Shrink(1), s.MinWidth(0))
			ui.Spacer()
			ui.Text(fmt.Sprint(item.totalCount)).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.NoShrink(true),
			)
		})
		return
	}
	change := item.change
	selectedFn := func() bool { return change.Path == h.fileSig.Get() }
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(changeRowHeight),
		s.Gap(7),
		s.Padding(0, 8, 0, 8+float32(item.depth)*changeTreeIndent),
		s.Radius(radiusControl),
		s.Align(s.Center),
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
	).OnClick(func() {
		a.selectCommitFile(change.Path)
	}).Children(func() {
		letter := kindLetterChar(change.Kind)
		ui.Text(letter).Style(
			s.Font("monospace"),
			s.FontSize(smallFontSize-1),
			s.FontWeight(600),
			s.TextColor(func() s.Color {
				_, color := kindLetter(change.Kind, a.currentPalette())
				return color
			}),
			s.Width(kindLetterWidth),
			s.NoShrink(true),
		)
		ui.Text(path.Base(change.Path)).Style(s.MaxLines(1), s.Shrink(1))
		ui.Spacer()
		a.changeCountsView(change)
	})
}

func (a *App) commitDiffPaneView() {
	h := &a.history
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Show(func() bool {
			h.revSig.Get()
			return h.detail != nil && h.fileSig.Get() != ""
		}, a.commitDiffHeaderView)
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
}

func (a *App) commitDiffHeaderView() {
	h := &a.history
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(32),
		s.NoShrink(true),
		s.Gap(6),
		s.Padding(0, 10, 0, 12),
		s.Align(s.Center),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.DynamicOn(h.fileSig.Get, func(filePath string) {
			if filePath == "" {
				return
			}
			a.pathCrumbsView(filePath)
			if h.detail != nil {
				if idx := slices.IndexFunc(h.detail.Changes, func(c review.Change) bool { return c.Path == filePath }); idx >= 0 {
					ui.Text(changeKindLabel(h.detail.Changes[idx])).Style(
						s.FontSize(smallFontSize-1),
						s.TextColor(func() s.Color { return a.currentPalette().muted }),
						s.Padding(0, 0, 0, 4),
						s.NoShrink(true),
					)
				}
			}
		})
		ui.Spacer()
		ui.Show(func() bool {
			h.revSig.Get()
			return !h.unreadable && h.diff != nil
		}, func() {
			a.glassCapsule(func() {
				alwaysEnabled := func() bool { return true }
				a.navCapsuleButton(symArrowUp, previousChangeKeys.label(), alwaysEnabled, func() {
					a.moveThroughCommit(-1)
				})
				a.navCapsuleButton(symArrowDown, nextChangeKeys.label(), alwaysEnabled, func() {
					a.moveThroughCommit(1)
				})
			})
		})
		ui.Show(func() bool {
			h.revSig.Get()
			filePath := h.fileSig.Get()
			if filePath == "" || h.detail == nil {
				return false
			}
			idx := slices.IndexFunc(h.detail.Changes, func(c review.Change) bool { return c.Path == filePath })
			return idx >= 0 && h.detail.Changes[idx].Kind != review.Deleted
		}, func() {
			a.glassActionButton(locales.OpenFile(), func() {
				if filePath := h.fileSig.Peek(); filePath != "" {
					a.openFile(filePath)
				}
			})
		})
	})
}

// commitHeaderView shows a commit's subject, copy-hash pill, stats, parents,
// refs, author, and timestamp.
func (a *App) commitHeaderView(commit review.Commit) {
	h := &a.history
	ui.Column().Style(
		s.Width(s.Fill),
		s.NoShrink(true),
		s.Gap(6),
		s.Padding(10, 14),
		s.Background(func() s.Color { return a.currentPalette().elevated.Alpha(0.45) }),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				h.revSig.Get()
				if h.commit.Subject != "" {
					return h.commit.Subject
				}
				return h.commit.Short
			}).Style(s.FontSize(13.5), s.FontWeight(600), s.MaxLines(2), s.Grow(1), s.Shrink(1), s.MinWidth(0))

			// Clickable copy-hash pill.
			ui.ButtonBase().Role(ui.RoleButton).Label(locales.GitCopyHash()).Tooltip(locales.GitCopyHash()).
				Style(
					s.Height(26),
					s.Padding(0, 9),
					s.Gap(5),
					s.Radius(radiusPill),
					s.Align(s.Center),
					s.NoShrink(true),
					s.Background(func() s.Color { return a.currentPalette().glassHover }),
					hoverBg(func() s.Color { return a.currentPalette().glassSelected }),
				).OnClick(func() {
				full := h.selected
				if full == "" {
					full = commit.Hash
				}
				a.copyText(full)
				a.tell(toast{tone: toneInfo, title: locales.CopiedToClipboard(), detail: full})
			}).Children(func() {
				ui.Text(func() string {
					h.revSig.Get()
					if h.commit.Short != "" {
						return h.commit.Short
					}
					return commit.Short
				}).Style(
					s.Font("monospace"),
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().text }),
				)
				chromeIconBound(symCopy, 11, func() s.Color { return a.currentPalette().muted })
			})

			// Total changed files & diff stats pill.
			ui.Show(func() bool {
				h.revSig.Get()
				return h.detail != nil && len(h.detail.Changes) > 0
			}, func() {
				ui.Row().Style(
					s.Height(26),
					s.Padding(0, 9),
					s.Gap(6),
					s.Radius(radiusPill),
					s.Align(s.Center),
					s.NoShrink(true),
					s.Background(func() s.Color { return a.currentPalette().glassHover }),
				).Children(func() {
					ui.Text(func() string {
						h.revSig.Get()
						if h.detail == nil {
							return ""
						}
						return locales.GitChangedFilesCount(len(h.detail.Changes))
					}).Style(
						s.FontSize(smallFontSize-1),
						s.TextColor(func() s.Color { return a.currentPalette().muted }),
					)
					ui.DynamicOn(func() struct{ a, r int } {
						h.revSig.Get()
						if h.detail == nil {
							return struct{ a, r int }{}
						}
						added, removed := changeStatsTotal(h.detail.Changes)
						return struct{ a, r int }{a: added, r: removed}
					}, func(st struct{ a, r int }) {
						a.statsSummaryView(st.a, st.r)
					})
				})
			})

			ui.Show(func() bool {
				h.revSig.Get()
				return h.diff != nil && !h.unreadable
			}, func() {
				a.diffLayoutButtonView()
			})
			a.glassActionButton(locales.CloseCommit(), a.dismissCommitInspector)
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(func() string {
				h.revSig.Get()
				c := h.commit
				if c.Author == "" {
					return ""
				}
				return c.Author + " · " + c.When.Format("2006-01-02 15:04")
			}).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.NoShrink(true),
			)
			a.commitRefBadgesView(commit.RefList, 0)
			ui.DynamicOn(func() string {
				h.revSig.Get()
				if h.detail == nil {
					return ""
				}
				return strings.Join(h.detail.Parents, " ")
			}, func(parentList string) {
				parents := strings.Fields(parentList)
				if len(parents) == 0 {
					return
				}
				ui.Spacer()
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(locales.GitParentsLabel()).Style(
						s.FontSize(refChipFontSize),
						s.TextColor(func() s.Color { return a.currentPalette().muted }),
					)
					for _, parentHash := range parents {
						ph := parentHash
						short := ph[:min(len(ph), 7)]
						ui.ButtonBase().Role(ui.RoleButton).Label(short).Tooltip(ph).
							Style(
								s.Padding(1, 6),
								s.Radius(radiusSmall),
								s.Background(func() s.Color { return a.currentPalette().glassHover }),
								hoverBg(func() s.Color { return a.currentPalette().glassSelected }),
							).OnClick(func() {
							a.selectCommitByHash(ph)
						}).Children(func() {
							ui.Text(short).Style(
								s.Font("monospace"),
								s.FontSize(refChipFontSize),
								s.TextColor(a.activeAccent),
							)
						})
					}
				})
			})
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
	h.graph = commitGraphLayout{maxLanes: 1}
	h.head = ""
	h.generation++
	h.searchGen++
	h.loading = false
	h.complete = false
	h.failure = ""
	h.commit = review.Commit{}
	h.preferred = ""
	h.detail = nil
	h.diff = nil
	h.unreadable = false
	h.landing = landNowhere
	h.commitCollapsedDirs = nil
	h.inspectorSplit = initialInspectorShare
	h.inspectorSplitSig.Set(initialInspectorShare)
	h.filesWidth = initialCommitFilesWidth
	h.filesWidthSig.Set(initialCommitFilesWidth)
	h.messageHeight = initialMessageHeight
	h.messageHeightSig.Set(initialMessageHeight)
	h.setScope(review.LogAllRefs, "")
	h.setQuery("")
	h.setInspectorHidden(false)
	h.setCommitTreeView(false)
	h.setCommitFileFilter("")
	h.setFile("")
	h.setSelected("")
}
