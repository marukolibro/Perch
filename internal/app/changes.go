package app

import (
	"context"
	"errors"

	"log/slog"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/marukolibro/Perch/internal/review"
	"github.com/marukolibro/Perch/internal/settings"
	"github.com/marukolibro/Perch/internal/workspace"
	"github.com/marukolibro/Perch/locales"
)

type diffViewKind uint8

const (
	diffViewEmpty diffViewKind = iota
	diffViewUnreadable
	diffViewLoading
	diffViewRendered
	diffViewReady
)

type diffViewKey struct {
	kind   diffViewKind
	diff   *editor.DiffState
	layout settings.DiffLayout
}

const (
	changesRefreshDelay time.Duration = 700 * time.Millisecond
	changeRowHeight     float32       = 28
	changeMarkSize      float32       = 18
	changedBlockBar     float32       = 3
	kindLetterWidth     float32       = 10
	// initialChangesShare is the percentage of the Git page the changes take
	// above the history at first.
	initialChangesShare      float32 = 50
	initialChangesFilesWidth float32 = 296
	changesSummaryBarHeight  float32 = 44
	changesFileBarHeight     float32 = 34
	changeBarHeight          float32 = 38
	autoExpandRefLimit       int     = 8
)

// Sections of the Git workspace stage.
const (
	gitSectionHistory int = 0
	gitSectionChanges int = 1
)

// What the Git page compares the work tree with, as indexes of its switch.
const (
	compareReview      int = 0
	compareUncommitted int = 1
	compareBranch      int = 2
)

// compareRequest is what one listing of the changes compares with.
type compareRequest struct {
	compare int
	branch  string
}

// gitReading is what one refresh of the Git page, or of the review alone,
// reads.
type gitReading struct {
	store       *review.Store
	listing     review.Listing
	head        review.Head
	hasHead     bool
	refs        review.RepoRefs
	hasRefs     bool
	branches    []string
	hasBranches bool
	worktrees   []review.Worktree
	err         error
}

// Indexes of the switch of a Markdown file's change.
const (
	changeRendered int = 0
	changeSource   int = 1
)

// lineRange is the lines from first up to end, exclusive, counted from 0.
type lineRange struct {
	first int
	end   int
}

// reviewAction changes the review's marks, off the main thread.
type reviewAction func(context.Context, *review.Store) error

// changesPanel is the state of the review of the window's project.
type changesPanel struct {
	store *review.Store
	// listing is the changes compared with what compare names. Its Version
	// is the review's snapshot, or the commit the work tree is compared with.
	listing          review.Listing
	unread           int
	loaded           bool
	notRepository    bool
	opening          bool
	staleWhileHidden bool
	failure          string

	compare int
	section int
	// branch is the branch compareBranch compares with.
	branch               string
	branches             []string
	refs                 review.RepoRefs
	refsAutoExpanded     bool
	localOpen            bool
	remoteOpen           bool
	tagsOpen             bool
	stashesOpen          bool
	worktreesSectionOpen bool
	worktrees            []review.Worktree
	// worktreesOpen controls the popover listing linked worktrees.
	worktreesOpen bool
	head          review.Head
	// split is the share of the page the changes take above the history.
	split      float32
	filesWidth float32
	fileFilter string

	treeView      bool
	unreadOnly    bool
	collapsedDirs map[string]bool

	running bool // a listing or review action is in flight
	again   bool
	queued  bool
	ctx     context.Context
	cancel  context.CancelFunc

	actions      []reviewAction
	actionWorker sync.WaitGroup

	selected string
	// shownVersion is the version whose texts the diff shows, which is the
	// one a mark on the selected file records.
	shownVersion string
	diff         *editor.DiffState
	unreadable   bool
	view         int
	preview      *document
	lineStarts   []int
	marks        []lineRange
	// reopen is where the last finished review stood, to undo finishing it.
	reopen *review.Checkpoint
	// readGeneration counts the changes to what has been read, and baselineKey
	// names the text the shown document is compared with.
	readGeneration uint64
	baselineKey    lineBaselineKey
	// landing is where the next file shown by moving between changes lands.
	landing changeLanding

	revSig           *ui.Signal[uint64]
	selectedSig      *ui.Signal[string]
	unreadSig        *ui.Signal[int]
	readGenSig       *ui.Signal[uint64]
	splitSig         *ui.Signal[float32]
	filesWidthSig    *ui.Signal[float32]
	fileFilterSig    *ui.Signal[string]
	sectionSig       *ui.Signal[int]
	compareSig       *ui.Signal[int]
	branchSig        *ui.Signal[string]
	localOpenSig     *ui.Signal[bool]
	remoteOpenSig    *ui.Signal[bool]
	tagsOpenSig      *ui.Signal[bool]
	stashesOpenSig   *ui.Signal[bool]
	wtSectionOpenSig *ui.Signal[bool]
	treeViewSig      *ui.Signal[bool]
	unreadOnlySig    *ui.Signal[bool]
	worktreesOpenSig *ui.Signal[bool]
	viewSig          *ui.Signal[int]
}

func (r *changesPanel) initSignals() {
	if r.revSig == nil {
		r.revSig = ui.NewSignal[uint64](0)
	}
	if r.selectedSig == nil {
		r.selectedSig = ui.NewSignal(r.selected)
	}
	if r.unreadSig == nil {
		r.unreadSig = ui.NewSignal(r.unread)
	}
	if r.readGenSig == nil {
		r.readGenSig = ui.NewSignal(r.readGeneration)
	}
	if r.splitSig == nil {
		r.splitSig = ui.NewSignal(initialChangesShare)
	}
	if r.filesWidthSig == nil {
		r.filesWidth = initialChangesFilesWidth
		r.filesWidthSig = ui.NewSignal(initialChangesFilesWidth)
	}
	if r.fileFilterSig == nil {
		r.fileFilterSig = ui.NewSignal(r.fileFilter)
	}
	if r.sectionSig == nil {
		r.sectionSig = ui.NewSignal(r.section)
	}
	if r.compareSig == nil {
		r.compareSig = ui.NewSignal(r.compare)
	}
	if r.branchSig == nil {
		r.branchSig = ui.NewSignal(r.branch)
	}
	if r.localOpenSig == nil {
		r.localOpen = true
		r.localOpenSig = ui.NewSignal(true)
	}
	if r.remoteOpenSig == nil {
		r.remoteOpenSig = ui.NewSignal(r.remoteOpen)
	}
	if r.tagsOpenSig == nil {
		r.tagsOpenSig = ui.NewSignal(r.tagsOpen)
	}
	if r.stashesOpenSig == nil {
		r.stashesOpen = true
		r.stashesOpenSig = ui.NewSignal(true)
	}
	if r.wtSectionOpenSig == nil {
		r.worktreesSectionOpen = true
		r.wtSectionOpenSig = ui.NewSignal(true)
	}
	if r.treeViewSig == nil {
		r.treeViewSig = ui.NewSignal(r.treeView)
	}
	if r.unreadOnlySig == nil {
		r.unreadOnlySig = ui.NewSignal(r.unreadOnly)
	}
	if r.worktreesOpenSig == nil {
		r.worktreesOpenSig = ui.NewSignal(r.worktreesOpen)
	}
	if r.viewSig == nil {
		r.viewSig = ui.NewSignal(r.view)
	}
}

func (r *changesPanel) setSection(section int) {
	r.initSignals()
	r.section = section
	r.sectionSig.Set(section)
	r.bump()
}

func (r *changesPanel) setFileFilter(query string) {
	r.initSignals()
	r.fileFilter = query
	r.fileFilterSig.Set(query)
	r.bump()
}

func (r *changesPanel) setLocalOpen(open bool) {
	r.initSignals()
	r.localOpen = open
	r.localOpenSig.Set(open)
}

