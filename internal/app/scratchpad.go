package app

import (
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/marukolibro/Perch/internal/htmlblock"
	"github.com/marukolibro/Perch/internal/workspace"
	"github.com/marukolibro/Perch/locales"
)

type scratchLangPreset struct {
	label string
	names []string
	ext   string
}

var scratchQuickPresets = []scratchLangPreset{
	{label: "Markdown", names: []string{"Markdown"}, ext: "md"},
	{label: "JSON", names: []string{"JSON"}, ext: "json"},
	{label: "Go", names: []string{"Go"}, ext: "go"},
	{label: "TypeScript", names: []string{"TypeScript"}, ext: "ts"},
	{label: "Python", names: []string{"Python"}, ext: "py"},
	{label: "SQL", names: []string{"SQL"}, ext: "sql"},
	{label: "YAML", names: []string{"YAML"}, ext: "yaml"},
	{label: "Shell", names: []string{"Shell", "Bash", "POSIX Shell"}, ext: "sh"},
}

func findEditorLanguage(candidates ...string) *editor.Language {
	for _, name := range candidates {
		if l := editor.LanguageNamed(name); l != nil {
			return l
		}
	}
	return nil
}

// newUntitledDocument opens a smart blank scratchpad tab (works with or without
// an open workspace folder).
func (a *App) newUntitledDocument() {
	a.closeOutline()
	a.leaveGitView()
	a.untitledSeq++
	title := locales.UntitledName(a.untitledSeq)
	buffer := editor.NewBuffer("")
	buffer.SetLanguage(nil)
	d := &document{
		path:             title,
		pathSig:          ui.NewSignal(title),
		langSig:          ui.NewSignal(""),
		untitled:         true,
		editor:           &editor.State{Buffer: buffer, Label: title, LineHeight: codeLineHeight},
		conflictSig:      ui.NewSignal(conflictNone),
		markdownView:     markdownSource,
		markdownViewSig:  ui.NewSignal(markdownSource),
		markdownSplitSig: ui.NewSignal(initialSplitPercent),
		tocOpenSig:       ui.NewSignal(false),
		previewScroll:    ui.NewScrollState(),
		markdownOptions:  &markdown.Options{},
		anchorSig:        ui.NewSignal(""),
		htmlParsed:       map[string][]htmlblock.Block{},
		images:           map[string]ui.ImageSource{},
		blameRevSig:      ui.NewSignal(uint64(0)),
		imageRevSig:      ui.NewSignal(uint64(0)),
		diagSig:          ui.NewSignal([2]int{}),
		inlineDiffSig:    ui.NewSignal(false),
		diffBaseSig:      ui.NewSignal[uint64](0),
		diagSyncVersion:  ^uint64(0),
	}
	a.attachMarkdownActions(d)
	a.attachDefinitions(d)
	a.attachEditorMenu(d)
	a.documents = append(a.documents, d)
	a.attachDocToFocusedPane(d)
	d.focusEditor()
	a.bumpDocs()
}

// newWorkspaceFile opens the inline file-tree creation input when a folder is
// open, or creates a blank scratchpad when no folder is open.
func (a *App) newWorkspaceFile() {
	if a.root == "" {
		a.newUntitledDocument()
		return
	}
	a.startCreate(fileActionNewFile, cmp.Or(a.selectedTreePath(), "."))
}

