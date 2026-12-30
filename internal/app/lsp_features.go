package app

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/internal/lsp"
	"github.com/marukolibro/Perch/locales"
)

const (
	diagSyncDelay       time.Duration = 350 * time.Millisecond
	completionTimeout   time.Duration = 8 * time.Second
	explicitCompTimeout time.Duration = 30 * time.Second
	startServerTimeout  time.Duration = 45 * time.Second
)

// lspStatusCache caches the language registry between render frames so the
// status bar never touches disk on every frame.
type lspStatusCache struct {
	registry lsp.Registry
	loaded   bool
	file     string
	disabled []string
}

func (a *App) cachedLanguageRegistry() lsp.Registry {
	c := &a.lspCache
	if c.loaded && c.file == a.languageFile && slices.Equal(c.disabled, a.settings.DisabledLanguages) {
		return c.registry
	}
	registry, _ := a.readLanguageRegistry()
	return registry
}

// applyDiagnostics updates wavy underlines and status bar counts for any open
// document matching absPath.
func (a *App) applyDiagnostics(absPath string, diags []lsp.Diagnostic) {
	for _, d := range a.documents {
		if d.editor == nil || !sameFilePath(d.absolutePath(a.root), absPath) {
			continue
		}
		converted, errCount, warnCount := convertDiagnostics(d, diags)
		d.setDiagCounts(errCount, warnCount)
		d.editor.SetDiagnostics(d.editor.Buffer.Version(), converted)
		for _, leaf := range a.panes.leaves() {
			for _, tab := range leaf.tabs {
				if tab.doc == d && tab.view != nil && tab.view != d.editor {
					tab.view.SetDiagnostics(tab.view.Buffer.Version(), converted)
				}
			}
		}
	}
}

func convertDiagnostics(d *document, diags []lsp.Diagnostic) ([]editor.Diagnostic, int, int) {
	buffer := d.editor.Buffer
	out := make([]editor.Diagnostic, 0, len(diags))
	errCount, warnCount := 0, 0
	for _, diag := range diags {
		start := buffer.Offset(editorPos(d, diag.Range.Start))
		end := buffer.Offset(editorPos(d, diag.Range.End))
		if end < start {
			end = start
		}
		sev := editor.SeverityError
		switch diag.Severity {
		case lsp.DiagnosticWarning:
			sev = editor.SeverityWarning
			warnCount++
		case lsp.DiagnosticInformation:
			sev = editor.SeverityInfo
		case lsp.DiagnosticHint:
			sev = editor.SeverityHint
		default:
			errCount++
		}
		out = append(out, editor.Diagnostic{
			Start:    start,
			End:      end,
			Severity: sev,
			Message:  diag.Message,
			Source:   diag.Source,
		})
	}
	return out, errCount, warnCount
}

func sameFilePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if ca == cb {
		return true
	}
	if filepath.Base(ca) != filepath.Base(cb) {
		return false
	}
	ra, errA := filepath.EvalSymlinks(ca)
	rb, errB := filepath.EvalSymlinks(cb)
	return errA == nil && errB == nil && ra == rb
}

// syncDiagnostics pushes edited text to an already-running language server
// after a brief debounce so diagnostics stay live without starting servers
// eagerly or costing work while idle.
func (a *App) syncDiagnostics(d *document) {
	if d == nil || d.editor == nil || d.isMarkdown() || d.showsSVGPreview() {
		return
	}
	pool := a.definition.pool
	if pool == nil {
		return
	}
	starts := pool.StartCount()
	if starts == 0 {
		return
	}
	version := d.editor.Buffer.Version()
	if version == d.diagSyncVersion && starts == d.diagSyncStarts {
		return
	}
	d.diagSyncVersion = version
	d.diagSyncStarts = starts
	if d.diagSyncCancel != nil {
		d.diagSyncCancel()
	}
	reqDoc := d
	reqVer := version
	d.diagSyncCancel = ui.Current().After(diagSyncDelay, func() {
		reqDoc.diagSyncCancel = nil
		if reqDoc.editor == nil || reqDoc.editor.Buffer.Version() != reqVer {
			return
		}
		a.pushDocumentToRunningServer(reqDoc)
	})
}