func (r *changesPanel) setRemoteOpen(open bool) {
	r.initSignals()
	r.remoteOpen = open
	r.remoteOpenSig.Set(open)
}

func (r *changesPanel) setTagsOpen(open bool) {
	r.initSignals()
	r.tagsOpen = open
	r.tagsOpenSig.Set(open)
}

func (r *changesPanel) setStashesOpen(open bool) {
	r.initSignals()
	r.stashesOpen = open
	r.stashesOpenSig.Set(open)
}

func (r *changesPanel) setWorktreesSectionOpen(open bool) {
	r.initSignals()
	r.worktreesSectionOpen = open
	r.wtSectionOpenSig.Set(open)
}

func (r *changesPanel) bump() {
	r.initSignals()
	r.revSig.Set(r.revSig.Peek() + 1)
}

func (r *changesPanel) setSelected(relPath string) {
	r.initSignals()
	r.selected = relPath
	r.selectedSig.Set(relPath)
	r.bump()
}

func (r *changesPanel) setUnread(count int) {
	r.initSignals()
	r.unread = count
	r.unreadSig.Set(count)
	r.bump()
}

func (r *changesPanel) bumpReadGen() {
	r.initSignals()
	r.readGeneration++
	r.readGenSig.Set(r.readGeneration)
	r.bump()
}

func (r *changesPanel) setView(v int) {
	r.initSignals()
	r.view = v
	r.viewSig.Set(v)
	r.bump()
}

func (r *changesPanel) setCompare(c int) {
	r.initSignals()
	r.compare = c
	r.compareSig.Set(c)
	r.bump()
}

func (r *changesPanel) setBranch(branch string) {
	r.initSignals()
	r.branch = branch
	r.branchSig.Set(branch)
	r.bump()
}

func (r *changesPanel) setTreeView(on bool) {
	r.initSignals()
	r.treeView = on
	r.treeViewSig.Set(on)
	r.bump()
}

func (r *changesPanel) setUnreadOnly(on bool) {
	r.initSignals()
	r.unreadOnly = on
	r.unreadOnlySig.Set(on)
	r.bump()
}

func (r *changesPanel) setWorktreesOpen(on bool) {
	r.initSignals()
	r.worktreesOpen = on
	r.worktreesOpenSig.Set(on)
}

// setWindowHidden pauses automatic review refreshes while nothing of the window
// shows on screen, and runs one refresh as soon as the window returns if files
// changed meanwhile.
func (a *App) setWindowHidden(hidden bool) {
	if a.windowHidden == hidden {
		return
	}
	a.windowHidden = hidden
	if !hidden && a.review.staleWhileHidden {
		a.review.staleWhileHidden = false
		if !a.review.notRepository && a.root != "" {
			a.refreshChanges()
		}
	}
}

// showsChangesPanel reports whether the Git page is currently visible in the
// sidebar.
func (a *App) showsChangesPanel() bool {
	return !a.sidebarHidden && a.sidebarTab == sidebarChanges
}

// switchSidebarTab shows tab in the sidebar.
func (a *App) switchSidebarTab(tab int) {
	wasShowing := a.showsChangesPanel()
	a.setSidebarHidden(false)
	a.setSidebarTab(tab)
	a.followGitPageVisibility(wasShowing)
}

// followGitPageVisibility brings the changes up to date once the Git page
// showed or went away. The page needs its full reading as it shows. Leaving it
// from another comparison needs the review read again, so that the unread dot
// stays true to what is left to read.
func (a *App) followGitPageVisibility(wasShowing bool) {
	showing := a.showsChangesPanel()
	switch {
	case showing && !wasShowing:
		a.refreshChanges()
	case wasShowing && !showing && a.review.compare != compareReview && !a.review.notRepository:
		a.refreshChanges()
	}
}

// showChanges turns the sidebar to the review and brings it up to date.
func (a *App) showChanges() {
	if a.root == "" {
		return
	}
	a.setSidebarHidden(false)
	a.setSidebarTab(sidebarChanges)
	a.refreshChanges()
}

// beginReview fixes where the project's review starts as soon as the project
// opens, before an agent commits anything. The goroutine ends with that work, or
// when stopChanges cancels its context.
func (a *App) beginReview() {
	r := &a.review
	r.ctx, r.cancel = context.WithCancel(context.Background())
	r.opening = true
	ctx, root := r.ctx, a.root
	go func() {
		store, err := review.Open(ctx, root)
		// Only a folder outside Git is handed over without a store, so that
		// the window stops asking for changes it can never list. Any other
		// failure leaves that to the Git page, which reports it.
		outside := errors.Is(err, review.ErrNotRepository)
		if err != nil && !outside {
			slog.Warn("begin review", "root", root, "error", err)
		} else if err == nil {
			if err := store.Begin(ctx); err != nil {
				slog.Warn("begin review", "root", root, "error", err)
			}
		}
		a.post(func() { a.reviewBegun(ctx, store, outside) })
	}()
}

// reviewBegun takes the review's store once it is open, and reads the review
// for the Git button's mark. A folder outside Git is remembered instead: it
// lists nothing however its files change.
func (a *App) reviewBegun(ctx context.Context, store *review.Store, outside bool) {
	if ctx.Err() != nil {
		closeStore(store)
		return
	}
	a.review.opening = false
	if a.review.store != nil {
		closeStore(store)
		return
	}
	if outside {
		a.review.notRepository = true
		a.review.bump()
		return
	}
	if store == nil {
		return
	}
	a.review.store = store
	if a.windowHidden {
		a.review.staleWhileHidden = true
		return
	}
	a.refreshChanges()
}

// stopChanges ends the review's background work and lets go of its store.
func (a *App) stopChanges() {
	r := &a.review
	if r.cancel != nil {
		r.cancel()
	}
	r.actionWorker.Wait()
	closeStore(r.store)
	r.initSignals()
	r.store = nil
	r.listing = review.Listing{}
	r.loaded = false
	r.notRepository = false
	r.opening = false
	r.staleWhileHidden = false
	r.failure = ""
	r.branches = nil
	r.refs = review.RepoRefs{}
	r.refsAutoExpanded = false
	r.worktrees = nil
	r.head = review.Head{}
	r.split = initialChangesShare
	r.splitSig.Set(initialChangesShare)
	r.filesWidth = initialChangesFilesWidth
	r.filesWidthSig.Set(initialChangesFilesWidth)
	r.collapsedDirs = nil
	r.running = false
	r.again = false
	r.queued = false
	r.ctx = nil
	r.cancel = nil
	r.actions = nil
	r.shownVersion = ""
	r.diff = nil
	r.unreadable = false
	r.preview = nil
	r.lineStarts = nil
	r.marks = nil
	r.reopen = nil
	r.baselineKey = lineBaselineKey{}
	r.landing = landNowhere
	r.setSection(gitSectionHistory)
	r.setCompare(compareReview)
	r.setBranch("")
	r.setFileFilter("")
	r.setLocalOpen(true)
	r.setRemoteOpen(false)
	r.setTagsOpen(false)
	r.setStashesOpen(true)
	r.setWorktreesSectionOpen(true)
	r.setTreeView(false)
	r.setUnreadOnly(false)
	r.setWorktreesOpen(false)
	r.setView(changeRendered)
	r.setUnread(0)
	r.setSelected("")
	r.bumpReadGen()
	a.stopHistory()
}

// closeStore removes the store's temporary files off the main thread.
func closeStore(store *review.Store) {
	if store == nil {
		return
	}
	go func() {
		if err := store.Close(); err != nil {
			slog.Warn("close review store", "error", err)
		}
	}()
}

