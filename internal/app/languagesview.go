package app

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/lsp"
	"github.com/marukolibro/Perch/locales"
)

const (
	languageRowHeight float32 = 54
	copiedExample     string  = "\x00example"
)

// languagesPage is the settings page of the language servers.
type languagesPage struct {
	open      bool
	languages []lsp.Language
	// installed holds what has been found out, by language ID, once checked.
	installed map[string]bool
	checked   bool
	// copied is the language whose install command was just copied.
	copied string

	revSig    *ui.Signal[uint64]
	copiedSig *ui.Signal[string]
}

func (p *languagesPage) initSignals() {
	if p.revSig == nil {
		p.revSig = ui.NewSignal[uint64](0)
	}
	if p.copiedSig == nil {
		p.copiedSig = ui.NewSignal(p.copied)
	}
}

func (p *languagesPage) bump() {
	p.initSignals()
	p.revSig.Set(p.revSig.Peek() + 1)
}

func (p *languagesPage) setCopied(id string) {
	p.initSignals()
	p.copied = id
	p.copiedSig.Set(id)
}

func (p *languagesPage) reset() {
	p.initSignals()
	p.open = false
	p.languages = nil
	p.installed = nil
	p.checked = false
	p.setCopied("")
	p.bump()
}

// languageRegistry reads the languages in use. It reads the configuration file
// each time, so that an edit counts without restarting Perch. A file with a
// mistake is reported, and the built-in languages keep working.
func (a *App) languageRegistry() lsp.Registry {
	registry, err := a.readLanguageRegistry()
	if err != nil {
		slog.Warn("read language servers", "file", a.languageFile, "error", err)
		a.setNotice(toast{title: locales.LanguageConfigInvalid(), detail: err.Error()})
	}
	return registry
}

// readLanguageRegistry combines the catalog and the current user configuration
// without changing the UI.
func (a *App) readLanguageRegistry() (lsp.Registry, error) {
	if a.languageFile == "" {
		reg := lsp.NewRegistry(nil, a.settings.DisabledLanguages)
		a.lspCache = lspStatusCache{registry: reg, loaded: true, file: "", disabled: slices.Clone(a.settings.DisabledLanguages)}
		return reg, nil
	}
	custom, err := lsp.LoadCustom(a.languageFile)
	reg := lsp.NewRegistry(custom, a.settings.DisabledLanguages)
	a.lspCache = lspStatusCache{registry: reg, loaded: true, file: a.languageFile, disabled: slices.Clone(a.settings.DisabledLanguages)}
	return reg, err
}

// showLanguages opens the page and finds out which servers are installed. The
// goroutine ends with that search, whose result is dropped if the page closed.
func (a *App) showLanguages() {
	languages := a.languageRegistry().Languages()
	p := &a.languages
	p.initSignals()
	p.open = true
	p.languages = languages
	p.installed = nil
	p.checked = false
	p.setCopied("")
	p.bump()
	go func() {
		installed := make(map[string]bool, len(languages))
		for _, language := range languages {
			installed[language.ID] = lsp.Installed(language.Server)
		}
		a.post(func() {
			if a.languages.open {
				a.languages.installed, a.languages.checked = installed, true
				a.languages.bump()
			}
		})
	}()
}

// setLanguageEnabled turns a language server on or off in every window.
func (a *App) setLanguageEnabled(id string, enabled bool) {
	disabled := slices.DeleteFunc(slices.Clone(a.settings.DisabledLanguages), func(known string) bool { return known == id })
	if !enabled {
		disabled = append(disabled, id)
		slices.Sort(disabled)
	}
	next := a.settings
	next.DisabledLanguages = disabled
	a.updateSettings(next)
}

// openLanguageConfig opens the configuration file, creating it the first time.
func (a *App) openLanguageConfig() {
	c := ui.Current()
	if err := writeLanguageTemplate(a.languageFile); err != nil {
		slog.Warn("create language servers file", "file", a.languageFile, "error", err)
		a.setNotice(toast{title: locales.LanguageConfigWriteFailed(), detail: err.Error()})
		return
	}
	c.OpenURL((&url.URL{Scheme: "file", Path: filepath.ToSlash(a.languageFile)}).String())
}