func (a *App) pushDocumentToRunningServer(d *document) {
	pool := a.definition.pool
	if pool == nil || d.editor == nil {
		return
	}
	file := d.absolutePath(a.root)
	registry := a.cachedLanguageRegistry()
	known, language, supported := registry.Match(file)
	if !supported || !registry.Enabled(known.ID) {
		return
	}
	snapshot := d.editor.Buffer.Snapshot()
	// Goroutine pushes one didOpen/didChange snapshot and exits.
	go func() {
		doc := lsp.Document{
			Path:     file,
			Language: language,
			Version:  snapshot.Version(),
			Text:     snapshot.String(),
		}
		running, err := pool.SyncIfRunning(known.Server, doc)
		if err != nil && !errors.Is(err, lsp.ErrServerStopped) {
			slog.Debug("sync lsp document", "server", known.Server.Name, "path", d.path, "error", err)
		}
		if running {
			a.post(func() {
				if a.definition.pool == pool {
					a.closeIdleServersLater()
				}
			})
		}
	}()
}

// notifyDocumentClosed tells any running server that a tab closed so it can
// release per-file state and memory.
func (a *App) notifyDocumentClosed(d *document) {
	if d == nil || d.editor == nil || a.definition.pool == nil || a.definition.pool.StartCount() == 0 {
		return
	}
	file := d.absolutePath(a.root)
	registry := a.cachedLanguageRegistry()
	known, _, supported := registry.Match(file)
	if !supported {
		return
	}
	pool := a.definition.pool
	go pool.DidCloseIfRunning(known.Server, file)
}

// attachCompletions binds LSP completion requests to state. Typing queries
// only an already-running server; explicit Ctrl+Space starts the server on demand.
func (a *App) attachCompletions(d *document, state *editor.State) {
	if state == nil {
		return
	}
	state.OnCompletion = func(req editor.CompletionRequest) {
		a.answerCompletions(d, state, req)
	}
}

func (a *App) answerCompletions(d *document, state *editor.State, req editor.CompletionRequest) {
	if state == nil || d.showsPreview() || d.showsSVGPreview() {
		return
	}
	if !req.Explicit && (a.definition.pool == nil || a.definition.pool.StartCount() == 0) {
		return
	}
	file := d.absolutePath(a.root)
	var registry lsp.Registry
	if req.Explicit {
		registry = a.languageRegistry()
	} else {
		registry = a.cachedLanguageRegistry()
	}
	known, language, supported := registry.Match(file)
	if !supported || !registry.Enabled(known.ID) {
		return
	}
	buffer := state.Buffer
	if req.Version != buffer.Version() {
		return
	}
	at := buffer.Pos(req.Offset)
	line := buffer.Line(at.Line)
	pos := lsp.Position{Line: at.Line, Character: lsp.UTF16Column(line, at.Col)}
	snapshot := buffer.Snapshot()

	s := &a.definition
	if s.compCancel != nil {
		s.compCancel()
	}
	timeout := completionTimeout
	if req.Explicit {
		timeout = explicitCompTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	s.compRequest++
	reqID := s.compRequest
	s.compCancel = cancel

	pool := a.languagePool()
	startedOnDemand := false
	if req.Explicit && !pool.IsRunning(known.Server, file) {
		s.starting = known.ID
		startedOnDemand = true
	}

	// Goroutine ends when the server answers or a newer completion / stopDefinitions cancels ctx.
	go func() {
		defer cancel()
		doc := lsp.Document{
			Path:     file,
			Language: language,
			Version:  snapshot.Version(),
			Text:     snapshot.String(),
		}
		var (
			items   []lsp.CompletionItem
			running bool
			err     error
		)
		if req.Explicit {
			items, err = pool.Completion(ctx, known.Server, doc, pos)
			running = true
		} else {
			items, running, err = pool.CompletionIfRunning(ctx, known.Server, doc, pos)
		}
		if !running && !startedOnDemand {
			return
		}
		a.post(func() {
			if startedOnDemand && a.definition.starting == known.ID {
				a.definition.starting = ""
			}
			if a.definition.pool == pool {
				a.closeIdleServersLater()
			}
			if reqID != a.definition.compRequest {
				return
			}
			a.completionsAnswered(d, state, req, known.Server, items, err)
		})
	}()
}

func (a *App) completionsAnswered(d *document, state *editor.State, req editor.CompletionRequest, server lsp.Server, items []lsp.CompletionItem, err error) {
	a.definition.compCancel = nil
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded), errors.Is(err, lsp.ErrUnsupported):
		return
	case errors.Is(err, lsp.ErrServerMissing):
		if req.Explicit {
			a.tell(toast{title: locales.ServerMissing(server.Name), detail: locales.ServerInstall(server.Install)})
		}
		return
	case err != nil:
		slog.Debug("lsp completion", "server", server.Name, "path", d.path, "error", err)
		return
	}
	if len(items) == 0 || state == nil || !slices.Contains(a.documents, d) || state.Buffer.Version() != req.Version {
		return
	}
	converted := convertCompletions(items)
	state.ShowCompletions(req.Offset-len(req.Prefix), converted)
}