// detectScratchLanguage infers a document language from pasted or typed content.
func detectScratchLanguage(text string) *editor.Language {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) < 6 {
		return nil
	}
	if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && strings.Contains(trimmed, ":") {
		if json.Valid([]byte(trimmed)) || strings.Contains(trimmed, `":`) {
			return findEditorLanguage("JSON")
		}
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html") {
		return findEditorLanguage("HTML")
	}
	if strings.HasPrefix(lower, "<svg") {
		return findEditorLanguage("XML", "HTML")
	}
	if strings.HasPrefix(trimmed, "#!/bin/") || strings.HasPrefix(trimmed, "#!/usr/bin/env ") {
		if strings.Contains(strings.SplitN(trimmed, "\n", 2)[0], "python") {
			return findEditorLanguage("Python")
		}
		return findEditorLanguage("Shell", "Bash", "POSIX Shell")
	}
	if strings.HasPrefix(trimmed, "package ") || strings.Contains(trimmed, "\nfunc ") || strings.HasPrefix(trimmed, "func ") {
		return findEditorLanguage("Go")
	}
	for _, kw := range []string{"select ", "insert into ", "update ", "delete from ", "create table ", "with "} {
		if strings.HasPrefix(lower, kw) {
			return findEditorLanguage("SQL")
		}
	}
	if strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "from ") || strings.Contains(trimmed, "\ndef ") {
		return findEditorLanguage("Python")
	}
	if strings.HasPrefix(trimmed, "interface ") || strings.HasPrefix(trimmed, "export const ") || strings.HasPrefix(trimmed, "type ") && strings.Contains(trimmed, " = ") {
		return findEditorLanguage("TypeScript")
	}
	if strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## ") || strings.HasPrefix(trimmed, "- [ ] ") || strings.HasPrefix(trimmed, "- [x] ") {
		return findEditorLanguage("Markdown")
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) >= 2 && !strings.Contains(trimmed, ";") && !strings.Contains(trimmed, "{") {
		yamlLines := 0
		for _, line := range lines[:min(len(lines), 6)] {
			l := strings.TrimSpace(line)
			if l == "" || strings.HasPrefix(l, "#") {
				continue
			}
			if key, _, ok := strings.Cut(l, ":"); ok && key != "" && !strings.ContainsAny(key, " \t") {
				yamlLines++
			}
		}
		if yamlLines >= 2 {
			return findEditorLanguage("YAML")
		}
	}
	return nil
}

func (a *App) maybeAutoDetectScratchLanguage(d *document) {
	if d == nil || !d.untitled || d.langManual || d.editor == nil || d.editor.Buffer.Language() != nil {
		return
	}
	text := d.editor.Buffer.String()
	if lang := detectScratchLanguage(text); lang != nil {
		d.setLanguage(lang, false)
		a.tell(toast{tone: toneInfo, title: locales.ScratchAutoDetected(lang.Name)})
	}
}

func defaultScratchFilename(d *document) string {
	ext := "txt"
	name := strings.ToLower(d.languageName())
	for _, p := range scratchQuickPresets {
		for _, candidate := range p.names {
			if strings.ToLower(candidate) == name {
				ext = p.ext
				return "untitled." + ext
			}
		}
	}
	switch {
	case strings.Contains(name, "javascript"):
		ext = "js"
	case strings.Contains(name, "html"):
		ext = "html"
	case strings.Contains(name, "css"):
		ext = "css"
	case strings.Contains(name, "rust"):
		ext = "rs"
	case strings.Contains(name, "xml"):
		ext = "xml"
	}
	return "untitled." + ext
}

func (a *App) promptSaveUntitled(d *document, closeAfter bool) {
	if d == nil || !d.untitled || a.saveDialog == nil {
		return
	}
	opts := mygo.SaveDialogOptions{
		Title:       locales.ScratchSaveTitle(),
		DefaultPath: defaultScratchFilename(d),
	}
	if a.root != "" {
		opts.DefaultPath = filepath.Join(a.root, defaultScratchFilename(d))
	}
	saveFn := a.saveDialog
	go func() {
		target, err := saveFn(opts)
		a.post(func() {
			if err != nil {
				a.setNotice(saveFailure(d.name(), err))
				return
			}
			if target == "" {
				return
			}
			if err := a.saveUntitledTo(d, target); err != nil {
				a.setNotice(saveFailure(filepath.Base(target), err))
				return
			}
			if closeAfter {
				a.closeTab(d)
				a.continuePendingClose()
			}
		})
	}()
}

