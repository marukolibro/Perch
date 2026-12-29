package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/internal/search"
	"github.com/marukolibro/Perch/internal/session"
	"github.com/marukolibro/Perch/locales"
)

const (
	searchDelay         time.Duration = 150 * time.Millisecond
	searchFlushInterval time.Duration = 60 * time.Millisecond

	searchFieldHeight float32 = 32
	searchOptionSize  float32 = 22
	maxRecentSearches int     = 8
)

// Indexes of the sidebar's switch.
const (
	sidebarFiles   int = 0
	sidebarSearch  int = 1
	sidebarChanges int = 2
)

// resultRow is a row of the search results: a file, or a match in one.
type resultRow struct {
	path   string
	isFile bool
	count  int
	hit    search.Hit
}

// findInFiles is the state of the search across the workspace.
type findInFiles struct {
	query         string
	caseSensitive bool
	regexp        bool
	include       string
	exclude       string
	showFilters   bool
	recent        []session.RecentSearch
	rows          []resultRow
	summary       search.Summary
	running       bool
	finished      bool
	failure       string
	chosen        int
	inputEl       ui.Element
	includeEl     ui.Element
	excludeEl     ui.Element
	listEl        *ui.ListElement[indexedResultRow, int]
	cancel        context.CancelFunc

	querySig       *ui.Signal[string]
	caseSig        *ui.Signal[bool]
	regexpSig      *ui.Signal[bool]
	includeSig     *ui.Signal[string]
	excludeSig     *ui.Signal[string]
	showFiltersSig *ui.Signal[bool]
	chosenSig      *ui.Signal[int]
	revSig         *ui.Signal[uint64]
}

func (f *findInFiles) initSignals() {
	if f.querySig == nil {
		f.querySig = ui.NewSignal(f.query)
	}
	if f.caseSig == nil {
		f.caseSig = ui.NewSignal(f.caseSensitive)
	}
	if f.regexpSig == nil {
		f.regexpSig = ui.NewSignal(f.regexp)
	}
	if f.includeSig == nil {
		f.includeSig = ui.NewSignal(f.include)
	}
	if f.excludeSig == nil {
		f.excludeSig = ui.NewSignal(f.exclude)
	}
	if f.showFiltersSig == nil {
		f.showFiltersSig = ui.NewSignal(f.showFilters)
	}
	if f.chosenSig == nil {
		f.chosenSig = ui.NewSignal(f.chosen)
	}
	if f.revSig == nil {
		f.revSig = ui.NewSignal[uint64](0)
	}
}

func (f *findInFiles) bump() {
	f.initSignals()
	f.revSig.Set(f.revSig.Peek() + 1)
}

func (f *findInFiles) syncSignals() {
	f.initSignals()
	f.querySig.Set(f.query)
	f.caseSig.Set(f.caseSensitive)
	f.regexpSig.Set(f.regexp)
	f.includeSig.Set(f.include)
	f.excludeSig.Set(f.exclude)
	f.showFiltersSig.Set(f.showFilters)
	f.chosenSig.Set(f.chosen)
}

func (f *findInFiles) setChosen(index int) {
	f.initSignals()
	f.chosen = index
	f.chosenSig.Set(index)
}

func (f *findInFiles) reset() {
	if f.cancel != nil {
		f.cancel()
		f.cancel = nil
	}
	f.initSignals()
	f.query = ""
	f.caseSensitive = false
	f.regexp = false
	f.include = ""
	f.exclude = ""
	f.showFilters = false
	f.recent = nil
	f.rows = nil
	f.summary = search.Summary{}
	f.running = false
	f.finished = false
	f.failure = ""
	f.chosen = noRow
	f.syncSignals()
	f.bump()
}

// showFindInFiles turns the sidebar to the search, starting from the text
// selected in the current file.
func (a *App) showFindInFiles() {
	if a.root == "" {
		return
	}
	a.switchSidebarTab(sidebarSearch)
	if a.find.inputEl.Valid() {
		a.find.inputEl.Focus()
	}
	d := a.activeDocument()
	if d == nil || d.editor == nil {
		return
	}
	selected := d.editor.SelectedText()
	if selected != "" && !strings.Contains(selected, "\n") && selected != a.find.query {
		a.find.query = selected
		a.startSearch()
	}
}