func convertCompletions(items []lsp.CompletionItem) []editor.Completion {
	out := make([]editor.Completion, 0, len(items))
	for _, it := range items {
		comp := editor.Completion{
			Label:         it.Label,
			Detail:        it.Detail,
			Kind:          editorCompletionKind(it.Kind),
			Documentation: it.Documentation,
			FilterText:    it.FilterText,
		}
		raw := it.InsertText
		if raw == "" {
			raw = it.Label
		}
		if it.IsSnippet {
			if snip, err := editor.ParseSnippet(raw); err == nil {
				comp.Snippet = snip
			} else {
				comp.Insert = raw
			}
		} else if it.InsertText != "" {
			comp.Insert = it.InsertText
		}
		out = append(out, comp)
	}
	return out
}

func editorCompletionKind(kind lsp.CompletionKind) editor.CompletionKind {
	switch kind {
	case lsp.CompletionKeyword:
		return editor.CompletionKeyword
	case lsp.CompletionFunction, lsp.CompletionConstructor:
		return editor.CompletionFunction
	case lsp.CompletionMethod:
		return editor.CompletionMethod
	case lsp.CompletionVariable:
		return editor.CompletionVariable
	case lsp.CompletionField, lsp.CompletionProperty:
		return editor.CompletionField
	case lsp.CompletionClass, lsp.CompletionInterface, lsp.CompletionStruct, lsp.CompletionEnum, lsp.CompletionTypeParameter:
		return editor.CompletionType
	case lsp.CompletionModule:
		return editor.CompletionModule
	case lsp.CompletionConstant:
		return editor.CompletionConstant
	case lsp.CompletionSnippet:
		return editor.CompletionSnippet
	default:
		return editor.CompletionText
	}
}

// startLSPForDocument explicitly starts the document's language server when the
// user clicks the idle LSP status bar pill.
func (a *App) startLSPForDocument(d *document) {
	if d == nil || d.editor == nil {
		return
	}
	file := d.absolutePath(a.root)
	registry := a.languageRegistry()
	known, language, supported := registry.Match(file)
	if !supported {
		return
	}
	if !registry.Enabled(known.ID) {
		a.openLanguageSettings()
		return
	}
	s := &a.definition
	if s.starting == known.ID {
		return
	}
	if s.startCancel != nil {
		s.startCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), startServerTimeout)
	s.startCancel = cancel
	s.starting = known.ID
	s.bump()
	pool := a.languagePool()
	snapshot := d.editor.Buffer.Snapshot()

	// Goroutine starts one server and syncs the active file; cancelled on stopDefinitions.
	go func() {
		defer cancel()
		doc := lsp.Document{
			Path:     file,
			Language: language,
			Version:  snapshot.Version(),
			Text:     snapshot.String(),
		}
		err := pool.StartServer(ctx, known.Server, doc)
		a.post(func() {
			if a.definition.starting == known.ID {
				a.definition.starting = ""
			}
			a.definition.startCancel = nil
			a.definition.bump()
			if a.definition.pool == pool {
				a.closeIdleServersLater()
			}
			switch {
			case err == nil, errors.Is(err, context.Canceled):
			case errors.Is(err, lsp.ErrServerMissing):
				a.tell(toast{title: locales.ServerMissing(known.Server.Name), detail: locales.ServerInstall(known.Server.Install)})
			default:
				slog.Warn("start language server", "server", known.Server.Name, "error", err)
				a.tell(toast{title: known.Server.Name, detail: err.Error()})
			}
		})
	}()
}

// detectInsertSpaces checks the leading indentation of up to the first 60 lines
// and falls back to language defaults when indentation is ambiguous.
func detectInsertSpaces(snap editor.Snapshot, language string) bool {
	tabs, spaces := 0, 0
	limit := min(snap.LineCount(), 60)
	for i := range limit {
		line := snap.Line(i)
		switch {
		case strings.HasPrefix(line, "\t"):
			tabs++
		case strings.HasPrefix(line, "  "):
			spaces++
		}
	}
	if tabs > spaces {
		return false
	}
	if spaces > tabs {
		return true
	}
	return !strings.EqualFold(language, "go")
}

