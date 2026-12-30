package app

import (
	"context"
	"log/slog"
	"path"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/internal/search"
	"github.com/marukolibro/Perch/locales"
)

const (
	quickOpenLimit   int = 50
	markedTextWeight int = 600
)

// quickOpen is the state of the file finder. It holds the file list only
// while it shows, so that a closed finder costs no memory.
type quickOpen struct {
	open     bool
	lineOnly bool
	query    string
	loaded   bool
	listing  search.Listing
	matches  []search.PathMatch
	chosen   int
	failure  string
	inputEl  ui.Element
	listEl   *ui.ListElement[indexedPathMatch, string]
	cancel   context.CancelFunc

	openSig   *ui.Signal[bool]
	querySig  *ui.Signal[string]
	chosenSig *ui.Signal[int]
	revSig    *ui.Signal[uint64]
}

type indexedPathMatch struct {
	index int
	match search.PathMatch
}

func (q *quickOpen) initSignals() {
	if q.openSig == nil {
		q.openSig = ui.NewSignal(q.open)
	}
	if q.querySig == nil {
		q.querySig = ui.NewSignal(q.query)
	}
	if q.chosenSig == nil {
		q.chosenSig = ui.NewSignal(q.chosen)
	}
	if q.revSig == nil {
		q.revSig = ui.NewSignal[uint64](0)
	}
}

func (q *quickOpen) bump() {
	q.initSignals()
	q.revSig.Set(q.revSig.Peek() + 1)
}

func (q *quickOpen) setOpen(open bool) {
	q.initSignals()
	q.open = open
	q.openSig.Set(open)
	q.bump()
}

func (q *quickOpen) setChosen(index int) {
	q.initSignals()
	q.chosen = index
	q.chosenSig.Set(index)
}

func (q *quickOpen) reset() {
	if q.cancel != nil {
		q.cancel()
		q.cancel = nil
	}
	q.initSignals()
	q.lineOnly = false
	q.query = ""
	q.querySig.Set("")
	q.loaded = false
	q.listing = search.Listing{}
	q.matches = nil
	q.failure = ""
	q.listEl = nil
	q.setChosen(0)
	q.setOpen(false)
}

// showGoToLine opens the finder in line-jump mode for the active text file.
func (a *App) showGoToLine() {
	if a.activeTextDocument() == nil {
		a.tell(toast{title: locales.OpenFileForLine()})
		return
	}
	a.closeOutline()
	a.hideCommandPalette()
	a.hideQuickOpen()
	a.quick.lineOnly = true
	a.quick.setOpen(true)
	if a.quick.inputEl.Valid() {
		a.quick.inputEl.Focus()
	}
}

// showQuickOpen opens the finder and lists the workspace's files. The goroutine
// it starts ends with the listing, or when hideQuickOpen cancels it.
func (a *App) showQuickOpen() {
	if a.root == "" {
		return
	}
	a.closeOutline()
	a.hideCommandPalette()
	a.hideQuickOpen()
	ctx, cancel := context.WithCancel(context.Background())
	a.quick.cancel = cancel
	a.quick.setOpen(true)
	if a.quick.inputEl.Valid() {
		a.quick.inputEl.Focus()
	}
	root := a.root
	go func() {
		listing, err := search.ListFiles(ctx, root)
		a.post(func() {
			if ctx.Err() == nil {
				a.quickOpenListed(listing, err)
			}
		})
	}()
}

func (a *App) quickOpenListed(listing search.Listing, err error) {
	a.quick.loaded = true
	if err != nil {
		slog.Warn("list files", "root", a.root, "error", err)
		a.quick.failure = locales.ListFilesFailed()
		a.quick.bump()
		return
	}
	a.quick.listing = listing
	a.rankQuickOpen()
}

// hideQuickOpen closes the finder and lets go of its file list.
func (a *App) hideQuickOpen() {
	a.quick.reset()
}

func (a *App) rankQuickOpen() {
	q := &a.quick
	q.querySig.Set(q.query)
	if q.lineOnly {
		q.matches = nil
		q.setChosen(0)
		q.bump()
		return
	}
	target := search.ParseTarget(q.query)
	if strings.TrimSpace(target.Path) == "" {
		activePath := ""
		if d := a.activeDocument(); d != nil && !d.outsideWorkspace() && !d.untitled {
			activePath = d.path
		}
		q.matches = recentFirstMatches(q.listing.Paths, a.recentFiles, activePath, quickOpenLimit)
	} else {
		q.matches = search.RankPaths(q.listing.Paths, target.Path, quickOpenLimit)
	}
	q.setChosen(0)
	if q.listEl != nil {
		q.listEl.ScrollTo(0, s.Start)
	}
	q.bump()
}