// stopSearch ends the running search, if any.
func (a *App) stopSearch() {
	if a.find.cancel != nil {
		a.find.cancel()
		a.find.cancel = nil
	}
	a.find.running = false
	a.find.bump()
}

// startSearch replaces the results with a search for the current query.
func (a *App) startSearch() {
	a.stopSearch()
	a.find.rows = nil
	a.find.summary = search.Summary{}
	a.find.finished = false
	a.find.failure = ""
	a.find.setChosen(noRow)
	a.find.syncSignals()
	if strings.TrimSpace(a.find.query) == "" {
		a.find.bump()
		return
	}
	query := search.Query{Text: a.find.query, CaseSensitive: a.find.caseSensitive, Regexp: a.find.regexp}
	pattern, err := query.Compile()
	if err != nil {
		a.find.failure = locales.InvalidRegexp()
		a.find.bump()
		return
	}
	filter, err := search.PathFilter{Include: a.find.include, Exclude: a.find.exclude}.Compile()
	if err != nil {
		a.find.failure = locales.InvalidPathFilter()
		a.find.bump()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.find.cancel = cancel
	a.find.running = true
	a.find.bump()
	go a.runSearch(ctx, a.root, pattern, filter)
}

// runSearch waits for typing to pause and streams the results to the window.
// The goroutine belongs to ctx: the next search and opening another folder
// cancel it.
func (a *App) runSearch(ctx context.Context, root string, pattern *search.Pattern, filter *search.CompiledFilter) {
	select {
	case <-time.After(searchDelay):
	case <-ctx.Done():
		return
	}
	listing, err := search.ListFiles(ctx, root)
	if err != nil {
		a.finishSearch(ctx, search.Summary{}, err)
		return
	}
	paths := search.FilterPaths(listing.Paths, filter)
	var pending []resultRow
	flushed := time.Now()
	summary, err := search.Text(ctx, root, paths, pattern, func(hits search.FileHits) {
		pending = append(pending, rowsOf(hits)...)
		if time.Since(flushed) >= searchFlushInterval {
			a.addSearchRows(ctx, pending)
			pending = nil
			flushed = time.Now()
		}
	})
	a.addSearchRows(ctx, pending)
	a.finishSearch(ctx, summary, err)
}

// rememberSearch puts the query whose result was opened first among the
// recent searches, with its options, keeping one of each query. Opening a
// result is what tells a finished query from one typed on the way to it.
func (a *App) rememberSearch(query search.Query, filter search.PathFilter) {
	recent := a.find.recent
	if i := slices.IndexFunc(recent, func(previous session.RecentSearch) bool { return previous.Query == query.Text }); i >= 0 {
		recent = slices.Delete(recent, i, i+1)
	}
	recent = recent[:min(len(recent), maxRecentSearches-1)]
	a.find.recent = slices.Insert(recent, 0, session.RecentSearch{
		Query:         query.Text,
		CaseSensitive: query.CaseSensitive,
		Regexp:        query.Regexp,
		Include:       strings.TrimSpace(filter.Include),
		Exclude:       strings.TrimSpace(filter.Exclude),
	})
	a.find.bump()
}

func rowsOf(hits search.FileHits) []resultRow {
	rows := make([]resultRow, 0, len(hits.Hits)+1)
	rows = append(rows, resultRow{path: hits.Path, isFile: true, count: len(hits.Hits)})
	for _, hit := range hits.Hits {
		rows = append(rows, resultRow{path: hits.Path, hit: hit})
	}
	return rows
}

func (a *App) addSearchRows(ctx context.Context, rows []resultRow) {
	if len(rows) == 0 {
		return
	}
	a.post(func() {
		if ctx.Err() != nil {
			return
		}
		a.find.rows = append(a.find.rows, rows...)
		if a.find.chosen == noRow {
			a.find.setChosen(nextMatchRow(a.find.rows, noRow, 1))
		}
		a.find.bump()
	})
}

func (a *App) finishSearch(ctx context.Context, summary search.Summary, err error) {
	a.post(func() {
		if ctx.Err() != nil {
			return
		}
		a.find.running = false
		a.find.finished = true
		a.find.summary = summary
		if err != nil && !errors.Is(err, context.Canceled) {
			slog.Warn("search files", "root", a.root, "error", err)
			a.find.failure = locales.SearchFailed()
		}
		a.find.bump()
	})
}

// nextMatchRow returns the nearest match row after from in the direction of
// step, or from when there is none.
func nextMatchRow(rows []resultRow, from int, step int) int {
	for row := from + step; row >= 0 && row < len(rows); row += step {
		if !rows[row].isFile {
			return row
		}
	}
	return from
}

func (a *App) moveSearchChoice(step int) {
	next := nextMatchRow(a.find.rows, a.find.chosen, step)
	a.find.setChosen(next)
	if next != noRow && a.find.listEl != nil {
		a.find.listEl.ScrollTo(next, s.Center)
	}
}

// openSearchRow shows a result: a match at its place, and a file as it opens.
func (a *App) openSearchRow(index int) {
	if index < 0 || index >= len(a.find.rows) {
		return
	}
	row := a.find.rows[index]
	a.rememberSearch(
		search.Query{Text: a.find.query, CaseSensitive: a.find.caseSensitive, Regexp: a.find.regexp},
		search.PathFilter{Include: a.find.include, Exclude: a.find.exclude},
	)
	if row.isFile {
		a.openFile(row.path)
		a.chooseTab(a.active)
		return
	}
	a.find.setChosen(index)
	start := editor.Pos{Line: row.hit.Line, Col: row.hit.Column}
	end := editor.Pos{Line: row.hit.Line, Col: row.hit.EndColumn}
	a.openAt(row.path, start, end)
}

func (a *App) findInFilesView() {
	ui.Column().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Gap(6), s.Padding(4, 10, 8, 10)).Children(func() {
			a.searchFieldView()
			ui.Show(a.find.showFiltersSig, func() {
				a.searchFilterFieldsView()
			})
			ui.Show(func() bool {
				a.find.revSig.Get()
				return searchStatus(&a.find) != ""
			}, func() {
				ui.Text(func() string {
					a.find.revSig.Get()
					return searchStatus(&a.find)
				}).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.MaxLines(1),
					s.Padding(0, 2),
				)
			})
		})
		emptyQuery := func() bool {
			return strings.TrimSpace(a.find.querySig.Get()) == ""
		}
		ui.Show(emptyQuery, func() {
			a.searchEmptyView()
		})
		ui.Show(func() bool { return !emptyQuery() }, func() {
			ui.Box().Style(
				s.Width(s.Fill),
				s.Height(1),
				s.NoShrink(true),
				s.Background(func() s.Color { return a.currentPalette().chromeBorder }),
			)
			a.searchResultsView()
		})
	})
}

