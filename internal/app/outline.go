package app

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"

	"github.com/marukolibro/Perch/internal/lsp"
	"github.com/marukolibro/Perch/internal/search"
	"github.com/marukolibro/Perch/locales"
)

const documentSymbolsTimeout time.Duration = time.Minute

// outlineKind is the kind of a symbol as the outline groups it.
type outlineKind uint8

const (
	outlineOther outlineKind = iota
	outlineFunction
	outlineMethod
	outlineType
	outlineField
	outlineConstant
	outlineVariable
	outlineHeading
)

// outlineSymbol is one symbol of a document. Its extent covers the whole
// symbol, while its selection span locates its name for navigation.
type outlineSymbol struct {
	name      string
	container string
	kind      outlineKind
	level     int
	span      lsp.Range
	extent    lsp.Range
}

// outlineMatch is a symbol that matches the query, with the byte offsets of
// the matched characters in its name.
type outlineMatch struct {
	symbol    int
	positions []int
}

// outlineOrigin is what the editor showed before the finder opened. Previewing
// a symbol only scrolls, so the caret and the selections stay where they were.
type outlineOrigin struct {
	document *document
	scroll   float64
	view     int
}

// outlineNotice says why the finder cannot list symbols, with a hint when it
// has one.
type outlineNotice struct {
	message string
	detail  string
}

// outlineState is the state of the symbol finder. It holds the symbols only
// while it shows, so that a closed finder costs no memory.
type outlineState struct {
	open    bool
	query   string
	loading bool
	symbols []outlineSymbol
	matches []outlineMatch
	chosen  int
	notice  outlineNotice
	inputEl ui.Element
	listEl  *ui.ListElement[indexedOutlineMatch, int]
	cancel  context.CancelFunc
	origin  outlineOrigin
	// previewed reports that the editor moved to show a symbol.
	previewed bool

	// previewPending is the line to scroll to once the editor lays out, as
	// after showing a Markdown preview's source.
	previewPending bool
	previewLine    int

	openSig   *ui.Signal[bool]
	querySig  *ui.Signal[string]
	chosenSig *ui.Signal[int]
	revSig    *ui.Signal[uint64]
}

type indexedOutlineMatch struct {
	index int
	match outlineMatch
}

