package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/lsp"
	"github.com/marukolibro/Perch/locales"
)

const (
	// projectSymbolDelay waits for typing to pause before asking the server.
	projectSymbolDelay   time.Duration = 150 * time.Millisecond
	projectSymbolTimeout time.Duration = time.Minute
	// maxProjectSymbols keeps the list to what a person reads.
	maxProjectSymbols int = 200
)

// projectSymbol is a symbol found anywhere in the project.
type projectSymbol struct {
	name      string
	container string
	kind      outlineKind
	location  lsp.Location
	// shown is where it is, relative to the project when it is inside.
	shown     string
	positions []int
}

// projectSymbolsState is the finder of symbols across the project, asked of
// the language server of the open file.
type projectSymbolsState struct {
	open    bool
	query   string
	loading bool
	// asked is the query the results answer.
	asked   string
	results []projectSymbol
	chosen  int
	notice  outlineNotice
	inputEl ui.Element
	listEl  *ui.ListElement[indexedProjectSymbol, int]
	cancel  context.CancelFunc
	request uint64
	server  lsp.Server
	// anchor is the absolute path of the file whose server answers.
	anchor string

	openSig   *ui.Signal[bool]
	querySig  *ui.Signal[string]
	chosenSig *ui.Signal[int]
	revSig    *ui.Signal[uint64]
}

type indexedProjectSymbol struct {
	index  int
	symbol projectSymbol
}

func (s *projectSymbolsState) initSignals() {
	if s.openSig == nil {
		s.openSig = ui.NewSignal(s.open)
	}
	if s.querySig == nil {
		s.querySig = ui.NewSignal(s.query)
	}
	if s.chosenSig == nil {
		s.chosenSig = ui.NewSignal(s.chosen)
	}
	if s.revSig == nil {
		s.revSig = ui.NewSignal[uint64](0)
	}
}

func (s *projectSymbolsState) bump() {
	s.initSignals()
	s.revSig.Set(s.revSig.Peek() + 1)
}

func (s *projectSymbolsState) setOpen(open bool) {
	s.initSignals()
	s.open = open
	s.openSig.Set(open)
	s.bump()
}

func (s *projectSymbolsState) setChosen(index int) {
	s.initSignals()
	s.chosen = index
	s.chosenSig.Set(index)
}

func (s *projectSymbolsState) reset() {
	s.request++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.initSignals()
	s.query = ""
	s.querySig.Set("")
	s.loading = false
	s.asked = ""
	s.results = nil
	s.notice = outlineNotice{}
	s.listEl = nil
	s.server = lsp.Server{}
	s.anchor = ""
	s.setChosen(0)
	s.setOpen(false)
}

// showProjectSymbols opens the finder for the language of the open file.
func (a *App) showProjectSymbols() {
	if a.projectSymbols.open {
		if a.projectSymbols.inputEl.Valid() {
			a.projectSymbols.inputEl.Focus()
		}
		return
	}
	a.hideQuickOpen()
	a.hideCommandPalette()
	a.closeOutline()
	a.closeReferences()
	a.closeProjectSymbols()
	s := &a.projectSymbols
	s.setOpen(true)
	if s.inputEl.Valid() {
		s.inputEl.Focus()
	}
	d := a.activeTextDocument()
	if d == nil || d.showsSVGPreview() {
		s.notice = outlineNotice{message: locales.ProjectSymbolsNeedFile()}
		s.bump()
		return
	}
	file := d.absolutePath(a.root)
	registry := a.languageRegistry()
	known, _, supported := registry.Match(file)
	switch {
	case !supported:
		s.notice = outlineNotice{message: locales.SymbolsUnsupported(d.name())}
		s.bump()
	case !registry.Enabled(known.ID):
		s.notice = outlineNotice{message: locales.SymbolsTurnedOff(known.Name), detail: locales.DefinitionTurnOnHint()}
		s.bump()
	default:
		s.server, s.anchor = known.Server, file
		s.bump()
	}
}

// closeProjectSymbols closes the finder and ends its request.
func (a *App) closeProjectSymbols() {
	a.projectSymbols.reset()
}