// convertTextEdits converts LSP UTF-16 text edits into sorted byte-offset edits
// ready for a single atomic Buffer.Edit call (so undo restores in one step).
func convertTextEdits(buf *editor.Buffer, edits []lsp.TextEdit) []editor.Edit {
	lineCount := buf.LineCount()
	toOffset := func(p lsp.Position) int {
		if p.Line < 0 {
			return 0
		}
		if p.Line >= lineCount {
			return buf.Len()
		}
		line := buf.Line(p.Line)
		col := lsp.ByteColumn(line, max(0, p.Character))
		return buf.Offset(editor.Pos{Line: p.Line, Col: col})
	}
	out := make([]editor.Edit, 0, len(edits))
	for _, e := range edits {
		start := toOffset(e.Range.Start)
		end := toOffset(e.Range.End)
		if end < start {
			start, end = end, start
		}
		out = append(out, editor.Edit{Start: start, End: end, Text: e.NewText})
	}
	slices.SortStableFunc(out, func(a, b editor.Edit) int {
		if a.Start != b.Start {
			if a.Start < b.Start {
				return -1
			}
			return 1
		}
		if a.End < b.End {
			return -1
		}
		if a.End > b.End {
			return 1
		}
		return 0
	})
	return out
}

// formatActiveDocument formats the active code document using Perch's built-in
// zero-dependency formatters first (Go, JSON), falling back to the language
// server when available. All edits apply as a single undo step.
func (a *App) formatActiveDocument() {
	d := a.activeTextDocument()
	if d == nil || d.external || d.editor == nil || d.editor.ReadOnly || d.isMarkdown() || d.showsSVGPreview() {
		return
	}
	snap := d.editor.Buffer.Snapshot()
	src := snap.String()
	if formatted, handled, err := formatBuiltin(d.languageName(), src, a.settings.TabSize); handled {
		if err != nil {
			a.tell(toast{title: locales.FormatFailed(d.name()), detail: err.Error()})
			return
		}
		if formatted == src {
			a.tell(toast{tone: toneInfo, title: locales.FormatNoChanges()})
			return
		}
		d.editor.Buffer.Edit(minimalReplaceEdit(src, formatted))
		a.tell(toast{tone: toneInfo, title: locales.FormatDone()})
		return
	}
	if d.untitled {
		a.tell(toast{tone: toneInfo, title: locales.FormatSaveToUseLSP()})
		return
	}
	if a.root == "" {
		a.tell(toast{tone: toneInfo, title: locales.FormatUnsupported()})
		return
	}
	file := d.absolutePath(a.root)
	registry := a.languageRegistry()
	known, language, supported := registry.Match(file)
	if !supported {
		a.tell(toast{tone: toneInfo, title: locales.FormatUnsupported()})
		return
	}
	if !registry.Enabled(known.ID) {
		a.tell(toast{tone: toneInfo, title: locales.DefinitionTurnedOff(known.Server.Name), detail: locales.DefinitionTurnOnHint()})
		return
	}
	ver := snap.Version()
	tabSize := a.settings.TabSize
	if tabSize <= 0 {
		tabSize = 4
	}
	opts := lsp.FormattingOptions{
		TabSize:      tabSize,
		InsertSpaces: detectInsertSpaces(snap, language),
	}
	pool := a.languagePool()
	ctx, cancel := context.WithTimeout(context.Background(), explicitCompTimeout)

	go func() {
		defer cancel()
		doc := lsp.Document{
			Path:     file,
			Language: language,
			Version:  ver,
			Text:     src,
		}
		edits, err := pool.FormatDocument(ctx, known.Server, doc, opts)
		a.post(func() {
			if a.definition.pool == pool {
				a.closeIdleServersLater()
			}
			switch {
			case errors.Is(err, context.Canceled):
				return
			case errors.Is(err, lsp.ErrUnsupported):
				a.tell(toast{tone: toneInfo, title: locales.FormatNotSupportedByServer(known.Server.Name)})
				return
			case errors.Is(err, lsp.ErrServerMissing):
				a.tell(toast{title: locales.ServerMissing(known.Server.Name), detail: locales.ServerInstall(known.Server.Install)})
				return
			case err != nil:
				slog.Warn("format document", "server", known.Server.Name, "path", d.path, "error", err)
				a.tell(toast{title: locales.FormatFailed(d.name()), detail: err.Error()})
				return
			}
			if !slices.Contains(a.documents, d) || d.editor == nil || d.editor.Buffer.Version() != ver {
				return
			}
			if len(edits) == 0 {
				a.tell(toast{tone: toneInfo, title: locales.FormatNoChanges()})
				return
			}
			converted := convertTextEdits(d.editor.Buffer, edits)
			d.editor.Buffer.Edit(converted...)
			a.tell(toast{tone: toneInfo, title: locales.FormatDone()})
		})
	}()
}