// refreshChanges lists the changes again. Listings and review actions take
// turns. If an action was queued during a listing, discard that listing so it
// cannot overwrite optimistic marks. List again after the last action.
// stopChanges cancels the listing's goroutine.
func (a *App) refreshChanges() {
	r := &a.review
	if r.busy() {
		r.again = true
		return
	}
	if r.ctx == nil {
		r.ctx, r.cancel = context.WithCancel(context.Background())
	}
	r.running, r.again, r.staleWhileHidden = true, false, false
	ctx, store, root := r.ctx, r.store, a.root
	if !a.showsChangesPanel() {
		go func() {
			reading := readReview(ctx, store, root)
			a.post(func() { a.reviewListed(ctx, reading) })
		}()
		return
	}
	request := r.request()
	go func() {
		reading := readGitPage(ctx, store, root, request)
		a.post(func() { a.changesListed(ctx, request, reading) })
	}()
}

// busy reports whether a listing or a review action runs or waits its turn.
func (r *changesPanel) busy() bool {
	return r.running || len(r.actions) != 0
}

func (r *changesPanel) request() compareRequest {
	return compareRequest{compare: r.compare, branch: r.branch}
}

// readReview lists only what the review has left to read, for the Git
// button's unread dot while the Git page is not showing.
func readReview(ctx context.Context, store *review.Store, root string) gitReading {
	reading := gitReading{}
	if reading.store, reading.err = openedStore(ctx, store, root); reading.err != nil {
		return reading
	}
	reading.listing, reading.err = reading.store.Changes(ctx)
	return reading
}

// readGitPage lists the changes and reads the branch the work tree is on and
// the branches to compare with. Metadata reads still run when listing changes
// fails, so the branch card, worktrees, and commit history stay usable.
func readGitPage(ctx context.Context, store *review.Store, root string, request compareRequest) gitReading {
	reading := gitReading{}
	if reading.store, reading.err = openedStore(ctx, store, root); reading.err != nil {
		return reading
	}
	var headErr, branchesErr error
	if head, err := review.ReadHead(ctx, root); err == nil {
		reading.head = head
		reading.hasHead = true
	} else {
		if ctx.Err() != nil {
			reading.err = err
			return reading
		}
		headErr = err
		slog.Warn("read head", "root", root, "error", err)
		if refHead, refErr := review.ReadHeadRef(ctx, root); refErr == nil {
			reading.head = refHead
			reading.hasHead = true
		}
	}
	if refs, err := review.ReadRefs(ctx, root); err == nil {
		reading.refs = refs
		reading.hasRefs = true
		reading.branches = review.BranchesFromRefs(refs)
		reading.hasBranches = true
	} else {
		if ctx.Err() != nil {
			reading.err = err
			return reading
		}
		branchesErr = err
		slog.Warn("list refs", "root", root, "error", err)
	}
	if worktrees, err := review.Worktrees(ctx, root); err == nil {
		reading.worktrees = worktrees
	} else if ctx.Err() == nil {
		slog.Warn("list worktrees", "root", root, "error", err)
	}
	reading.listing, reading.err = listChanges(ctx, reading.store, root, request)
	if reading.err == nil {
		reading.err = errors.Join(headErr, branchesErr)
	}
	return reading
}

// openedStore returns store, or opens the project's review when there is none
// yet.
func openedStore(ctx context.Context, store *review.Store, root string) (*review.Store, error) {
	if store != nil {
		return store, nil
	}
	return review.Open(ctx, root)
}

// listChanges lists what differs from what the request compares with.
func listChanges(ctx context.Context, store *review.Store, root string, request compareRequest) (review.Listing, error) {
	switch request.compare {
	case compareUncommitted:
		comparison, err := review.CompareWithHead(ctx, root)
		return review.Listing{Version: comparison.Base, Changes: comparison.Changes}, err
	case compareBranch:
		if request.branch == "" {
			return review.Listing{}, nil
		}
		comparison, err := review.CompareWithBranch(ctx, root, request.branch)
		return review.Listing{Version: comparison.Base, Changes: comparison.Changes}, err
	default:
		return store.Changes(ctx)
	}
}

// changesListed shows what readGitPage read, unless something made it stale.
func (a *App) changesListed(ctx context.Context, request compareRequest, reading gitReading) {
	if !a.takeListing(ctx, reading) {
		return
	}
	r := &a.review
	if a.showsChangesPanel() && request != r.request() {
		// The person chose something else to compare with meanwhile.
		a.refreshChanges()
		return
	}
	err := reading.err
	r.loaded = true
	r.failure = ""
	if reading.hasHead {
		r.head = reading.head
	}
	if reading.hasRefs {
		r.refs = reading.refs
		if !r.refsAutoExpanded {
			r.refsAutoExpanded = true
			r.setRemoteOpen(len(r.refs.Remote) <= autoExpandRefLimit)
			r.setTagsOpen(len(r.refs.Tags) <= autoExpandRefLimit)
		}
	}
	if reading.hasBranches {
		r.branches = reading.branches
	}
	if reading.worktrees != nil {
		r.worktrees = reading.worktrees
	}
	if err != nil {
		slog.Warn("list changes", "root", a.root, "compare", request.compare, "branch", request.branch, "error", err)
		r.failure = locales.ChangesFailed()
		r.bump()
	} else {
		r.listing = reading.listing
		if request.compare == compareReview {
			r.setUnread(unreadCount(reading.listing.Changes))
		} else {
			r.bump()
		}
		a.followSelectedChange()
		// Commits change what the tree shows without touching its files.
		a.refreshTreeStatus()
	}
	if !r.notRepository && a.showsChangesPanel() {
		a.followHead()
	}
	a.listAgainIfAsked()
}

// reviewListed keeps the unread dot true to what readReview read, and the
// review's listing too while the Git page compares with the review.
func (a *App) reviewListed(ctx context.Context, reading gitReading) {
	if !a.takeListing(ctx, reading) {
		return
	}
	r := &a.review
	if a.showsChangesPanel() {
		// The Git page opened meanwhile and needs its full reading.
		a.refreshChanges()
		return
	}
	if err := reading.err; err != nil {
		if !r.notRepository {
			slog.Warn("check unread changes", "root", a.root, "error", err)
		}
	} else {
		r.setUnread(unreadCount(reading.listing.Changes))
		if r.compare == compareReview {
			r.listing = reading.listing
			r.loaded = true
			r.failure = ""
			r.bump()
		}
	}
	a.listAgainIfAsked()
}

// takeListing ends a listing and adopts the store it opened. It reports false
// when the listing no longer counts: the project closed, or a review action
// queued meanwhile runs first.
func (a *App) takeListing(ctx context.Context, reading gitReading) bool {
	store := reading.store
	if ctx.Err() != nil {
		if store != nil && store != a.review.store {
			closeStore(store)
		}
		return false
	}
	r := &a.review
	switch {
	case r.store == nil:
		r.store = store
	case store != nil && store != r.store:
		closeStore(store)
	}
	r.running = false
	if a.startQueuedReviewAction() {
		return false
	}
	if errors.Is(reading.err, review.ErrNotRepository) {
		r.notRepository = true
		r.bump()
	} else if reading.err == nil {
		r.notRepository = false
		r.bump()
	}
	return true
}

// listAgainIfAsked runs the listing asked for while one ran, or leaves it for
// when the window shows again.
func (a *App) listAgainIfAsked() {
	r := &a.review
	if !r.again {
		return
	}
	r.again = false
	if a.windowHidden {
		r.staleWhileHidden = true
		return
	}
	a.refreshChanges()
}

// followSelectedChange shows the selected file as it now is, or leaves the diff
// when the file no longer differs.
func (a *App) followSelectedChange() {
	r := &a.review
	if r.selected == "" {
		return
	}
	change, found := r.change(r.selected)
	if !found {
		a.closeChange()
		return
	}
	a.loadSides(change)
}