// projectQueryChanged asks for the symbols of the new query once typing pauses.
func (a *App) projectQueryChanged() {
	s := &a.projectSymbols
	s.querySig.Set(s.query)
	s.request++
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	query := strings.TrimSpace(s.query)
	if query == "" || s.anchor == "" {
		s.loading, s.results, s.asked = false, nil, ""
		s.setChosen(0)
		s.bump()
		return
	}
	s.loading = true
	s.bump()
	request := s.request
	a.after(projectSymbolDelay, func() {
		if a.projectSymbols.open && a.projectSymbols.request == request {
			a.requestProjectSymbols(query, request)
		}
	})
}

// requestProjectSymbols asks the server off the main thread. The goroutine
// ends with the answer, or when a newer query or closing cancels it.
func (a *App) requestProjectSymbols(query string, request uint64) {
	s := &a.projectSymbols
	pool := a.languagePool()
	ctx, cancel := context.WithTimeout(context.Background(), projectSymbolTimeout)
	s.cancel = cancel
	server, anchor := s.server, s.anchor
	go func() {
		defer cancel()
		symbols, err := pool.WorkspaceSymbols(ctx, server, anchor, query)
		a.post(func() {
			if a.projectSymbols.open && a.projectSymbols.request == request {
				a.projectSymbolsAnswered(query, symbols, err)
			}
		})
	}()
}

func (a *App) projectSymbolsAnswered(query string, symbols []lsp.ProjectSymbol, err error) {
	s := &a.projectSymbols
	s.loading = false
	s.cancel = nil
	a.closeIdleServersLater()
	switch {
	case errors.Is(err, context.Canceled):
		return
	case errors.Is(err, lsp.ErrServerMissing):
		detail := ""
		if strings.TrimSpace(s.server.Install) != "" {
			detail = locales.ServerInstall(s.server.Install)
		}
		s.notice = outlineNotice{message: locales.ServerMissing(s.server.Name), detail: detail}
		s.bump()
	case errors.Is(err, lsp.ErrUnsupported):
		s.notice = outlineNotice{message: locales.ProjectSymbolsServerUnsupported(s.server.Name)}
		s.bump()
	case err != nil:
		slog.Warn("project symbols", "server", s.server.Name, "root", a.root, "error", err)
		s.notice = outlineNotice{message: locales.SymbolsFailed()}
		s.bump()
	default:
		s.results, s.asked = a.projectSymbolsOf(query, symbols), query
		s.setChosen(0)
		if s.listEl != nil {
			s.listEl.ScrollTo(0, style.Start)
		}
		s.bump()
	}
}

func (a *App) projectSymbolsOf(query string, symbols []lsp.ProjectSymbol) []projectSymbol {
	out := make([]projectSymbol, 0, min(len(symbols), maxProjectSymbols))
	for _, symbol := range symbols[:min(len(symbols), maxProjectSymbols)] {
		name, container := outlineSymbolText(symbol.Name, symbol.Container)
		shown := symbol.Path
		if relPath, inside := insideProject(a.root, symbol.Path); inside {
			shown = relPath
		}
		out = append(out, projectSymbol{
			name: name, container: container, kind: outlineKindOf(symbol.Kind),
			location: lsp.Location{Path: symbol.Path, Range: symbol.Range},
			shown:    fmt.Sprintf("%s:%d", shown, symbol.Range.Start.Line+1), positions: subsequenceOf(query, name),
		})
	}
	return out
}

// subsequenceOf returns where the letters of query fall in name, ignoring case,
// or nothing when they do not all appear in order.
func subsequenceOf(query string, name string) []int {
	wanted := []rune(strings.ToLower(query))
	positions := make([]int, 0, len(wanted))
	next := 0
	for index, char := range name {
		if next < len(wanted) && unicode.ToLower(char) == wanted[next] {
			positions = append(positions, index)
			next++
		}
	}
	if next < len(wanted) {
		return nil
	}
	return positions
}

func (a *App) moveProjectSymbolChoice(step int) {
	s := &a.projectSymbols
	if len(s.results) == 0 {
		return
	}
	next := max(0, min(s.chosen+step, len(s.results)-1))
	s.setChosen(next)
	if s.listEl != nil {
		s.listEl.ScrollTo(next, style.Center)
	}
}

// acceptProjectSymbol goes to the chosen symbol, which Go Back returns from.
func (a *App) acceptProjectSymbol() {
	s := &a.projectSymbols
	if s.loading || s.chosen < 0 || s.chosen >= len(s.results) {
		return
	}
	target := s.results[s.chosen].location
	a.closeProjectSymbols()
	if origin, known := a.currentPlace(); known {
		a.showDefinition(origin, target)
		return
	}
	a.openLocation(target)
}