func (q *outlineState) initSignals() {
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

func (q *outlineState) bump() {
	q.initSignals()
	q.revSig.Set(q.revSig.Peek() + 1)
}

func (q *outlineState) setOpen(open bool) {
	q.initSignals()
	q.open = open
	q.openSig.Set(open)
	q.bump()
}

func (q *outlineState) setChosen(index int) {
	q.initSignals()
	q.chosen = index
	q.chosenSig.Set(index)
}

func (q *outlineState) reset() {
	if q.cancel != nil {
		q.cancel()
		q.cancel = nil
	}
	q.initSignals()
	q.query = ""
	q.querySig.Set("")
	q.loading = false
	q.symbols = nil
	q.matches = nil
	q.notice = outlineNotice{}
	q.listEl = nil
	q.origin = outlineOrigin{}
	q.previewed = false
	q.previewPending = false
	q.previewLine = 0
	q.setChosen(0)
	q.setOpen(false)
}

// showOutline opens the symbol finder for the active document. It starts a
// language server only now, when the file needs one, and shares it with go to
// definition. The request goroutine belongs to its context: closing the finder,
// opening another folder, or closing the window cancels it.
func (a *App) showOutline() {
	if a.outline.open {
		if a.outline.inputEl.Valid() {
			a.outline.inputEl.Focus()
		}
		return
	}
	a.hideQuickOpen()
	a.hideCommandPalette()
	a.closeOutline()
	a.outlineRequest++
	request := a.outlineRequest

	d := a.activeDocument()
	origin := outlineOrigin{}
	if d != nil && d.editor != nil {
		origin = outlineOrigin{document: d, scroll: d.editor.ScrollY(), view: d.markdownView}
	}
	a.outline.origin = origin
	a.outline.setOpen(true)
	if a.outline.inputEl.Valid() {
		a.outline.inputEl.Focus()
	}

	switch {
	case d == nil:
		a.outline.notice = outlineNotice{message: locales.OpenFileForSymbols()}
		a.outline.bump()
	case d.editor == nil, d.showsSVGPreview():
		a.outline.notice = outlineNotice{message: locales.SymbolsForImage()}
		a.outline.bump()
	case d.isMarkdown():
		a.outline.symbols = markdownOutlineSymbols(d)
		sortOutlineSymbols(a.outline.symbols)
		a.rankOutline()
	default:
		file := d.absolutePath(a.root)
		registry := a.languageRegistry()
		known, language, supported := registry.Match(file)
		if !supported {
			a.outline.notice = outlineNotice{message: locales.SymbolsUnsupported(d.name())}
			a.outline.bump()
			return
		}
		if !registry.Enabled(known.ID) {
			a.outline.notice = outlineNotice{message: locales.SymbolsTurnedOff(known.Name), detail: locales.DefinitionTurnOnHint()}
			a.outline.bump()
			return
		}
		a.outline.loading = true
		a.outline.bump()
		a.outline.cancel = a.requestDocumentSymbols(d, known.Server, language, func(symbols []lsp.Symbol, err error) {
			if request == a.outlineRequest && a.outline.open {
				a.outlineAnswered(known.Server, symbols, err)
			}
		})
	}
}

// requestDocumentSymbols asks the file's language server for its symbols off
// the main thread. The goroutine ends with the answer, or when its context is
// canceled.
func (a *App) requestDocumentSymbols(d *document, server lsp.Server, language string, answered func([]lsp.Symbol, error)) context.CancelFunc {
	file := d.absolutePath(a.root)
	buffer := d.editor.Buffer.Snapshot()
	pool := a.languagePool()
	ctx, cancel := context.WithTimeout(context.Background(), documentSymbolsTimeout)
	go func() {
		defer cancel()
		symbols, err := pool.DocumentSymbols(ctx, server, symbolDocument(file, language, buffer))
		a.post(func() {
			if a.definition.pool == pool && !errors.Is(err, lsp.ErrServerMissing) {
				a.closeIdleServersLater()
			}
			a.definition.bump()
			answered(symbols, err)
		})
	}()
	return cancel
}

// symbolDocument gives the server the exact buffer version, including edits.
func symbolDocument(file string, language string, buffer editor.Snapshot) lsp.Document {
	return lsp.Document{Path: file, Language: language, Version: buffer.Version(), Text: buffer.String()}
}

func (a *App) outlineAnswered(server lsp.Server, symbols []lsp.Symbol, err error) {
	a.outline.loading = false
	switch {
	case errors.Is(err, context.Canceled):
		return
	case errors.Is(err, lsp.ErrServerMissing):
		detail := ""
		if strings.TrimSpace(server.Install) != "" {
			detail = locales.ServerInstall(server.Install)
		}
		a.outline.notice = outlineNotice{message: locales.ServerMissing(server.Name), detail: detail}
		a.outline.bump()
	case errors.Is(err, lsp.ErrUnsupported):
		a.outline.notice = outlineNotice{message: locales.SymbolsServerUnsupported(server.Name)}
		a.outline.bump()
	case err != nil:
		slog.Warn("document symbols", "server", server.Name, "root", a.root, "error", err)
		a.outline.notice = outlineNotice{message: locales.SymbolsFailed()}
		a.outline.bump()
	default:
		a.outline.symbols = outlineSymbolsOf(symbols)
		sortOutlineSymbols(a.outline.symbols)
		a.rankOutline()
	}
}

// outlineSymbolsOf prepares the language server's symbols for display.
func outlineSymbolsOf(symbols []lsp.Symbol) []outlineSymbol {
	out := make([]outlineSymbol, 0, len(symbols))
	for _, symbol := range symbols {
		name, container := outlineSymbolText(symbol.Name, symbol.Container)
		if name == "" {
			continue
		}
		out = append(out, outlineSymbol{
			name: name, container: container,
			kind: outlineKindOf(symbol.Kind), span: symbol.SelectionRange, extent: symbol.Range,
		})
	}
	return out
}

// outlineSymbolText splits the method names some servers send, such as Go's
// "(Store).Save", into the name and its container.
func outlineSymbolText(name string, container string) (string, string) {
	name = strings.TrimSpace(name)
	container = strings.TrimSpace(container)
	if !strings.HasPrefix(name, "(") {
		return name, container
	}
	end := strings.Index(name, ").")
	if end <= 1 {
		return name, container
	}
	receiver := strings.TrimPrefix(name[1:end], "*")
	method := strings.TrimSpace(name[end+2:])
	if receiver == "" || method == "" {
		return name, container
	}
	if container == "" {
		container = receiver
	}
	return method, container
}

func outlineKindOf(kind lsp.SymbolKind) outlineKind {
	switch kind {
	case lsp.SymbolFunction:
		return outlineFunction
	case lsp.SymbolMethod, lsp.SymbolConstructor:
		return outlineMethod
	case lsp.SymbolClass, lsp.SymbolEnum, lsp.SymbolInterface, lsp.SymbolStruct, lsp.SymbolTypeParameter:
		return outlineType
	case lsp.SymbolProperty, lsp.SymbolField, lsp.SymbolEnumMember, lsp.SymbolEvent:
		return outlineField
	case lsp.SymbolConstant:
		return outlineConstant
	case lsp.SymbolVariable:
		return outlineVariable
	default:
		return outlineOther
	}
}

// sortOutlineSymbols orders symbols by their selection start.
func sortOutlineSymbols(symbols []outlineSymbol) {
	slices.SortStableFunc(symbols, func(a, b outlineSymbol) int {
		return compareSymbolPositions(a.span.Start, b.span.Start)
	})
}

// compareSymbolPositions orders positions by line and UTF-16 column.
func compareSymbolPositions(a lsp.Position, b lsp.Position) int {
	if line := cmp.Compare(a.Line, b.Line); line != 0 {
		return line
	}
	return cmp.Compare(a.Character, b.Character)
}

// markdownOutlineSymbols reads the headings of the buffer without a language
// server, nesting each level under the heading before it. A section ends at
// the next peer or ancestor heading, or at the end of the buffer.
func markdownOutlineSymbols(d *document) []outlineSymbol {
	buffer := d.editor.Buffer
	full := buffer.String()
	skipped := splitFrontMatter(full).size
	source := full[skipped:]
	doc := parser.Parse(source)
	endOfDocument := lsp.Position{Line: buffer.LineCount()}
	// level tracks a heading until its section ends.
	type level struct {
		value int
		index int
	}
	var stack []level
	symbols := make([]outlineSymbol, 0)
	for index := range doc.Len() {
		block := doc.Block(index)
		if block.Kind != parser.Heading {
			continue
		}
		name := markdownHeadingText(doc, index)
		if name == "" {
			name = markdownHeadingFallback(source, block.Start, block.End)
		}
		if name == "" {
			continue
		}
		start := lsp.Position{Line: buffer.Pos(block.Start + skipped).Line}
		for len(stack) > 0 && stack[len(stack)-1].value >= block.Level {
			symbols[stack[len(stack)-1].index].extent.End = start
			stack = stack[:len(stack)-1]
		}
		container := ""
		if len(stack) > 0 {
			container = symbols[stack[len(stack)-1].index].name
		}
		symbols = append(symbols, outlineSymbol{
			name: name, container: container, kind: outlineHeading, level: block.Level,
			span:   lsp.Range{Start: start, End: start},
			extent: lsp.Range{Start: start, End: endOfDocument},
		})
		stack = append(stack, level{value: block.Level, index: len(symbols) - 1})
	}
	return symbols
}

// markdownHeadingText joins the visible text of a heading, without its
// Markdown marks.
func markdownHeadingText(doc *parser.Document, block int) string {
	var text strings.Builder
	for _, inline := range doc.Inlines(block) {
		switch inline.Kind {
		case parser.Text, parser.Code, parser.Math:
			text.WriteString(inline.Text)
		case parser.SoftBreak, parser.LineBreak:
			text.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(text.String()), " ")
}

// markdownHeadingFallback reads a heading whose inline text is empty, as a
// heading of nothing but marks.
func markdownHeadingFallback(source string, start int, end int) string {
	if start < 0 || end > len(source) || start >= end {
		return ""
	}
	line, _, _ := strings.Cut(source[start:end], "\n")
	line = strings.TrimSpace(line)
	line = strings.TrimSpace(strings.TrimLeft(line, "#"))
	line = strings.TrimSpace(strings.TrimRight(line, "#"))
	return strings.Join(strings.Fields(line), " ")
}

// closeOutline cancels the request and drops the symbols.
func (a *App) closeOutline() {
	a.outlineRequest++
	a.outline.reset()
}

// dismissOutline closes the finder and returns the editor to what it showed.
func (a *App) dismissOutline() {
	origin := a.outline.origin
	previewed := a.outline.previewed
	a.closeOutline()
	d := origin.document
	if !previewed || d == nil || d.editor == nil || slices.Index(a.documents, d) == noDocument {
		return
	}
	d.setMarkdownView(origin.view)
	d.editor.SetScrollY(origin.scroll)
}

// outlineDocument returns the document the finder was opened for, while it is
// still open in a tab.
func (a *App) outlineDocument() (*document, bool) {
	d := a.outline.origin.document
	if d == nil || d.editor == nil || slices.Index(a.documents, d) == noDocument {
		return nil, false
	}
	return d, true
}

// rankOutline orders the symbols by the query: file order while it is empty,
// and the ranking of search.RankPaths once it names something.
func (a *App) rankOutline() {
	q := &a.outline
	q.previewPending = false
	q.matches = nil
	query := strings.TrimSpace(q.query)
	if query == "" {
		q.matches = make([]outlineMatch, 0, len(q.symbols))
		for index := range q.symbols {
			q.matches = append(q.matches, outlineMatch{symbol: index})
		}
	} else {
		byName := make(map[string][]int, len(q.symbols))
		names := make([]string, 0, len(q.symbols))
		for index, symbol := range q.symbols {
			if _, seen := byName[symbol.name]; !seen {
				names = append(names, symbol.name)
			}
			byName[symbol.name] = append(byName[symbol.name], index)
		}
		for _, match := range search.RankPaths(names, query, len(names)) {
			for _, index := range byName[match.Path] {
				q.matches = append(q.matches, outlineMatch{symbol: index, positions: match.Positions})
			}
		}
	}
	q.querySig.Set(q.query)
	q.setChosen(0)
	if q.listEl != nil {
		q.listEl.ScrollTo(0, s.Start)
	}
	q.bump()
}

func (a *App) moveOutlineChoice(step int) {
	q := &a.outline
	count := len(q.matches)
	if count == 0 {
		return
	}
	next := (q.chosen + step + count) % count
	q.setChosen(next)
	if q.listEl != nil {
		q.listEl.ScrollTo(next, s.Center)
	}
	a.previewOutlineChoice()
}

// previewOutlineChoice shows the chosen symbol in the editor by scrolling to
// it, without taking the keyboard from the finder.
func (a *App) previewOutlineChoice() {
	q := &a.outline
	if q.chosen < 0 || q.chosen >= len(q.matches) {
		return
	}
	d, ok := a.outlineDocument()
	if !ok {
		return
	}
	symbol := q.symbols[q.matches[q.chosen].symbol]
	position := editorPos(d, symbol.span.Start)
	if d.isMarkdown() && d.showsPreview() {
		d.setMarkdownView(markdownSource)
	}
	q.previewLine = position.Line
	q.previewPending = true
	q.previewed = true
	q.bump()
}

// applyOutlinePreview scrolls to the chosen symbol once its editor has laid
// out, which a Markdown preview does only in the next frame.
func (a *App) applyOutlinePreview() {
	q := &a.outline
	if !q.previewPending {
		return
	}
	d, ok := a.outlineDocument()
	if !ok {
		q.previewPending = false
		return
	}
	if d.editor.ViewportHeight() <= 0 {
		a.after(0, func() {
			if a.outline.open {
				a.applyOutlinePreview()
			}
		})
		return
	}
	line := max(0, min(q.previewLine, d.editor.Buffer.LineCount()-1))
	d.editor.ScrollTo(line)
	q.previewPending = false
}

// acceptOutline goes to the chosen symbol and moves the keyboard to the
// editor.
func (a *App) acceptOutline() {
	q := &a.outline
	if q.chosen < 0 || q.chosen >= len(q.matches) {
		return
	}
	d, ok := a.outlineDocument()
	if !ok {
		return
	}
	symbol := q.symbols[q.matches[q.chosen].symbol]
	position := editorPos(d, symbol.span.Start)
	a.closeOutline()
	d.reveal(position, position)
}

func (a *App) outlineView() {
	ui.Watch(a.outline.openSig.Get, func(open bool, prev bool) {
		if !open && prev && a.outline.open {
			a.dismissOutline()
		}
	})
	ui.Effect(func() {
		a.outline.revSig.Get()
		if a.outline.openSig.Get() {
			a.applyOutlinePreview()
		}
	})
	a.finderPanel(a.outline.openSig, func() { a.outlineContent() })
}

func (a *App) outlineContent() {
	finderMoveShortcuts(a.moveOutlineChoice)
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(13, 16)).Children(func() {
			input := ui.TextInputBase(a.outline.querySig).
				Placeholder(locales.GoToSymbolPlaceholder()).
				OnChange(func() {
					a.outline.query = a.outline.querySig.Peek()
					a.rankOutline()
				}).
				OnSubmit(func() {
					a.acceptOutline()
				})
			input.Ref(&a.outline.inputEl)
			input.Label(locales.GoToSymbol()).AutoFocus().Style(s.Grow(1), s.FontSize(15))
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(func() s.Color { return a.currentPalette().border }))
		a.outlineResults()
	})
}