// writeLanguageTemplate creates the configuration file unless it exists.
func writeLanguageTemplate(file string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("create %q: %w", file, err)
	}
	handle, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("create %q: %w", file, err)
	}
	_, writeErr := handle.WriteString(lsp.ConfigTemplate)
	if err := errors.Join(writeErr, handle.Close()); err != nil {
		return fmt.Errorf("write %q: %w", file, err)
	}
	return nil
}

func (a *App) languagesContent() {
	a.settingsCard(func() {
		ui.For(func() []lsp.Language {
			a.languages.revSig.Get()
			return a.languages.languages
		}, func(language lsp.Language) string {
			return language.ID
		}, func(language lsp.Language) {
			index := slices.IndexFunc(a.languages.languages, func(item lsp.Language) bool { return item.ID == language.ID })
			if index > 0 {
				a.settingsInsetDivider()
			}
			a.languageRowView(language)
		})
	})
	a.languagesFooterView()
}

func (a *App) languageRowView(language lsp.Language) {
	id := language.ID
	onSig := ui.NewSignal(!slices.Contains(a.settings.DisabledLanguages, id))
	ui.Watch(func() bool {
		return !slices.Contains(a.settingsSig.Get().DisabledLanguages, id)
	}, func(enabled bool, _ bool) {
		onSig.Set(enabled)
	})
	ui.Watch(onSig.Get, func(enabled bool, _ bool) {
		if enabled != !slices.Contains(a.settings.DisabledLanguages, id) {
			a.setLanguageEnabled(id, enabled)
		}
	})
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(languageRowHeight), s.Gap(12), s.Padding(10, 16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Text(language.Name).Style(s.FontSize(13.5), s.FontWeight(500), s.MaxLines(1))
				if language.Custom {
					a.statusPill(locales.LanguageCustom(), a.activeAccent)
				}
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Box().Style(
					s.Width(6),
					s.Height(6),
					s.Radius(3),
					s.Background(func() s.Color {
						a.languages.revSig.Get()
						colors := a.currentPalette()
						switch {
						case !a.languages.checked:
							return a.activeAccent().Alpha(0.75)
						case a.languages.installed[id]:
							if colors.added.A != 0 {
								return colors.added
							}
							return s.Hex("#129b58")
						default:
							return colors.muted.Alpha(0.45)
						}
					}),
					s.NoShrink(true),
				)
				ui.Text(func() string {
					a.languages.revSig.Get()
					return language.Server.Name + " · " + a.languageStatus(language)
				}).Style(
					s.FontSize(smallFontSize-0.5),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
					s.MaxLines(1),
				)
			})
		})
		a.languageInstallView(language)
		ui.Switch(onSig, language.Name)
	})
}

func (a *App) languageStatus(language lsp.Language) string {
	switch {
	case !a.languages.checked:
		return locales.LanguageChecking()
	case a.languages.installed[language.ID]:
		return locales.LanguageInstalled()
	default:
		return locales.LanguageNotInstalled()
	}
}

// languageInstallView offers the install command of a server that is missing.
func (a *App) languageInstallView(language lsp.Language) {
	page := &a.languages
	ui.Show(func() bool {
		page.revSig.Get()
		return page.checked && !page.installed[language.ID] && language.Server.Install != ""
	}, func() {
		a.settingsGhostButton(func() string {
			if page.copiedSig.Get() == language.ID {
				return locales.CopiedToClipboard()
			}
			return locales.CopyInstallCommand()
		}, func() {
			ui.Current().WriteClipboard(language.Server.Install)
			page.setCopied(language.ID)
		})
	})
}

func (a *App) languagesFooterView() {
	a.settingsCardElement().Style(s.Padding(14, 16), s.Gap(12)).Children(func() {
		ui.Text(locales.LanguageConfigHint()).Style(
			s.FontSize(smallFontSize),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
		)
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Spacer()
			a.settingsGhostButton(func() string {
				if a.languages.copiedSig.Get() == copiedExample {
					return locales.CopiedToClipboard()
				}
				return locales.CopyExample()
			}, func() {
				ui.Current().WriteClipboard(lsp.ConfigExample)
				a.languages.setCopied(copiedExample)
			})
			if a.languageFile != "" {
				a.glassActionButton(locales.OpenLanguageConfig(), func() {
					a.openLanguageConfig()
				})
			}
		})
	})
}
