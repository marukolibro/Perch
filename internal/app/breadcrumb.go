package app

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/lsp"
)

// breadcrumbDelay waits for typing to pause before asking for symbols again.
const breadcrumbDelay time.Duration = 300 * time.Millisecond

// breadcrumbState keeps the active document's last symbols until they refresh.
type breadcrumbState struct {
	document    *document
	path        string
	version     uint64
	disabled    []string
	cancelTimer func()
	waiting     bool
	starts      uint64
	request     uint64
	cancel      context.CancelFunc
	symbols     []outlineSymbol
	caret       int
	chain       []int
	revSig      *ui.Signal[uint64]
}

func (b *breadcrumbState) initSignals() {
	if b.revSig == nil {
		b.revSig = ui.NewSignal(uint64(0))
	}
	b.caret = -1
}

// clearBreadcrumb drops the cache and invalidates replies.
func (a *App) clearBreadcrumb() {
	b := &a.breadcrumb
	if b.cancelTimer != nil {
		b.cancelTimer()
	}
	if b.cancel != nil {
		b.cancel()
	}
	rev := b.revSig
	if rev == nil {
		rev = ui.NewSignal(uint64(0))
	}
	a.breadcrumb = breadcrumbState{request: b.request + 1, caret: -1, revSig: rev}
	bumpSignal(rev)
}

// breadcrumbMatches checks the document, path, and enabled languages.
func (a *App) breadcrumbMatches(d *document) bool {
	b := &a.breadcrumb
	return b.document == d && b.path == d.path &&
		slices.Equal(b.disabled, a.settings.DisabledLanguages)
}

// syncBreadcrumb waits for edits to settle, and asks again once a server has
// started.
func (a *App) syncBreadcrumb(d *document) {
	b := &a.breadcrumb
	if d == nil || d.editor == nil {
		if b.document != nil {
			a.clearBreadcrumb()
		}
		return
	}
	version := d.editor.Buffer.Version()
	same := a.breadcrumbMatches(d)
	if !same {
		a.clearBreadcrumb()
		b.document, b.path, b.disabled = d, d.path, slices.Clone(a.settings.DisabledLanguages)
	}
	if !same || b.version != version {
		if b.cancel != nil {
			b.cancel()
			b.cancel = nil
		}
		if b.cancelTimer != nil {
			b.cancelTimer()
			b.cancelTimer = nil
		}
		if b.caret >= 0 {
			b.caret = d.editor.Cursor()
		}
		b.version, b.waiting = version, false
		if !d.showsSVGPreview() {
			reqDoc := d
			reqVer := version
			reqID := b.request
			b.cancelTimer = ui.Current().After(breadcrumbDelay, func() {
				b.cancelTimer = nil
				if reqID != b.request || a.activeDocument() != reqDoc || !a.breadcrumbMatches(reqDoc) ||
					reqDoc.editor == nil || reqDoc.editor.Buffer.Version() != reqVer {
					return
				}
				pool := a.definition.pool
				var starts uint64
				if pool != nil {
					starts = pool.StartCount()
				}
				b.starts, b.waiting = starts, false
				a.refreshBreadcrumb(reqDoc, pool)
			})
		}
		return
	}
	if d.showsSVGPreview() || !b.waiting {
		return
	}
	pool := a.definition.pool
	var starts uint64
	if pool != nil {
		starts = pool.StartCount()
	}
	if starts != b.starts {
		b.starts, b.waiting = starts, false
		a.refreshBreadcrumb(d, pool)
	}
}

// refreshBreadcrumb parses local headings or asks an already running server.
func (a *App) refreshBreadcrumb(d *document, pool *lsp.Pool) {
	b := &a.breadcrumb
	if d.isMarkdown() {
		b.symbols = markdownOutlineSymbols(d)
		b.caret = -1
		bumpSignal(b.revSig)
		return
	}
	registry, err := a.readLanguageRegistry()
	if err != nil {
		slog.Debug("read breadcrumb language configuration", "file", a.languageFile, "error", err)
	}
	file := d.absolutePath(a.root)
	known, language, supported := registry.Match(file)
	if !supported || !registry.Enabled(known.ID) {
		return
	}
	if pool == nil || b.starts == 0 {
		b.waiting = true
		return
	}
	request := b.request
	buffer := d.editor.Buffer.Snapshot()
	ctx, cancel := context.WithTimeout(context.Background(), documentSymbolsTimeout)
	b.cancel = cancel
	go func() {
		defer cancel()
		symbols, running, err := pool.DocumentSymbolsIfRunning(ctx, known.Server, symbolDocument(file, language, buffer))
		a.post(func() {
			if running && a.definition.pool == pool {
				a.closeIdleServersLater()
			}
			if request != b.request || a.activeDocument() != d || !a.breadcrumbMatches(d) ||
				buffer.Version() != d.editor.Buffer.Version() {
				return
			}
			b.cancel = nil
			b.waiting = !running
			if err != nil {
				if !errors.Is(err, context.Canceled) && !errors.Is(err, lsp.ErrUnsupported) {
					slog.Debug("read breadcrumb symbols", "server", known.Server.Name, "path", d.path, "error", err)
				}
				return
			}
			if !running {
				return
			}
			b.symbols = outlineSymbolsOf(symbols)
			slices.SortStableFunc(b.symbols, func(a, b outlineSymbol) int {
				if start := compareSymbolPositions(a.extent.Start, b.extent.Start); start != 0 {
					return start
				}
				return compareSymbolPositions(b.extent.End, a.extent.End)
			})
			b.caret = -1
			bumpSignal(b.revSig)
		})
	}()
}