// outlineMessage says why the finder shows no rows, and is empty when it has
// rows to show.
func (a *App) outlineMessage() outlineNotice {
	q := &a.outline
	switch {
	case q.notice.message != "":
		return q.notice
	case q.loading:
		return outlineNotice{message: locales.ReadingSymbols()}
	case len(q.symbols) == 0:
		return outlineNotice{message: locales.NoSymbols()}
	case len(q.matches) == 0:
		return outlineNotice{message: locales.NoMatchingSymbols()}
	default:
		return outlineNotice{}
	}
}

func (a *App) outlineResults() {
	q := &a.outline
	ui.DynamicOn(func() outlineNotice {
		q.revSig.Get()
		return a.outlineMessage()
	}, func(message outlineNotice) {
		if message.message != "" {
			a.finderNote(message.message, message.detail)
			return
		}
		list := ui.List(func() []indexedOutlineMatch {
			q.revSig.Get()
			out := make([]indexedOutlineMatch, len(q.matches))
			for i, m := range q.matches {
				out[i] = indexedOutlineMatch{index: i, match: m}
			}
			return out
		}, func(it indexedOutlineMatch) int {
			return it.match.symbol
		}, func(it indexedOutlineMatch, _ ui.ListRow) {
			a.outlineRow(it.index, it.match)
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

// outlineRow builds one symbol row.
func (a *App) outlineRow(index int, match outlineMatch) {
	symbol := a.outline.symbols[match.symbol]
	row := a.finderRow(a.outline.chosenSig.Get, index)
	row.OnClick(func() {
		a.outline.setChosen(index)
		a.acceptOutline()
	}).Children(func() {
		markedText(
			symbol.name,
			marksFrom(match.positions, 0),
			func() s.Color { return a.currentPalette().text },
			func() s.Color { return a.currentPalette().accent },
		)
		if symbol.container != "" {
			ui.Text(symbol.container).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
				s.Shrink(1),
			)
		}
		ui.Spacer()
		ui.Row().Style(s.Gap(4), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(func() s.Color {
				return outlineKindColor(symbol.kind, a.currentPalette())
			}))
			ui.Text(outlineKindLabel(symbol.kind)).Style(
				s.FontSize(smallFontSize-2),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
		})
	})
}

func outlineKindLabel(kind outlineKind) string {
	switch kind {
	case outlineFunction:
		return locales.SymbolFunction()
	case outlineMethod:
		return locales.SymbolMethod()
	case outlineType:
		return locales.SymbolType()
	case outlineField:
		return locales.SymbolField()
	case outlineConstant:
		return locales.SymbolConstant()
	case outlineVariable:
		return locales.SymbolVariable()
	case outlineHeading:
		return locales.SymbolHeading()
	default:
		return locales.SymbolOther()
	}
}

func outlineKindColor(kind outlineKind, colors palette) s.Color {
	switch kind {
	case outlineFunction, outlineMethod:
		return colors.function
	case outlineType, outlineHeading:
		return colors.typeName
	case outlineField:
		return colors.markup
	case outlineConstant:
		return colors.number
	case outlineVariable:
		return colors.str
	default:
		return colors.muted
	}
}