func (r *changesPanel) change(relPath string) (review.Change, bool) {
	index := slices.IndexFunc(r.listing.Changes, func(c review.Change) bool { return c.Path == relPath })
	if index < 0 {
		return review.Change{}, false
	}
	return r.listing.Changes[index], true
}

// scheduleChangesRefresh follows the disk wherever the sidebar stands, waiting
// for a burst of writes to pass. While nothing of the window shows on screen,
// changes are remembered and refreshed once the window returns.
func (a *App) scheduleChangesRefresh() {
	r := &a.review
	// Outside Git there is nothing to list; while beginReview is still opening
	// the store, reviewBegun starts the first refresh.
	if r.notRepository || (r.opening && r.store == nil) || a.root == "" {
		return
	}
	if a.windowHidden {
		r.staleWhileHidden = true
		return
	}
	if r.queued {
		return
	}
	ctx := r.ctx
	r.queued = true
	a.after(changesRefreshDelay, func() {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		a.review.queued = false
		if a.review.notRepository || a.root == "" {
			return
		}
		if a.windowHidden {
			a.review.staleWhileHidden = true
			return
		}
		a.refreshChanges()
	})
}

// selectChange shows a file's change in the main area.
func (a *App) selectChange(relPath string) {
	change, found := a.review.change(relPath)
	if !found {
		return
	}
	a.closeChange()
	a.closeCommit()
	a.review.setSection(gitSectionChanges)
	a.review.setSelected(relPath)
	a.loadSides(change)
}

// closeChange leaves the diff and lets go of its texts.
func (a *App) closeChange() {
	r := &a.review
	r.shownVersion = ""
	r.diff, r.preview = nil, nil
	r.unreadable = false
	r.lineStarts, r.marks = nil, nil
	r.landing = landNowhere
	r.setView(changeRendered)
	r.setSelected("")
}

func (a *App) showsChange() bool {
	return a.sidebarTab == sidebarChanges && a.review.selected != ""
}

// showsGitWorkspace reports whether the full-stage Git workspace occupies the
// main floating island.
func (a *App) showsGitWorkspace() bool {
	return a.root != "" && a.sidebarTab == sidebarChanges && !a.review.notRepository
}

// setGitSection switches between the History graph and Changes review views.
func (a *App) setGitSection(section int) {
	a.review.setSection(section)
}

// openGitChanges shows the Changes & Review workspace in the given compare mode.
func (a *App) openGitChanges(compare int) {
	r := &a.review
	a.closeCommit()
	r.setSection(gitSectionChanges)
	if r.compare != compare {
		r.setCompare(compare)
		a.chooseCompare()
	}
}

// compareWithBranch opens the Changes workspace comparing the working tree
// against branch.
func (a *App) compareWithBranch(branch string) {
	r := &a.review
	a.closeCommit()
	r.setSection(gitSectionChanges)
	r.setBranch(branch)
	r.setCompare(compareBranch)
	a.chooseCompare()
}

// refreshGitAll reloads repository refs, changes, and commit history.
func (a *App) refreshGitAll() {
	a.refreshChanges()
	a.reloadHistory()
}

// leaveGitView puts away the change or commit the main area shows and leaves
// the Git workspace tab while preserving sidebarHidden.
func (a *App) leaveGitView() {
	a.closeChange()
	a.closeCommit()
	if a.sidebarTab == sidebarChanges {
		wasShowing := a.showsChangesPanel()
		a.setSidebarTab(sidebarFiles)
		a.followGitPageVisibility(wasShowing)
	}
}

// loadSides reads the texts of a change off the main thread.
func (a *App) loadSides(change review.Change) {
	r := &a.review
	ctx, store, root, version, request := r.ctx, r.store, a.root, r.listing.Version, r.request()
	go func() {
		sides, err := readSides(ctx, store, root, request, version, change)
		a.post(func() {
			if ctx.Err() == nil && a.review.selected == change.Path && a.review.request() == request {
				a.sidesLoaded(change, version, sides, err)
			}
		})
	}()
}

// readSides reads the two texts of a change: what is left to read of it in the
// review, or the file in the commit compared with and on disk.
func readSides(ctx context.Context, store *review.Store, root string, request compareRequest, version string, change review.Change) (review.Sides, error) {
	if request.compare == compareReview {
		return store.Sides(ctx, version, change)
	}
	return review.WorkTreeSides(ctx, root, version, change)
}

func (a *App) sidesLoaded(change review.Change, version string, sides review.Sides, err error) {
	r := &a.review
	if err != nil {
		slog.Warn("read change", "path", change.Path, "error", err)
		r.failure = locales.ChangesFailed()
		r.bump()
		return
	}
	r.shownVersion = version
	r.unreadable = sides.Unreadable
	if sides.Unreadable {
		r.diff, r.preview = nil, nil
		r.bump()
		return
	}
	if r.diff != nil && r.diff.Old.String() == sides.Old && r.diff.New.String() == sides.New {
		return
	}
	r.diff = a.newChangeDiff(change.Path, sides)
	r.preview = a.newChangePreview(change, sides.New)
	r.lineStarts = lineStartsOf(sides.New)
	r.bump()
}

func (a *App) newChangeDiff(relPath string, sides review.Sides) *editor.DiffState {
	language := editor.LanguageForText(path.Base(relPath), sides.New+sides.Old)
	before, after := editor.NewBuffer(sides.Old), editor.NewBuffer(sides.New)
	before.SetLanguage(language)
	after.SetLanguage(language)
	return &editor.DiffState{Old: before, New: after, Layout: editor.DiffUnified, LineHeight: codeLineHeight, ScrollPastEnd: true}
}

// newChangePreview prepares the rendered view of a Markdown file that still
// exists, and returns nil for any other file.
func (a *App) newChangePreview(change review.Change, text string) *document {
	d := newDocument(a.root, change.Path, workspace.TextFile{Text: text})
	if !d.isMarkdown() || change.Kind == review.Deleted {
		return nil
	}
	a.attachMarkdownActions(d)
	plain := &markdown.Options{Theme: a.look.markdown, LoadImage: d.markdownOptions.LoadImage, OnLink: d.markdownOptions.OnLink, HTML: d.markdownOptions.HTML}
	d.markdownOptions.Block = func(doc *parser.Document, index int) bool {
		return a.changedBlockView(doc, index, plain, d.previewFront.size)
	}
	return d
}

// changedBlockView marks a top-level block whose lines changed. Its offsets
// count from the end of the front matter, which takes the first skipped bytes.
func (a *App) changedBlockView(doc *parser.Document, index int, plain *markdown.Options, skipped int) bool {
	block := doc.Block(index)
	if block.Parent != 0 {
		return false
	}
	if !touchesRanges(a.review.marks, sourceLines(a.review.lineStarts, block.Start+skipped, block.End+skipped)) {
		return false
	}
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(4, 10, 4, 12),
		s.Radius(radiusSmall),
		s.Background(func() s.Color { return a.currentPalette().accent.Alpha(0.07) }),
		s.BorderColor(func() s.Color { return a.currentPalette().accent }),
		s.BorderWidth(0, 0, 0, changedBlockBar),
	).Children(func() {
		markdown.View(doc.Source()[block.Start:block.End], plain).Style(s.Width(s.Fill))
	})
	return true
}

// lineStartsOf returns the offset each line of text starts at.
func lineStartsOf(text string) []int {
	starts := []int{0}
	for offset := 0; ; {
		next := strings.IndexByte(text[offset:], '\n')
		if next < 0 {
			return starts
		}
		offset += next + 1
		starts = append(starts, offset)
	}
}