// restartLSPForDocument stops and restarts the active document's language server.
func (a *App) restartLSPForDocument(d *document) {
	if d == nil || d.editor == nil || a.definition.pool == nil {
		return
	}
	file := d.absolutePath(a.root)
	registry := a.languageRegistry()
	known, _, supported := registry.Match(file)
	if !supported {
		return
	}
	a.definition.pool.StopServer(known.Server, file)
	a.definition.bump()
	a.startLSPForDocument(d)
}

func (a *App) openLanguageSettings() {
	a.showSettings()
	a.chooseSettingsPage(settingsLanguages)
}

// statusLSPPill displays the active file's language server state (idle,
// starting, or live with diagnostic error/warning counts) in the Micro-HUD and
// opens a compact popover menu on click.
func (a *App) statusLSPPill(d *document) {
	if d == nil || d.editor == nil || d.isMarkdown() || d.showsSVGPreview() {
		return
	}
	popoverOpen := ui.NewSignal(false)
	pillMemo := ui.NewMemoFunc(func() (status struct {
		supported bool
		enabled   bool
		starting  bool
		running   bool
		name      string
		id        string
		errs      int
		warnings  int
	}) {
		a.settingsSig.Get()
		a.definition.revSig.Get()
		counts := d.diagSig.Get()
		d.pathSig.Get()
		file := d.absolutePath(a.root)
		registry := a.cachedLanguageRegistry()
		known, _, supported := registry.Match(file)
		if !supported {
			return
		}
		status.supported = true
		status.name = known.Server.Name
		status.id = known.ID
		status.enabled = registry.Enabled(known.ID)
		status.starting = a.definition.starting == known.ID
		status.running = a.definition.pool != nil && a.definition.pool.StartCount() > 0 && a.definition.pool.IsRunning(known.Server, file)
		status.errs = counts[0]
		status.warnings = counts[1]
		return
	}, nil)
	ui.Show(func() bool { return pillMemo.Get().supported }, func() {
		pill := ui.ButtonBase().Style(
			style.Height(20),
			style.Padding(0, 7),
			style.Gap(5),
			style.Radius(radiusPill),
			style.NoShrink(true),
			style.Align(style.Center),
			ui.Animate(motionMicro),
			hoverBg(func() style.Color { return a.currentPalette().glassHover }),
		).Role(ui.RoleButton).Label(func() string { return pillMemo.Get().name }).Tooltip(func() string {
			st := pillMemo.Get()
			if st.running || !st.enabled {
				return locales.LspClickSettings()
			}
			return locales.LspClickToStart()
		}).OnClick(func() {
			popoverOpen.Set(!popoverOpen.Peek())
		})
		pill.Children(func() {
			ui.DynamicOn(func() int {
				st := pillMemo.Get()
				switch {
				case st.starting:
					return 1
				case st.running:
					return 2
				default:
					return 0
				}
			}, func(mode int) {
				switch mode {
				case 1:
					chromeIconBound(symLSP, 11, a.activeAccent)
					ui.Text(locales.LspStatusStarting()).Style(style.FontSize(smallFontSize-1), style.TextColor(a.activeAccent))
				case 2:
					ui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(func() style.Color { return a.currentPalette().added }))
					ui.Text(func() string { return pillMemo.Get().name }).Style(style.FontSize(smallFontSize-1), style.TextColor(func() style.Color { return a.currentPalette().text }))
					ui.Show(func() bool { return pillMemo.Get().errs > 0 }, func() {
						ui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
							chromeIconBound(symAlert, 11, func() style.Color { return a.currentPalette().removed })
							ui.Text(func() string { return strconv.Itoa(pillMemo.Get().errs) }).Style(style.FontSize(smallFontSize-1), style.FontWeight(500), style.TextColor(func() style.Color { return a.currentPalette().removed }))
						})
					})
					ui.Show(func() bool { return pillMemo.Get().warnings > 0 }, func() {
						ui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
							chromeIconBound(symWarning, 11, func() style.Color { return a.currentPalette().warning })
							ui.Text(func() string { return strconv.Itoa(pillMemo.Get().warnings) }).Style(style.FontSize(smallFontSize-1), style.FontWeight(500), style.TextColor(func() style.Color { return a.currentPalette().warning }))
						})
					})
				default:
					tintFn := func() style.Color {
						if !pillMemo.Get().enabled {
							return a.currentPalette().muted.Alpha(0.55)
						}
						return a.currentPalette().muted
					}
					chromeIconBound(symLSP, 11, tintFn)
					ui.Text(func() string { return pillMemo.Get().name }).Style(style.FontSize(smallFontSize-1), style.TextColor(tintFn))
				}
			})
		})
		ui.Popover(pill, popoverOpen, func(_ ui.Element) {
			a.lspPopoverView(d, popoverOpen, func() (name string, enabled bool, running bool, starting bool) {
				st := pillMemo.Get()
				return st.name, st.enabled, st.running, st.starting
			})
		})
	})
}