// symbolChain finds the ranges containing the caret, from outermost to innermost.
// It compares a valid caret to the ranges without indexing the buffer with them.
func (b *breadcrumbState) symbolChain() []int {
	if len(b.symbols) == 0 || b.document == nil || b.document.editor == nil {
		return nil
	}
	ed := b.document.editor
	caret := ed.Cursor()
	if caret == b.caret {
		return b.chain
	}
	b.caret = caret
	pos := ed.CursorPos()
	at := lsp.Position{Line: pos.Line, Character: lsp.UTF16Column(ed.Buffer.Line(pos.Line), pos.Col)}
	b.chain = b.chain[:0]
	for i := range b.symbols {
		extent := &b.symbols[i].extent
		if compareSymbolPositions(extent.Start, at) > 0 {
			break
		}
		if compareSymbolPositions(at, extent.End) < 0 {
			b.chain = append(b.chain, i)
		}
	}
	return b.chain
}

type breadcrumbCrumb struct {
	index int
	name  string
	kind  outlineKind
	start lsp.Position
}

// symbolCrumbsView uses only the space left by the file path. Navigation clamps
// each selection start to the current buffer, even while the symbols are stale.
func (a *App) symbolCrumbsView(d *document) {
	chainMemo := ui.NewMemoFunc(func() []breadcrumbCrumb {
		a.breadcrumb.revSig.Get()
		if d.editor != nil {
			d.editor.Cursor()
			d.editor.Version()
		}
		if d.showsSVGPreview() || a.breadcrumb.document != d {
			return nil
		}
		chain := a.breadcrumb.symbolChain()
		if len(chain) == 0 {
			return nil
		}
		crumbs := make([]breadcrumbCrumb, 0, len(chain))
		for _, index := range chain {
			if index < 0 || index >= len(a.breadcrumb.symbols) {
				continue
			}
			symbol := a.breadcrumb.symbols[index]
			crumbs = append(crumbs, breadcrumbCrumb{
				index: index,
				name:  symbol.name,
				kind:  symbol.kind,
				start: symbol.span.Start,
			})
		}
		return crumbs
	}, func(x, y []breadcrumbCrumb) bool {
		return slices.Equal(x, y)
	})
	ui.Show(func() bool { return len(chainMemo.Get()) > 0 }, func() {
		ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Overflow(s.ClipX), s.Align(s.Center)).Children(func() {
			ui.For(chainMemo, func(crumb breadcrumbCrumb) breadcrumbCrumb { return crumb }, func(crumb breadcrumbCrumb) {
				button := ui.ButtonBase().Style(
					s.Shrink(1),
					s.MinWidth(0),
					s.Overflow(s.ClipX),
					s.Justify(s.Start),
					s.Gap(4),
					s.Radius(radiusSmall),
					hoverBg(func() s.Color { return a.currentPalette().hover }),
					focusedBg(func() s.Color { return a.currentPalette().hover }),
				).Role(ui.RoleButton).Label(crumb.name).Tooltip(crumb.name).OnClick(func() {
					position := editorPos(d, crumb.start)
					d.reveal(position, position)
				})
				button.Children(func() {
					ui.Text("›").Style(s.MarginStart(5), s.NoShrink(true), s.FontSize(smallFontSize), s.TextColor(func() s.Color { return a.currentPalette().muted }))
					ui.Box().Style(s.Width(5), s.Height(5), s.NoShrink(true), s.Radius(3), s.Background(func() s.Color { return outlineKindColor(crumb.kind, a.currentPalette()) }))
					ui.Text(crumb.name).Style(s.FontSize(smallFontSize), s.TextColor(func() s.Color { return a.currentPalette().muted }), s.MinWidth(0), s.MaxLines(1))
				})
			})
		})
	})
}