// sourceLines returns the lines a span of bytes covers.
func sourceLines(lineStarts []int, start int, end int) lineRange {
	first := sort.SearchInts(lineStarts, start+1) - 1
	last := sort.SearchInts(lineStarts, max(start, end-1)+1) - 1
	return lineRange{first: first, end: last + 1}
}

// changedRanges returns the new lines of each change. A deletion marks the line
// that follows it.
func changedRanges(hunks []editor.DiffHunk) []lineRange {
	ranges := make([]lineRange, 0, len(hunks))
	for _, hunk := range hunks {
		ranges = append(ranges, lineRange{first: hunk.NewStart, end: max(hunk.NewEnd, hunk.NewStart+1)})
	}
	return ranges
}

func touchesRanges(ranges []lineRange, lines lineRange) bool {
	return slices.ContainsFunc(ranges, func(r lineRange) bool { return r.first < lines.end && lines.first < r.end })
}

// newLineFor returns the line of the new text at a line of a diff's side.
func newLineFor(hunks []editor.DiffHunk, side editor.DiffSide, line int) int {
	if side == editor.DiffNew {
		return line
	}
	shift := 0
	for _, hunk := range hunks {
		if line < hunk.OldStart {
			break
		}
		if line < hunk.OldEnd {
			return hunk.NewStart
		}
		shift += (hunk.NewEnd - hunk.NewStart) - (hunk.OldEnd - hunk.OldStart)
	}
	return line + shift
}

// openSelectedChange goes from the diff to the same line of the full file.
func (a *App) openSelectedChange() {
	r := &a.review
	change, found := r.change(r.selected)
	if !found || change.Kind == review.Deleted {
		return
	}
	line := 0
	if r.diff != nil && !a.showsRenderedChange() {
		line = newLineFor(r.diff.Hunks(), r.diff.ActiveSide(), r.diff.CursorPos().Line)
	}
	position := editor.Pos{Line: line}
	a.openAt(change.Path, position, position)
}

func (a *App) showsRenderedChange() bool {
	return a.review.preview != nil && a.review.view == changeRendered
}

// runReviewAction starts an action or queues it in the order requested.
func (a *App) runReviewAction(action reviewAction) {
	r := &a.review
	if r.store == nil {
		return
	}
	if r.busy() {
		r.actions = append(r.actions, action)
		return
	}
	a.startReviewAction(action)
}

// startQueuedReviewAction gives the oldest action its turn after other work ends.
func (a *App) startQueuedReviewAction() bool {
	r := &a.review
	if len(r.actions) == 0 {
		return false
	}
	action := r.actions[0]
	r.actions[0] = nil
	r.actions = r.actions[1:]
	a.startReviewAction(action)
	return true
}

// startReviewAction starts a worker owned by this window's review.
// stopChanges cancels and waits for it before discarding the rest of the queue.
func (a *App) startReviewAction(action reviewAction) {
	r := &a.review
	ctx, store := r.ctx, r.store
	r.running = true
	r.actionWorker.Go(func() {
		if ctx.Err() != nil {
			return
		}
		err := action(ctx, store)
		if ctx.Err() != nil {
			return
		}
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			r.running = false
			if err != nil {
				a.setNotice(toast{title: locales.ReviewUpdateFailed(), detail: err.Error()})
			}
			r.bumpReadGen()
			if !a.startQueuedReviewAction() {
				a.refreshChanges()
			}
		})
	})
}

// setReviewed marks a file, showing the mark at once.
func (a *App) setReviewed(relPath string, reviewed bool) {
	r := &a.review
	version := r.listing.Version
	if relPath == r.selected && r.shownVersion != "" {
		version = r.shownVersion
	}
	index := slices.IndexFunc(r.listing.Changes, func(c review.Change) bool { return c.Path == relPath })
	if index < 0 {
		return
	}
	changes := slices.Clone(r.listing.Changes)
	marked := []review.Change{changes[index]}
	changes[index].Reviewed = reviewed
	r.listing.Changes = changes
	if r.compare == compareReview {
		r.setUnread(unreadCount(changes))
	} else {
		r.bump()
	}
	a.runReviewAction(func(ctx context.Context, store *review.Store) error {
		if reviewed {
			return store.MarkReviewed(ctx, version, marked)
		}
		return store.MarkUnreviewed(ctx, marked)
	})
}

// markSelectedReviewed marks the file on screen and moves on to the next unread
// one.
func (a *App) markSelectedReviewed() {
	r := &a.review
	if !a.showsChange() || r.compare != compareReview {
		return
	}
	next := nextUnread(r.listing.Changes, r.selected)
	a.setReviewed(r.selected, true)
	if next != "" {
		a.selectChange(next)
	}
}

// nextUnread returns the unread file after relPath, going round to the start,
// or nothing when no other file is unread.
func nextUnread(changes []review.Change, relPath string) string {
	start := slices.IndexFunc(changes, func(c review.Change) bool { return c.Path == relPath })
	for step := 1; step < len(changes); step++ {
		candidate := changes[(start+step+len(changes))%len(changes)]
		if !candidate.Reviewed && candidate.Path != relPath {
			return candidate.Path
		}
	}
	return ""
}

func (a *App) markAllReviewed() {
	r := &a.review
	version := r.listing.Version
	changes := slices.Clone(r.listing.Changes)
	marked := make([]review.Change, 0, len(changes))
	for index := range changes {
		if !changes[index].Reviewed {
			marked = append(marked, changes[index])
			changes[index].Reviewed = true
		}
	}
	r.listing.Changes = changes
	if r.compare == compareReview {
		r.setUnread(0)
	} else {
		r.bump()
	}
	a.runReviewAction(func(ctx context.Context, store *review.Store) error {
		return store.MarkReviewed(ctx, version, marked)
	})
}

// finishReview starts a new review from what was just read.
func (a *App) finishReview() {
	version := a.review.listing.Version
	a.closeChange()
	a.review.listing.Changes = nil
	a.review.setUnread(0)
	a.runReviewAction(func(ctx context.Context, store *review.Store) error {
		checkpoint, err := store.Finish(ctx, version)
		if err != nil {
			return err
		}
		a.post(func() {
			if ctx.Err() == nil {
				a.review.reopen = &checkpoint
				a.review.bump()
			}
		})
		return nil
	})
}

// reopenReview undoes finishing the last review, keeping the offer until the
// review is back.
func (a *App) reopenReview() {
	checkpoint := a.review.reopen
	a.runReviewAction(func(ctx context.Context, store *review.Store) error {
		if err := store.Reopen(ctx, *checkpoint); err != nil {
			return err
		}
		a.post(func() {
			if ctx.Err() == nil && a.review.reopen == checkpoint {
				a.review.reopen = nil
				a.review.bump()
			}
		})
		return nil
	})
}

func unreadCount(changes []review.Change) int {
	count := 0
	for index := range changes {
		if !changes[index].Reviewed {
			count++
		}
	}
	return count
}

// changesPanelView renders the repository navigator in the sidebar.
func (a *App) changesPanelView() {
	a.gitNavigatorView()
}

// gitStageView renders the active Git workspace inside the main floating island.
func (a *App) gitStageView() {
	ui.DynamicOn(a.review.sectionSig.Get, func(section int) {
		if section == gitSectionChanges {
			a.gitChangesStageView()
			return
		}
		a.gitHistoryStageView()
	})
}