// recentFirstMatches orders recently visited workspace files ahead of the
// sorted listing, placing other recent files before the active file so that
// opening Quick Open and pressing Enter jumps back to the previous file.
func recentFirstMatches(paths []string, recent []string, activePath string, limit int) []search.PathMatch {
	if limit <= 0 || len(paths) == 0 {
		return nil
	}
	matches := make([]search.PathMatch, 0, min(limit, len(paths)))
	seen := make(map[string]struct{}, min(limit, len(recent)+1))
	add := func(p string) {
		if p == "" || len(matches) >= limit {
			return
		}
		if _, dup := seen[p]; dup {
			return
		}
		if _, found := slices.BinarySearch(paths, p); !found {
			return
		}
		seen[p] = struct{}{}
		matches = append(matches, search.PathMatch{Path: p})
	}
	for _, p := range recent {
		if p != activePath {
			add(p)
		}
	}
	add(activePath)
	for _, p := range paths {
		if len(matches) >= limit {
			break
		}
		if _, dup := seen[p]; dup {
			continue
		}
		matches = append(matches, search.PathMatch{Path: p})
	}
	return matches
}

// parseLineNumber reads a 1-based line number, tolerating a leading colon.
func parseLineNumber(query string) (int, bool) {
	trimmed := strings.TrimPrefix(strings.TrimSpace(query), ":")
	if trimmed == "" {
		return 0, false
	}
	line, err := strconv.Atoi(trimmed)
	if err != nil || line < 1 {
		return 0, false
	}
	return line, true
}

func (a *App) moveQuickOpenChoice(step int) {
	count := len(a.quick.matches)
	if count == 0 {
		return
	}
	next := (a.quick.chosen + step + count) % count
	a.quick.setChosen(next)
	if a.quick.listEl != nil {
		a.quick.listEl.ScrollTo(next, s.Center)
	}
}

// acceptQuickOpen goes to what the query names: a line of the current file
// for line-jump mode or a query such as ":42", and otherwise the chosen file.
func (a *App) acceptQuickOpen() {
	if a.quick.lineOnly {
		d := a.activeTextDocument()
		if d == nil {
			a.hideQuickOpen()
			return
		}
		line, ok := parseLineNumber(a.quick.query)
		if !ok || line > d.editor.Buffer.LineCount() {
			return
		}
		a.hideQuickOpen()
		d.reveal(lineStart(line), lineStart(line))
		return
	}
	target := search.ParseTarget(a.quick.query)
	if target.Path == "" && target.Line > 0 {
		a.hideQuickOpen()
		if d := a.activeDocument(); d != nil {
			d.reveal(lineStart(target.Line), lineStart(target.Line))
		}
		return
	}
	if a.quick.chosen < len(a.quick.matches) {
		a.openQuickOpenMatch(a.quick.chosen)
	}
}

func (a *App) openQuickOpenMatchInSplit(index int, axis splitAxis) {
	if index < 0 || index >= len(a.quick.matches) {
		return
	}
	target := search.ParseTarget(a.quick.query)
	relPath := a.quick.matches[index].Path
	a.hideQuickOpen()
	a.openFileInSplit(relPath, axis)
	if target.Line > 0 {
		if d := a.activeDocument(); d != nil && d.path == relPath {
			d.reveal(lineStart(target.Line), lineStart(target.Line))
		}
	}
}

func (a *App) openQuickOpenMatch(index int) {
	target := search.ParseTarget(a.quick.query)
	relPath := a.quick.matches[index].Path
	a.hideQuickOpen()
	if target.Line > 0 {
		a.openAt(relPath, lineStart(target.Line), lineStart(target.Line))
		return
	}
	a.openFile(relPath)
	d := a.activeDocument()
	if d == nil || d.path != relPath {
		return
	}
	a.chooseTab(a.active)
	if !d.showsPreview() && d.editor != nil {
		d.focusEditor()
	}
}

// lineStart returns the start of a line counted from 1.
func lineStart(line int) editor.Pos {
	return editor.Pos{Line: line - 1}
}

func (a *App) quickOpenView() {
	ui.Watch(a.quick.openSig.Get, func(open bool, prev bool) {
		if !open && prev && a.quick.open {
			a.hideQuickOpen()
		}
	})
	a.finderPanel(a.quick.openSig, func() { a.quickOpenContent() })
}

func (a *App) quickOpenContent() {
	finderMoveShortcuts(a.moveQuickOpenChoice)
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() {
		if !a.quick.lineOnly {
			a.openQuickOpenMatchInSplit(a.quick.chosen, axisHorizontal)
		}
	})
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(13, 16), s.Gap(8), s.Align(s.Center)).Children(func() {
			input := ui.TextInputBase(a.quick.querySig).
				Placeholder(func() string {
					a.quick.revSig.Get()
					return a.quickOpenPlaceholder()
				}).
				OnChange(func() {
					a.quick.query = a.quick.querySig.Peek()
					a.rankQuickOpen()
				}).
				OnSubmit(func() {
					a.acceptQuickOpen()
				})
			input.Ref(&a.quick.inputEl)
			input.Label(locales.GoToFile()).AutoFocus().Style(s.Grow(1), s.FontSize(15))
			ui.Show(func() bool {
				a.quick.revSig.Get()
				return !a.quick.lineOnly && len(a.quick.matches) > 0
			}, func() {
				ui.Text(locales.QuickOpenSplitHint()).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.NoShrink(true),
				)
			})
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(func() s.Color { return a.currentPalette().border }))
		a.quickOpenResults()
	})
}