// searchEmptyView gives the search scope and a way to repeat a past query.
func (a *App) searchEmptyView() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(12), s.Padding(6, 12, 8, 12)).Children(func() {
		ui.Text(locales.SearchEmptyHint()).Style(
			s.FontSize(smallFontSize),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
		)
		ui.Show(func() bool {
			a.find.revSig.Get()
			return len(a.find.recent) > 0
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				ui.Text(locales.RecentSearches()).Style(
					s.FontSize(smallFontSize),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
				)
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4), s.Align(s.Start)).Children(func() {
					ui.For(func() []session.RecentSearch {
						a.find.revSig.Get()
						return a.find.recent
					}, func(recent session.RecentSearch) string {
						return recent.Query
					}, func(recent session.RecentSearch) {
						a.recentSearchChip(recent)
					})
				})
			})
		})
	})
}

// recentSearchChip builds one recent query chip.
func (a *App) recentSearchChip(recent session.RecentSearch) {
	ui.ButtonBase().Role(ui.RoleButton).Label(recent.Query).Tooltip(recent.Query).
		Style(
			s.MinWidth(0),
			s.Shrink(1),
			s.Padding(4, 9),
			s.Radius(radiusPill),
			s.Background(func() s.Color { return a.currentPalette().glassHover }),
			hoverBg(func() s.Color { return a.currentPalette().glassSelected }),
			focusVisibleBorder(func() s.Color { return a.currentPalette().accent }),
		).
		OnClick(func() {
			a.find.query = recent.Query
			a.find.caseSensitive = recent.CaseSensitive
			a.find.regexp = recent.Regexp
			a.find.include = recent.Include
			a.find.exclude = recent.Exclude
			if recent.Include != "" || recent.Exclude != "" {
				a.find.showFilters = true
			}
			a.find.syncSignals()
			if a.find.inputEl.Valid() {
				a.find.inputEl.Focus()
			}
			a.startSearch()
		}).
		Children(func() {
			ui.Text(recent.Query).Style(s.FontSize(smallFontSize), s.MaxLines(1), s.MinWidth(0))
		})
}