func (a *App) projectSymbolsView() {
	ui.Watch(a.projectSymbols.openSig.Get, func(open bool, prev bool) {
		if !open && prev && a.projectSymbols.open {
			a.closeProjectSymbols()
		}
	})
	a.finderPanel(a.projectSymbols.openSig, func() { a.projectSymbolsContent() })
}

func (a *App) projectSymbolsContent() {
	s := &a.projectSymbols
	finderMoveShortcuts(a.moveProjectSymbolChoice)
	ui.Column().Style(style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(13, 16)).Children(func() {
			input := ui.TextInputBase(s.querySig).
				Placeholder(locales.ProjectSymbolsPlaceholder()).
				OnChange(func() {
					s.query = s.querySig.Peek()
					a.projectQueryChanged()
				}).
				OnSubmit(func() {
					a.acceptProjectSymbol()
				})
			input.Ref(&s.inputEl)
			input.Label(locales.MenuGoToProjectSymbol()).AutoFocus().Style(style.Grow(1), style.FontSize(15))
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(func() style.Color { return a.currentPalette().border }))
		a.projectSymbolResults()
	})
}

// projectSymbolsMessage says why the finder shows no rows, and is empty when
// it has rows to show.
func (a *App) projectSymbolsMessage() outlineNotice {
	s := &a.projectSymbols
	switch {
	case s.notice.message != "":
		return s.notice
	case strings.TrimSpace(s.query) == "":
		return outlineNotice{message: locales.ProjectSymbolsHint()}
	case s.loading && len(s.results) == 0:
		return outlineNotice{message: locales.ReadingSymbols()}
	case len(s.results) == 0 && s.asked != "":
		return outlineNotice{message: locales.NoMatchingSymbols()}
	case len(s.results) == 0:
		return outlineNotice{message: locales.ReadingSymbols()}
	default:
		return outlineNotice{}
	}
}

func (a *App) projectSymbolResults() {
	s := &a.projectSymbols
	ui.DynamicOn(func() outlineNotice {
		s.revSig.Get()
		return a.projectSymbolsMessage()
	}, func(message outlineNotice) {
		if message.message != "" {
			a.finderNote(message.message, message.detail)
			return
		}
		list := ui.List(func() []indexedProjectSymbol {
			s.revSig.Get()
			out := make([]indexedProjectSymbol, len(s.results))
			for i, sym := range s.results {
				out[i] = indexedProjectSymbol{index: i, symbol: sym}
			}
			return out
		}, func(it indexedProjectSymbol) int {
			return it.index
		}, func(it indexedProjectSymbol, _ ui.ListRow) {
			a.projectSymbolRow(it.index, it.symbol)
		}).Style(
			style.Width(style.Fill),
			style.Height(func() style.Length {
				s.revSig.Get()
				return style.Px(finderHeightFor(len(s.results)))
			}),
			style.Padding(finderListInset),
		)
		s.listEl = list
	})
}

// projectSymbolRow builds one row.
func (a *App) projectSymbolRow(index int, symbol projectSymbol) {
	row := a.finderRow(a.projectSymbols.chosenSig.Get, index)
	row.OnClick(func() {
		a.projectSymbols.setChosen(index)
		a.acceptProjectSymbol()
	}).Children(func() {
		ui.Box().Style(style.Width(5), style.Height(5), style.Radius(3), style.NoShrink(true), style.Background(func() style.Color {
			return outlineKindColor(symbol.kind, a.currentPalette())
		}))
		markedText(
			symbol.name,
			marksFrom(symbol.positions, 0),
			func() style.Color { return a.currentPalette().text },
			func() style.Color { return a.currentPalette().accent },
		)
		if symbol.container != "" {
			ui.Text(symbol.container).Style(
				style.FontSize(smallFontSize-1),
				style.TextColor(func() style.Color { return a.currentPalette().muted }),
				style.MaxLines(1),
				style.Shrink(1),
			)
		}
		ui.Spacer()
		ui.Text(filepath.ToSlash(symbol.shown)).Style(
			style.FontSize(smallFontSize-1),
			style.TextColor(func() style.Color { return a.currentPalette().muted }),
			style.MaxLines(1),
			style.Shrink(2),
		)
	})
}