// saveUntitledTo writes an untitled scratchpad to targetPath and promotes it
// into a normal saved file tab.
func (a *App) saveUntitledTo(d *document, targetPath string) error {
	data, err := d.content()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(targetPath, data, 0o644); err != nil {
		return err
	}
	if d.markdownOptions != nil {
		d.markdownOptions.LoadImage = markdown.FileImages(filepath.Dir(targetPath))
	}
	if a.root != "" {
		if rel, ok := insideProject(a.root, targetPath); ok {
			saved, readErr := workspace.ReadText(a.root, rel)
			d.untitled = false
			d.savedOutside = false
			d.setPath(rel)
			d.editor.Label = rel
			if readErr == nil {
				d.markSaved(saved.Digest)
			} else {
				d.editor.Buffer.MarkSaved()
			}
			if !d.langManual {
				if lang := editor.LanguageForText(filepath.Base(rel), string(data)); lang != nil {
					d.setLanguage(lang, false)
				}
			}
			a.invalidateFileTree()
			a.recordRecentFile(rel)
			a.bumpDocs()
			return nil
		}
	}
	d.untitled = false
	d.savedOutside = true
	d.setPath(targetPath)
	d.editor.Label = targetPath
	d.editor.Buffer.MarkSaved()
	if !d.langManual {
		if lang := editor.LanguageForText(filepath.Base(targetPath), string(data)); lang != nil {
			d.setLanguage(lang, false)
		}
	}
	a.bumpDocs()
	return nil
}

// scratchLanguageBarView shows a whisper-light quick language bar above an
// empty ⌘N scratchpad and auto-collapses the moment the user types or pastes.
func (a *App) scratchLanguageBarView(d *document) {
	if d == nil || !d.untitled || d.editor == nil {
		return
	}
	ui.Watch(func() uint64 { return d.editor.Version() }, func(_ uint64, _ uint64) {
		a.maybeAutoDetectScratchLanguage(d)
	})
	emptyFn := func() bool {
		d.editor.Version()
		return d.untitled && d.editor.Buffer.Len() == 0
	}
	ui.Show(emptyFn, func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.MinHeight(36),
			s.NoShrink(true),
			s.Padding(6, 16),
			s.Gap(6),
			s.Wrap(true),
			s.Align(s.Center),
			s.BorderColor(func() s.Color { return a.currentPalette().border.Alpha(0.6) }),
			s.BorderWidth(0, 0, 1, 0),
		).Children(func() {
			ui.Text(locales.ChooseLanguageLabel()).Style(
				s.FontSize(smallFontSize-0.5),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
			a.scratchLangChip(d, locales.PlainText(), nil)
			for _, preset := range scratchQuickPresets {
				if lang := findEditorLanguage(preset.names...); lang != nil {
					a.scratchLangChip(d, preset.label, lang)
				}
			}
		})
	})
}

func (a *App) scratchLangChip(d *document, label string, lang *editor.Language) {
	hovered := ui.NewSignal(false)
	targetName := ""
	if lang != nil {
		targetName = lang.Name
	}
	activeFn := func() bool { return d.langSig.Get() == targetName }
	ui.ButtonBase().Key(label).Role(ui.RoleButton).Label(label).Style(
		s.Height(22),
		s.Padding(0, 9),
		s.Radius(radiusPill),
		s.Align(s.Center),
		s.Justify(s.Center),
		ui.Animate(motionMicro),
		s.Background(func() s.Color {
			switch {
			case activeFn():
				return a.activeAccent().Alpha(0.14)
			case hovered.Get():
				return a.currentPalette().glassHover
			default:
				return a.sidebarPillFill(false)
			}
		}),
	).OnHover(hovered.Set).OnClick(func() {
		d.setLanguage(lang, true)
		d.focusEditor()
	}).Children(func() {
		ui.Text(label).Style(
			s.FontSize(smallFontSize-1),
			s.FontWeight(func() s.Weight {
				if activeFn() {
					return 500
				}
				return 400
			}),
			s.TextColor(func() s.Color {
				if activeFn() {
					return a.activeAccent()
				}
				if hovered.Get() {
					return a.currentPalette().text
				}
				return a.currentPalette().muted
			}),
		)
	})
}