// gitChangesStageView renders the Changes & Review workspace: a top summary
// and mode bar above a resizable [changed files | diff / overview] split.
func (a *App) gitChangesStageView() {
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
	ui.Watch(r.filesWidthSig.Get, func(width float32, _ float32) {
		r.filesWidth = width
	})
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.changesSummaryBarView()
		ui.DynamicOn(func() string {
			r.revSig.Get()
			return changesMessage(r)
		}, func(message string) {
			if message != "" {
				a.panelMessageView(message)
				return
			}
			ui.Split(r.filesWidthSig, a.changesFilesPaneView, a.changesRightPaneView).
				Reset(initialChangesFilesWidth).
				Limits(ui.SplitLimits{FirstMin: 210, FirstMax: 480, SecondMin: 300}).
				Style(s.Grow(1), s.Width(s.Fill))
		})
	})
}

func changeStatsTotal(changes []review.Change) (added int, removed int) {
	for _, change := range changes {
		added += change.Added
		removed += change.Removed
	}
	return added, removed
}

func (a *App) statsSummaryView(added int, removed int) {
	if added == 0 && removed == 0 {
		return
	}
	ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		if added > 0 {
			ui.Textf("+%d", added).Style(
				s.Font("monospace"),
				s.FontSize(smallFontSize-1),
				s.FontWeight(500),
				s.TextColor(func() s.Color { return a.currentPalette().added }),
				s.NoShrink(true),
			)
		}
		if removed > 0 {
			ui.Textf("−%d", removed).Style(
				s.Font("monospace"),
				s.FontSize(smallFontSize-1),
				s.FontWeight(500),
				s.TextColor(func() s.Color { return a.currentPalette().danger }),
				s.NoShrink(true),
			)
		}
	})
}

func (a *App) changesSummaryBarView() {
	r := &a.review
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(changesSummaryBarHeight),
		s.NoShrink(true),
		s.Gap(10),
		s.Padding(0, 12),
		s.Align(s.Center),
		s.Background(func() s.Color { return a.currentPalette().elevated.Alpha(0.45) }),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		ui.Box().Style(s.MinWidth(296), s.NoShrink(true)).Children(func() {
			a.compareSwitchView(r.compareSig)
		})
		ui.Show(func() bool {
			r.revSig.Get()
			return r.compareSig.Get() == compareBranch && len(r.branches) > 0
		}, func() {
			ui.Select(r.branchSig, func() []string {
				r.revSig.Get()
				return otherBranches(r.branches, r.head.Branch)
			}).Style(s.Width(160), s.NoShrink(true))
		})
		ui.DynamicOn(func() struct {
			compare int
			total   int
			read    int
			added   int
			removed int
		} {
			r.revSig.Get()
			added, removed := changeStatsTotal(r.listing.Changes)
			return struct {
				compare int
				total   int
				read    int
				added   int
				removed int
			}{
				compare: r.compare,
				total:   len(r.listing.Changes),
				read:    len(r.listing.Changes) - unreadCount(r.listing.Changes),
				added:   added,
				removed: removed,
			}
		}, func(st struct {
			compare int
			total   int
			read    int
			added   int
			removed int
		}) {
			if st.total == 0 {
				return
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				if st.compare == compareReview {
					ui.Text(locales.ReviewProgress(st.read, st.total)).Style(
						s.FontSize(smallFontSize-1),
						s.TextColor(func() s.Color { return a.currentPalette().muted }),
						s.SingleLine(true),
					)
					ui.Box().Style(
						s.Width(84),
						s.Height(5),
						s.Radius(3),
						s.Background(func() s.Color { return a.currentPalette().glassHover }),
						s.Overflow(s.Clip),
					).Children(func() {
						ui.Box().Style(
							s.Width(s.Percent(float32(st.read)/float32(st.total)*100)),
							s.Height(s.Fill),
							s.Radius(3),
							s.Background(a.activeAccent),
						)
					})
				} else {
					ui.Text(locales.GitChangedFilesCount(st.total)).Style(
						s.FontSize(smallFontSize-1),
						s.TextColor(func() s.Color { return a.currentPalette().muted }),
						s.SingleLine(true),
					)
				}
				a.statsSummaryView(st.added, st.removed)
			})
		})
		ui.Spacer()
		ui.Show(func() bool { return r.compareSig.Get() == compareReview }, func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Show(func() bool {
					r.revSig.Get()
					return r.reopen != nil
				}, func() {
					a.glassActionButton(locales.ReopenReview(), func() {
						a.reopenReview()
					})
				})
				ui.DynamicOn(func() int {
					r.revSig.Get()
					if len(r.listing.Changes) == 0 {
						return 0
					}
					if unreadCount(r.listing.Changes) > 0 {
						return 1
					}
					return 2
				}, func(state int) {
					switch state {
					case 1:
						a.glassActionButton(locales.MarkAllReviewed(), func() {
							a.markAllReviewed()
						})
					case 2:
						a.glassTintButton(locales.FinishReview(), func() {
							a.finishReview()
						})
					}
				})
			})
		})
	})
}

func (a *App) changesFilesPaneView() {
	r := &a.review
	reviewingFn := func() bool { return r.compareSig.Get() == compareReview }
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 1, 0, 0),
	).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(changesFileBarHeight),
			s.NoShrink(true),
			s.Gap(4),
			s.Padding(0, 6, 0, 8),
			s.Align(s.Center),
			s.BorderColor(func() s.Color { return a.currentPalette().border }),
			s.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			a.inlineFilterBox(r.fileFilterSig, locales.GitFilterFilesPlaceholder(), r.setFileFilter)
			ui.Show(reviewingFn, func() {
				a.pathBarButton(symEyeOff, locales.HideReviewed(), r.unreadOnlySig.Get, func() {
					r.setUnreadOnly(!r.unreadOnlySig.Peek())
				})
			})
			a.pathBarButton(symTree, locales.ChangeViewTree(), r.treeViewSig.Get, func() {
				r.setTreeView(!r.treeViewSig.Peek())
			})
		})
		ui.DynamicOn(func() int {
			r.revSig.Get()
			shown := r.visibleChanges()
			if len(shown) == 0 {
				if r.compare == compareReview && r.unreadOnly && unreadCount(r.listing.Changes) == 0 && strings.TrimSpace(r.fileFilter) == "" {
					return 1
				}
				return 3
			}
			if r.treeViewSig.Get() {
				return 2
			}
			return 0
		}, func(mode int) {
			switch mode {
			case 1:
				a.panelMessageView(locales.AllFilesReviewed())
			case 3:
				a.panelMessageView(locales.GitNoMatchingFiles())
			case 2:
				ui.List(func() []changeTreeRow {
					r.revSig.Get()
					return buildChangeTreeRows(r.visibleChanges(), r.collapsedDirs)
				}, func(row changeTreeRow) string {
					if row.isDir {
						return "d:" + row.dir
					}
					return "f:" + row.change.Path
				}, func(row changeTreeRow, _ ui.ListRow) {
					a.changeTreeRowView(row)
				}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(4, 6))
			default:
				ui.List(func() []review.Change {
					r.revSig.Get()
					return r.visibleChanges()
				}, func(change review.Change) string {
					return change.Path
				}, func(change review.Change, _ ui.ListRow) {
					a.changeRowView(change)
				}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(4, 6))
			}
		})
	})
}

func (a *App) inlineFilterBox(sig *ui.Signal[string], placeholder string, onChange func(string)) {
	ui.Row().Style(
		s.Grow(1),
		s.Shrink(1),
		s.MinWidth(0),
		s.Height(24),
		s.Padding(0, 6),
		s.Gap(5),
		s.Align(s.Center),
		s.Radius(radiusSmall),
		s.Background(func() s.Color { return a.currentPalette().elevated }),
		s.BorderWidth(1),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		focusWithinBorder(a.activeAccent),
	).Children(func() {
		chromeIconBound(symSearch, 11.5, func() s.Color { return a.currentPalette().muted })
		ui.TextInputBase(sig).
			Placeholder(placeholder).
			OnChange(func() {
				onChange(sig.Peek())
			}).
			Label(placeholder).
			Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(smallFontSize-1))
		ui.Show(func() bool { return sig.Get() != "" }, func() {
			ui.ButtonBase().Role(ui.RoleButton).Label(locales.ClearSearch()).
				Style(
					s.Width(16), s.Height(16),
					s.Align(s.Center), s.Justify(s.Center),
					s.Radius(radiusSmall),
					s.NoShrink(true),
					hoverBg(func() s.Color { return a.currentPalette().glassHover }),
				).
				OnClick(func() { onChange("") }).
				Children(func() {
					chromeIconBound(symClose, 9.5, func() s.Color { return a.currentPalette().muted })
				})
		})
	})
}