func (a *App) quickOpenResults() {
	q := &a.quick
	ui.DynamicOn(func() string {
		q.revSig.Get()
		return a.quickOpenMessage()
	}, func(message string) {
		if message != "" {
			a.finderNote(message, "")
			return
		}
		list := ui.List(func() []indexedPathMatch {
			q.revSig.Get()
			out := make([]indexedPathMatch, len(q.matches))
			for i, m := range q.matches {
				out[i] = indexedPathMatch{index: i, match: m}
			}
			return out
		}, func(it indexedPathMatch) string {
			return it.match.Path
		}, func(it indexedPathMatch, _ ui.ListRow) {
			a.quickOpenRow(it.index, it.match)
		}).Style(
			s.Width(s.Fill),
			s.Height(func() s.Length {
				q.revSig.Get()
				return s.Px(finderHeightFor(len(q.matches)))
			}),
			s.Padding(finderListInset),
		)
		q.listEl = list
	})
}

func (a *App) quickOpenPlaceholder() string {
	if a.quick.lineOnly {
		if d := a.activeTextDocument(); d != nil {
			return locales.GoToLinePlaceholder(d.editor.Buffer.LineCount())
		}
	}
	return locales.GoToFilePlaceholder()
}

// quickOpenMessage says why the finder shows no rows, and is empty when it
// has rows to show.
func (a *App) quickOpenMessage() string {
	q := &a.quick
	if q.lineOnly {
		d := a.activeTextDocument()
		if d == nil {
			return locales.OpenFileForLine()
		}
		count := d.editor.Buffer.LineCount()
		trimmed := strings.TrimSpace(q.query)
		if trimmed == "" || trimmed == ":" {
			return locales.GoToLinePlaceholder(count)
		}
		if line, ok := parseLineNumber(trimmed); ok && line <= count {
			return locales.PressEnterForLine(line)
		}
		return locales.GoToLineInvalid(count)
	}
	target := search.ParseTarget(q.query)
	switch {
	case q.failure != "":
		return q.failure
	case target.Path == "" && target.Line > 0 && a.activeTextDocument() != nil:
		return locales.PressEnterForLine(target.Line)
	case target.Path == "" && target.Line > 0:
		return locales.OpenFileForLine()
	case !q.loaded:
		return locales.ListingFiles()
	case len(q.matches) == 0:
		return locales.NoMatchingFiles()
	default:
		return ""
	}
}

// quickOpenRow builds a row of the finder.
func (a *App) quickOpenRow(index int, match search.PathMatch) {
	name := path.Base(match.Path)
	dir := path.Dir(match.Path)
	row := a.finderRow(a.quick.chosenSig.Get, index)
	row.OnClick(func() {
		a.openQuickOpenMatch(index)
	}).Children(func() {
		a.fileIconView(match.Path, iconFontSize)
		markedText(
			name,
			marksFrom(match.Positions, len(match.Path)-len(name)),
			func() s.Color { return a.currentPalette().text },
			func() s.Color { return a.currentPalette().accent },
		)
		if dir != "." {
			ui.Text(dir).Style(
				s.FontSize(smallFontSize),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
				s.Shrink(1),
			)
		}
	})
}

// marksFrom returns the positions at or after offset, relative to it.
func marksFrom(positions []int, offset int) []textMark {
	marks := make([]textMark, 0, len(positions))
	for _, position := range positions {
		if position >= offset {
			marks = append(marks, textMark{start: position - offset, end: position - offset + 1})
		}
	}
	return marks
}

// textMark is a run of bytes of a text to show in the mark color.
type textMark struct {
	start int
	end   int
}

// markedText shows text on one line with its marked runs colored and bold.
func markedText(text string, marks []textMark, colorFn func() s.Color, markColorFn func() s.Color) {
	joined := joinMarks(marks)
	ui.Spans(func() []ui.Span {
		return markedSpans(text, joined, colorFn(), markColorFn())
	}).Style(s.MaxLines(1), s.Shrink(1))
}

func markedSpans(text string, marks []textMark, color s.Color, markColor s.Color) []ui.Span {
	spans := make([]ui.Span, 0, 2*len(marks)+1)
	at := 0
	for _, mark := range marks {
		if mark.start > at {
			spans = append(spans, ui.Span{Text: text[at:mark.start], Style: s.TextColor(color)})
		}
		spans = append(spans, ui.Span{Text: text[mark.start:mark.end], Style: s.Of(s.TextColor(markColor), s.FontWeight(s.Weight(markedTextWeight)))})
		at = mark.end
	}
	if at < len(text) {
		spans = append(spans, ui.Span{Text: text[at:], Style: s.TextColor(color)})
	}
	return spans
}

// joinMarks merges marks that touch, which come in increasing order.
func joinMarks(marks []textMark) []textMark {
	joined := make([]textMark, 0, len(marks))
	for _, mark := range marks {
		if last := len(joined) - 1; last >= 0 && joined[last].end >= mark.start {
			joined[last].end = max(joined[last].end, mark.end)
			continue
		}
		joined = append(joined, mark)
	}
	return joined
}