// statusLanguagePill turns the Micro-HUD language readout into a searchable
// language mode switcher popover.
func (a *App) statusLanguagePill(d *document) {
	popoverOpen := ui.NewSignal(false)
	querySig := ui.NewSignal("")
	hovered := ui.NewSignal(false)
	pill := ui.ButtonBase().Role(ui.RoleButton).Label(locales.SwitchLanguageTitle()).
		Tooltip(locales.SwitchLanguageTitle()).
		Style(
			s.Height(20),
			s.Padding(0, 7),
			s.Radius(radiusPill),
			s.NoShrink(true),
			s.Align(s.Center),
			ui.Animate(motionMicro),
			s.Background(func() s.Color {
				if hovered.Get() || popoverOpen.Get() {
					return a.currentPalette().glassHover
				}
				return s.Transparent
			}),
		).OnHover(hovered.Set).OnClick(func() {
		querySig.Set("")
		popoverOpen.Set(!popoverOpen.Peek())
	})
	pill.Children(func() {
		ui.Text(func() string {
			d.pathSig.Get()
			if name := d.langSig.Get(); name != "" {
				return name
			}
			return locales.PlainText()
		}).Style(
			s.FontSize(smallFontSize-1),
			s.FontWeight(500),
			s.TextColor(func() s.Color { return a.currentPalette().text }),
		)
	})
	ui.Popover(pill, popoverOpen, func(_ ui.Element) {
		ui.Column().Style(s.Width(220), s.Padding(6), s.Gap(4)).Children(func() {
			ui.TextInput(querySig).Placeholder(locales.SearchLanguagesPlaceholder()).
				Label(locales.SearchLanguagesPlaceholder()).AutoFocus().
				Style(s.Width(s.Fill), s.Height(28), s.FontSize(smallFontSize))
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(240)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
					ui.DynamicOn(querySig.Get, func(raw string) {
						q := strings.ToLower(strings.TrimSpace(raw))
						if q == "" || strings.Contains(strings.ToLower(locales.PlainText()), q) {
							a.langPopoverRow(d, popoverOpen, locales.PlainText(), nil)
						}
						for _, l := range editor.Languages() {
							lang := l
							if q == "" || strings.Contains(strings.ToLower(lang.Name), q) {
								a.langPopoverRow(d, popoverOpen, lang.Name, lang)
							}
						}
					})
				})
			})
		})
	})
}

func (a *App) langPopoverRow(d *document, openSig *ui.Signal[bool], label string, lang *editor.Language) {
	hovered := ui.NewSignal(false)
	targetName := ""
	if lang != nil {
		targetName = lang.Name
	}
	activeFn := func() bool { return d.langSig.Get() == targetName }
	ui.ButtonBase().Key(label).Role(ui.RoleButton).Label(label).Style(
		s.Width(s.Fill),
		s.Height(28),
		s.Padding(0, 9),
		s.Radius(radiusSmall),
		s.Align(s.Center),
		s.Justify(s.Start),
		s.Background(func() s.Color {
			switch {
			case activeFn():
				return a.activeAccent().Alpha(0.12)
			case hovered.Get():
				return a.currentPalette().glassHover
			default:
				return s.Transparent
			}
		}),
	).OnHover(hovered.Set).OnClick(func() {
		d.setLanguage(lang, true)
		openSig.Set(false)
		d.focusEditor()
	}).Children(func() {
		ui.Text(label).Style(
			s.FontSize(smallFontSize),
			s.FontWeight(func() s.Weight {
				if activeFn() {
					return 500
				}
				return 400
			}),
			s.TextColor(func() s.Color {
				if activeFn() {
					return a.activeAccent()
				}
				return a.currentPalette().text
			}),
			s.MaxLines(1),
		)
	})
}