func (a *App) changesRightPaneView() {
	r := &a.review
	ui.DynamicOn(func() bool {
		r.revSig.Get()
		return r.selectedSig.Get() != ""
	}, func(hasSelected bool) {
		if !hasSelected {
			a.changesOverviewView()
			return
		}
		a.changeView()
	})
}

func (a *App) changesOverviewView() {
	r := &a.review
	ui.Column().Style(
		s.Grow(1),
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Padding(24),
	).Children(func() {
		ui.Column().Style(
			s.Width(380),
			s.Gap(14),
			s.Padding(22, 24),
			s.Radius(radiusCard),
			s.Background(func() s.Color { return a.currentPalette().elevated.Alpha(0.65) }),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color { return a.currentPalette().border }),
			s.Align(s.Center),
		).Children(func() {
			chromeIconBound(symGit, 24, a.activeAccent)
			ui.Text(func() string {
				r.revSig.Get()
				return locales.GitOverviewSummary(len(r.listing.Changes))
			}).Style(s.FontSize(15), s.FontWeight(600))
			ui.DynamicOn(func() struct {
				added     int
				removed   int
				modified  int
				addedF    int
				deleted   int
				renamed   int
				untracked int
			} {
				r.revSig.Get()
				var out struct {
					added     int
					removed   int
					modified  int
					addedF    int
					deleted   int
					renamed   int
					untracked int
				}
				for _, c := range r.listing.Changes {
					out.added += c.Added
					out.removed += c.Removed
					switch c.Kind {
					case review.Added:
						out.addedF++
					case review.Deleted:
						out.deleted++
					case review.Renamed:
						out.renamed++
					case review.Untracked:
						out.untracked++
					default:
						out.modified++
					}
				}
				return out
			}, func(st struct {
				added     int
				removed   int
				modified  int
				addedF    int
				deleted   int
				renamed   int
				untracked int
			}) {
				a.statsSummaryView(st.added, st.removed)
				ui.Row().Style(s.Wrap(true), s.Gap(6), s.Justify(s.Center)).Children(func() {
					a.statusBreakdownChip("M", st.modified, func() s.Color { return a.currentPalette().warning })
					a.statusBreakdownChip("A", st.addedF, func() s.Color { return a.currentPalette().added })
					a.statusBreakdownChip("D", st.deleted, func() s.Color { return a.currentPalette().danger })
					a.statusBreakdownChip("R", st.renamed, a.activeAccent)
					a.statusBreakdownChip("U", st.untracked, func() s.Color { return a.currentPalette().str })
				})
			})
			ui.Text(locales.GitSelectFileHint()).Style(
				s.FontSize(smallFontSize),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.TextAlign(s.Center),
			)
			ui.Show(func() bool {
				r.revSig.Get()
				return len(r.listing.Changes) > 0
			}, func() {
				a.glassTintButton(locales.GitStartReviewing(), func() {
					if target := firstFileToInspect(r.visibleChanges(), r.listing.Changes); target != "" {
						a.selectChange(target)
					}
				})
			})
		})
	})
}

func (a *App) statusBreakdownChip(letter string, count int, colorFn func() s.Color) {
	if count <= 0 {
		return
	}
	ui.Row().Style(
		s.Gap(4),
		s.Padding(2, 8),
		s.Radius(radiusPill),
		s.Align(s.Center),
		s.Background(func() s.Color { return colorFn().Alpha(0.12) }),
		s.BorderWidth(1),
		s.BorderColor(func() s.Color { return colorFn().Alpha(0.30) }),
	).Children(func() {
		ui.Text(letter).Style(s.Font("monospace"), s.FontSize(smallFontSize-1), s.FontWeight(600), s.TextColor(colorFn))
		ui.Textf("%d", count).Style(s.FontSize(smallFontSize-1), s.FontWeight(500), s.TextColor(colorFn))
	})
}

func firstFileToInspect(visible []review.Change, all []review.Change) string {
	for _, c := range visible {
		if !c.Reviewed {
			return c.Path
		}
	}
	if len(visible) > 0 {
		return visible[0].Path
	}
	for _, c := range all {
		if !c.Reviewed {
			return c.Path
		}
	}
	if len(all) > 0 {
		return all[0].Path
	}
	return ""
}

// panelMessageView fills a part of the sidebar with a message.
func (a *App) panelMessageView(message string) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12), s.Padding(0, 20)).Children(func() {
		ui.Text(message).Style(s.TextColor(func() s.Color { return a.currentPalette().muted }), s.TextAlign(s.Center))
		a.reopenReviewView()
	})
}

// changesMessage says why the panel lists no files, and is empty when it does.
func changesMessage(r *changesPanel) string {
	switch {
	case r.failure != "":
		return r.failure
	case !r.loaded:
		return locales.ReadingChanges()
	case r.compare == compareBranch && r.branch == "":
		return locales.NoOtherBranch()
	case len(r.listing.Changes) > 0:
		return ""
	case r.compare == compareUncommitted:
		return locales.NothingUncommitted()
	case r.compare == compareBranch:
		return locales.NoChangesSinceBranch(r.branch)
	default:
		return locales.NoChanges()
	}
}

// reopenReviewView offers to undo finishing the last review.
func (a *App) reopenReviewView() {
	ui.Show(func() bool {
		a.review.revSig.Get()
		return a.review.reopen != nil
	}, func() {
		a.sidebarGlassActionButton(locales.ReopenReview(), func() {
			a.reopenReview()
		}).Style(s.Width(s.Fill))
	})
}

func (a *App) changeRowView(change review.Change) {
	reviewing := a.review.compare == compareReview
	var onMark func()
	if reviewing {
		onMark = func() { a.setReviewed(change.Path, !change.Reviewed) }
	}
	a.fileChangeRowView(change, func() bool {
		return change.Path == a.review.selectedSig.Get()
	}, reviewing, func() {
		a.selectChange(change.Path)
	}, onMark)
}

// fileChangeRowView builds a row of a changed file, with its review mark when
// marked is true.
func (a *App) fileChangeRowView(change review.Change, selectedFn func() bool, marked bool, onClick func(), onMark func()) {
	name := path.Base(change.Path)
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(changeRowHeight),
		s.Gap(7),
		s.Padding(0, 8),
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
	).OnClick(onClick).Children(func() {
		if marked && onMark != nil {
			a.changeMarkView(change, onMark)
		}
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
		// The name gives way last: its folder is cut first, as it shrinks
		// from no width of its own.
		ui.Text(name).Style(
			s.MaxLines(1),
			s.Shrink(1),
			s.TextColor(func() s.Color {
				colors := a.currentPalette()
				if marked && change.Reviewed {
					return colors.muted
				}
				return colors.text
			}),
		)
		if change.Kind == review.Renamed {
			ui.Text("← "+change.OldPath).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
				s.Shrink(1),
				s.MinWidth(0),
			)
		} else if dir := path.Dir(change.Path); dir != "." {
			ui.Text(dir).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
				s.Shrink(1),
				s.MinWidth(0),
			)
		}
		ui.Spacer()
		a.changeCountsView(change)
	})
}