// searchFieldView is the translucent glass search box on the sidebar, with its options inside at the end.
func (a *App) searchFieldView() {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(searchFieldHeight),
		s.NoShrink(true),
		s.Gap(6),
		s.PaddingStart(9),
		s.PaddingEnd(5),
		s.Align(s.Center),
		s.Radius(radiusControl),
		s.Dynamic(func() s.Attr { return a.glassWellAttr(false) }),
		focusWithinBorder(func() s.Color { return a.currentPalette().accent }),
	).Children(func() {
		chromeIconBound(symSearch, 13, func() s.Color { return a.vibrancyInk(false) })
		field := ui.TextInputBase(a.find.querySig).
			Placeholder(locales.SearchInFiles()).
			OnChange(func() {
				a.find.query = a.find.querySig.Peek()
				a.startSearch()
			}).
			OnSubmit(func() {
				a.openSearchRow(a.find.chosen)
			})
		field.Ref(&a.find.inputEl)
		field.Label(locales.SearchInFiles()).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).
			OnShortcut(0, ui.KeyDown, func() { a.moveSearchChoice(1) }).
			OnShortcut(0, ui.KeyUp, func() { a.moveSearchChoice(-1) })
		ui.Show(func() bool { return a.find.querySig.Get() != "" }, func() {
			a.searchClearButton()
		})
		a.searchOption(a.find.caseSig, &a.find.caseSensitive, "Aa", locales.MatchCase())
		a.searchOption(a.find.regexpSig, &a.find.regexp, ".*", locales.RegularExpression())
		a.searchFilterToggle()
	})
}

func (a *App) searchFilterToggle() {
	activeFn := func() bool {
		return a.find.showFiltersSig.Get() || !search.PathFilter{
			Include: a.find.includeSig.Get(),
			Exclude: a.find.excludeSig.Get(),
		}.Empty()
	}
	ui.ButtonBase().Role(ui.RoleButton).Label(locales.FilterFiles()).Tooltip(locales.FilterFiles()).
		Style(
			s.Width(searchOptionSize),
			s.Height(searchOptionSize),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(radiusSmall),
			s.NoShrink(true),
			s.Background(func() s.Color {
				if activeFn() {
					return a.currentPalette().accent.Alpha(0.16)
				}
				return s.Transparent
			}),
			hoverBg(func() s.Color {
				if activeFn() {
					return a.currentPalette().accent.Alpha(0.16)
				}
				return a.currentPalette().glassHover
			}),
		).
		OnClick(func() {
			next := !a.find.showFiltersSig.Peek()
			a.find.showFilters = next
			a.find.showFiltersSig.Set(next)
		}).
		Children(func() {
			chromeIconBound(symFilter, 12, func() s.Color {
				if activeFn() {
					return a.activeAccent()
				}
				return a.currentPalette().muted
			})
		})
}

func (a *App) searchFilterFieldsView() {
	a.searchFilterInput(a.find.includeSig, &a.find.include, &a.find.includeEl, locales.IncludeFilesPlaceholder())
	a.searchFilterInput(a.find.excludeSig, &a.find.exclude, &a.find.excludeEl, locales.ExcludeFilesPlaceholder())
}

func (a *App) searchFilterInput(sig *ui.Signal[string], target *string, el *ui.Element, placeholder string) {
	ui.Row().Style(
		s.Width(s.Fill),
		s.Height(searchFieldHeight-4),
		s.NoShrink(true),
		s.Padding(0, 8),
		s.Align(s.Center),
		s.Radius(radiusControl),
		s.Dynamic(func() s.Attr { return a.glassWellAttr(false) }),
		focusWithinBorder(func() s.Color { return a.currentPalette().accent }),
	).Children(func() {
		field := ui.TextInputBase(sig).
			Placeholder(placeholder).
			OnChange(func() {
				*target = sig.Peek()
				a.startSearch()
			}).
			OnSubmit(func() {
				a.openSearchRow(a.find.chosen)
			})
		field.Ref(el)
		field.Label(placeholder).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(smallFontSize))
	})
}