func (a *App) lspPopoverView(d *document, openSig *ui.Signal[bool], stateFn func() (name string, enabled bool, running bool, starting bool)) {
	popoverItem := func(icon chromeIcon, label string, shortcut string, onClick func()) {
		btn := ui.ButtonBase().Role(ui.RoleButton).Label(label).Style(
			style.Width(style.Fill),
			style.Height(30),
			style.Padding(0, 10),
			style.Gap(8),
			style.Radius(radiusSmall),
			style.Align(style.Center),
			style.Justify(style.Start),
			ui.Animate(motionMicro),
			hoverBg(func() style.Color { return a.currentPalette().glassHover }),
		).OnClick(func() {
			openSig.Set(false)
			onClick()
		})
		btn.Children(func() {
			chromeIconBound(icon, 12, func() style.Color { return a.currentPalette().muted })
			ui.Text(label).Style(style.FontSize(smallFontSize), style.Grow(1), style.Shrink(1), style.MaxLines(1))
			if shortcut != "" {
				a.keycapView(shortcut)
			}
		})
	}
	ui.Column().Style(style.Width(236), style.Gap(2), style.Padding(4)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Padding(4, 10, 6, 10), style.Gap(6), style.Align(style.Center)).Children(func() {
			ui.Text(func() string {
				name, _, _, _ := stateFn()
				return name
			}).Style(style.FontSize(smallFontSize), style.FontWeight(600), style.Grow(1), style.MaxLines(1))
			ui.Text(func() string {
				_, enabled, running, starting := stateFn()
				switch {
				case !enabled:
					return locales.LspStatusDisabled()
				case starting:
					return locales.LspStatusStarting()
				case running:
					return locales.LspStatusRunning()
				default:
					return locales.LspStatusReady()
				}
			}).Style(style.FontSize(smallFontSize-1), style.TextColor(func() style.Color {
				_, enabled, running, starting := stateFn()
				switch {
				case !enabled:
					return a.currentPalette().muted
				case starting:
					return a.activeAccent()
				case running:
					return a.currentPalette().added
				default:
					return a.currentPalette().muted
				}
			}))
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Margin(0, 4, 2, 4), style.Background(func() style.Color { return a.currentPalette().border.Alpha(0.7) }))
		if !d.external && !d.editor.ReadOnly {
			popoverItem(symCode, locales.MenuFormatDocument(), formatDocumentKeys.binding(a.settings).label(), a.formatActiveDocument)
		}
		ui.DynamicOn(func() int {
			_, enabled, running, starting := stateFn()
			switch {
			case !enabled || starting:
				return 0
			case running:
				return 2
			default:
				return 1
			}
		}, func(mode int) {
			switch mode {
			case 1:
				popoverItem(symLSP, locales.LspStartServer(), "", func() { a.startLSPForDocument(d) })
			case 2:
				popoverItem(symRefresh, locales.LspRestartServer(), "", func() { a.restartLSPForDocument(d) })
			}
		})
		popoverItem(symSettings, locales.LspOpenSettings(), "", a.openLanguageSettings)
	})
}