// kindLetterChar returns the single-letter Git status indicator for kind.
func kindLetterChar(kind review.Kind) string {
	switch kind {
	case review.Added:
		return "A"
	case review.Deleted:
		return "D"
	case review.Untracked:
		return "U"
	case review.Renamed:
		return "R"
	default:
		return "M"
	}
}

// kindLetter is the letter Git shows for what happened to a file, in its color.
func kindLetter(kind review.Kind, colors palette) (string, s.Color) {
	letter := kindLetterChar(kind)
	switch kind {
	case review.Added:
		return letter, colors.str
	case review.Deleted:
		return letter, colors.danger
	case review.Untracked:
		return letter, colors.str
	case review.Renamed:
		return letter, colors.accent
	default:
		return letter, colors.warning
	}
}

// changeMarkView builds the button that marks a file.
func (a *App) changeMarkView(change review.Change, onClick func()) {
	label := locales.MarkPathReviewed(change.Path)
	icon := symCircle
	if change.Reviewed {
		label = locales.MarkPathUnread(change.Path)
		icon = symCheck
	}
	ui.ButtonBase().Role(ui.RoleButton).Label(label).
		Style(s.Width(changeMarkSize), s.Height(changeMarkSize), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
		OnClick(onClick).
		Children(func() {
			chromeIconBound(icon, iconFontSize, func() s.Color {
				if change.Reviewed {
					return a.activeAccent()
				}
				return a.currentPalette().muted
			})
		})
}

func (a *App) changeCountsView(change review.Change) {
	small := smallFontSize - 1
	if change.Binary {
		ui.Text(locales.BinaryFile()).Style(
			s.FontSize(small),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.NoShrink(true),
		)
		return
	}
	if change.Added > 0 {
		ui.Textf("+%d", change.Added).Style(
			s.FontSize(small),
			s.TextColor(func() s.Color { return a.currentPalette().str }),
			s.NoShrink(true),
		)
	}
	if change.Removed > 0 {
		ui.Textf("−%d", change.Removed).Style(
			s.FontSize(small),
			s.TextColor(func() s.Color { return a.currentPalette().danger }),
			s.NoShrink(true),
		)
	}
}

func (a *App) changeView() {
	r := &a.review
	ui.DynamicOn(func() string {
		r.revSig.Get()
		return r.selectedSig.Get()
	}, func(selected string) {
		change, found := r.change(selected)
		if !found {
			return
		}
		a.landOnChange()
		ui.Column().Key(selected).Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.changeBarView(change)
			ui.DynamicOn(func() diffViewKey {
				r.revSig.Get()
				r.viewSig.Get()
				if r.unreadable {
					return diffViewKey{kind: diffViewUnreadable}
				}
				if r.diff == nil {
					return diffViewKey{kind: diffViewLoading}
				}
				if a.showsRenderedChange() {
					return diffViewKey{kind: diffViewRendered}
				}
				return diffViewKey{kind: diffViewReady, diff: r.diff, layout: a.settingsSig.Get().DiffLayout}
			}, func(key diffViewKey) {
				switch key.kind {
				case diffViewUnreadable:
					a.changeNoteView(locales.CannotShowAsText())
				case diffViewLoading:
					a.changeNoteView(locales.ReadingChange())
				case diffViewRendered:
					a.renderedChangeView()
				default:
					diff := key.diff
					ui.Effect(func() {
						diff.Theme = a.currentLook().code
						a.settingsSig.Get()
						a.applyDiffSettings(diff)
						diff.Refresh()
					})
					editor.DiffView(diff).Style(s.Grow(1), s.Width(s.Fill)).
						OnShortcut(0, ui.KeyEnter, a.openSelectedChange).
						ContextMenu(a.diffMenu)
					ui.Watch(func() struct {
						comparing bool
						hunks     int
					} {
						return struct {
							comparing bool
							hunks     int
						}{comparing: diff.Comparing(), hunks: len(diff.Hunks())}
					}, func(state struct {
						comparing bool
						hunks     int
					}, _ struct {
						comparing bool
						hunks     int
					}) {
						if !state.comparing && state.hunks > 0 {
							a.landOnChange()
						}
					})
				}
			})
		})
	})
}

func (a *App) changeNoteView(message string) {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text(message).Style(s.TextColor(func() s.Color { return a.currentPalette().muted }))
	})
}

func (a *App) renderedChangeView() {
	r := &a.review
	if r.diff == nil || r.preview == nil {
		return
	}
	diff := r.diff
	ui.Effect(func() {
		r.marks = changedRanges(diff.Hunks())
	})
	ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Overflow(s.Clip)).Children(func() {
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(readingPadTop, readingPadSide), s.Align(s.Center)).Children(func() {
			ui.Effect(func() {
				r.preview.markdownOptions.Theme = a.currentLook().markdown
			})
			a.markdownPreviewView(r.preview, func(body func() string) ui.Element {
				return markdown.View(body, r.preview.markdownOptions).Element
			})
		})
		a.scrollEdgeTop(20)
	})
}

func (a *App) changeBarView(change review.Change) {
	r := &a.review
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(changeBarHeight),
		s.NoShrink(true),
		s.Gap(6),
		s.PaddingStart(14),
		s.PaddingEnd(10),
		s.Align(s.Center),
		s.BorderColor(func() s.Color { return a.currentPalette().border }),
		s.BorderWidth(0, 0, 1, 0),
	).Children(func() {
		a.pathCrumbsView(change.Path)
		ui.Text(changeKindLabel(change)).Style(
			s.FontSize(smallFontSize-1),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.Padding(0, 0, 0, 6),
		)
		ui.Spacer()
		ui.Show(func() bool {
			r.revSig.Get()
			return !r.unreadable && r.diff != nil
		}, func() {
			a.glassCapsule(func() {
				alwaysEnabled := func() bool { return true }
				a.navCapsuleButton(symArrowUp, previousChangeKeys.label(), alwaysEnabled, func() {
					a.moveToChange(-1)
				})
				a.navCapsuleButton(symArrowDown, nextChangeKeys.label(), alwaysEnabled, func() {
					a.moveToChange(1)
				})
			})
		})
		ui.Show(func() bool {
			r.revSig.Get()
			return r.preview != nil
		}, func() {
			a.modePillSwitcher(r.viewSig, r.setView, []modeOption{
				{value: changeRendered, label: locales.ChangeRendered()},
				{value: changeSource, label: locales.ChangeDiff()},
			})
		})
		ui.Show(func() bool {
			r.revSig.Get()
			r.viewSig.Get()
			return !a.showsRenderedChange() && !r.unreadable
		}, func() {
			a.diffLayoutButtonView()
		})
		if change.Kind != review.Deleted {
			a.glassActionButton(locales.OpenFile(), func() {
				a.openSelectedChange()
			})
		}
		ui.Show(func() bool { return r.compareSig.Get() == compareReview }, func() {
			ui.DynamicOn(func() bool {
				r.revSig.Get()
				if cur, ok := r.change(change.Path); ok {
					return cur.Reviewed
				}
				return change.Reviewed
			}, func(reviewed bool) {
				if reviewed {
					a.glassActionButton(locales.MarkUnread(), func() {
						a.setReviewed(change.Path, false)
					})
					return
				}
				a.glassTintButton(locales.MarkReviewed(), func() {
					a.markSelectedReviewed()
				})
			})
		})
	})
}

func changeKindLabel(change review.Change) string {
	switch change.Kind {
	case review.Added:
		return locales.KindAdded()
	case review.Deleted:
		return locales.KindDeleted()
	case review.Untracked:
		return locales.KindUntracked()
	case review.Renamed:
		return locales.KindRenamed(change.OldPath)
	default:
		return locales.KindModified()
	}
}