func (a *App) searchClearButton() {
	ui.ButtonBase().Role(ui.RoleButton).Label(locales.ClearSearch()).Tooltip(locales.ClearSearch()).
		Style(
			s.Width(searchOptionSize),
			s.Height(searchOptionSize),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(radiusSmall),
			s.NoShrink(true),
			hoverBg(func() s.Color { return a.currentPalette().glassHover }),
		).
		OnClick(func() {
			a.find.query = ""
			a.find.querySig.Set("")
			a.startSearch()
		}).
		Children(func() {
			chromeIconBound(symClose, 11, func() s.Color { return a.currentPalette().muted })
		})
}

// searchOption is a small switch inside the search box.
func (a *App) searchOption(sig *ui.Signal[bool], target *bool, text string, label string) {
	ui.ToggleBase(sig).Label(label).Tooltip(label).
		Style(
			s.Width(searchOptionSize),
			s.Height(searchOptionSize),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(radiusSmall),
			s.NoShrink(true),
			s.Background(func() s.Color {
				if sig.Get() {
					return a.currentPalette().accent.Alpha(0.16)
				}
				return s.Transparent
			}),
			hoverBg(func() s.Color {
				if sig.Get() {
					return a.currentPalette().accent.Alpha(0.16)
				}
				return a.currentPalette().glassHover
			}),
		).
		OnChange(func() {
			*target = sig.Peek()
			a.startSearch()
		}).
		Children(func() {
			ui.Text(text).Style(
				s.FontSize(smallFontSize-1),
				s.FontWeight(600),
				s.TextColor(func() s.Color {
					if sig.Get() {
						return a.activeAccent()
					}
					return a.currentPalette().muted
				}),
			)
		})
}

// searchStatus says how the search stands.
func searchStatus(find *findInFiles) string {
	switch {
	case find.failure != "":
		return find.failure
	case find.running:
		return locales.Searching()
	case !find.finished:
		return ""
	case find.summary.Hits == 0:
		return locales.NoResults()
	case find.summary.Truncated:
		return locales.FirstResults(find.summary.Hits)
	default:
		return locales.ResultsInFiles(find.summary.Hits, find.summary.Files)
	}
}

type indexedResultRow struct {
	index int
	row   resultRow
}

func (a *App) searchResultsView() {
	a.find.listEl = ui.List(func() []indexedResultRow {
		a.find.revSig.Get()
		out := make([]indexedResultRow, len(a.find.rows))
		for i, r := range a.find.rows {
			out[i] = indexedResultRow{index: i, row: r}
		}
		return out
	}, func(it indexedResultRow) int {
		return it.index
	}, func(it indexedResultRow, _ ui.ListRow) {
		if it.row.isFile {
			a.searchFileRow(it.index, it.row)
			return
		}
		a.searchHitRow(it.index, it.row)
	}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(4, 6))
}

func (a *App) searchFileRow(index int, result resultRow) {
	name := path.Base(result.path)
	dir := path.Dir(result.path)
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Padding(5, 6, 3, 6), s.Align(s.Center)).
		OnClick(func() { a.openSearchRow(index) }).
		Children(func() {
			a.fileIconView(result.path, smallFontSize)
			ui.Text(name).Style(s.FontSize(smallFontSize), s.FontWeight(600), s.MaxLines(1), s.NoShrink(true))
			if dir != "." {
				ui.Text(dir).Style(
					s.FontSize(smallFontSize-1),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.MaxLines(1),
					s.Shrink(1),
				)
			}
			ui.Spacer()
			ui.Text(fmt.Sprint(result.count)).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
		})
}

func (a *App) searchHitRow(index int, result resultRow) {
	hit := result.hit
	ui.Row().Style(
		s.Width(s.Fill),
		s.Gap(8),
		s.Padding(3, 6, 3, 12),
		s.Radius(radiusControl),
		s.Align(s.Center),
		s.Background(func() s.Color {
			if index == a.find.chosenSig.Get() {
				return a.currentPalette().glassSelected
			}
			return s.Transparent
		}),
		hoverBg(func() s.Color {
			if index == a.find.chosenSig.Get() {
				return a.currentPalette().glassSelected
			}
			return a.currentPalette().glassHover
		}),
	).
		OnClick(func() { a.openSearchRow(index) }).
		Children(func() {
			ui.Text(fmt.Sprint(hit.Line+1)).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.NoShrink(true),
			)
			marks := []textMark{{start: hit.PreviewStart, end: hit.PreviewEnd}}
			markedText(
				hit.Preview,
				marks,
				func() s.Color { return a.currentPalette().text },
				func() s.Color { return a.currentPalette().accent },
			)
		})
}
