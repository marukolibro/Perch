package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/lsp"
	"github.com/marukolibro/Perch/locales"
)

const (
	languageRowHeight float32       = 50
	copiedExample     string        = "\x00example"
	lspInstallTimeout time.Duration = 5 * time.Minute
)

var featuredLanguageIDs = []string{"go", "typescript", "python", "rust", "c", "swift"}

// languagesPage holds the state of Perch's redesigned built-in + managed LSP center.
type languagesPage struct {
	open       bool
	languages  []lsp.Language
	installed  map[string]bool
	installing map[string]bool
	checked    bool
	copied     string
	query      string
	extraOpen  bool

	revSig       *ui.Signal[uint64]
	copiedSig    *ui.Signal[string]
	querySig     *ui.Signal[string]
	extraOpenSig *ui.Signal[bool]
}

func (p *languagesPage) initSignals() {
	if p.revSig == nil {
		p.revSig = ui.NewSignal[uint64](0)
	}
	if p.copiedSig == nil {
		p.copiedSig = ui.NewSignal(p.copied)
	}
	if p.querySig == nil {
		p.querySig = ui.NewSignal(p.query)
	}
	if p.extraOpenSig == nil {
		p.extraOpenSig = ui.NewSignal(p.extraOpen)
	}
	if p.installing == nil {
		p.installing = map[string]bool{}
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
	p.query = ""
	p.querySig.Set("")
	p.extraOpen = false
	p.extraOpenSig.Set(false)
	p.setCopied("")
	p.bump()
}

// languageRegistry reads the languages in use. It reads the configuration file
// each time, so that an edit counts without restarting Perch.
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

// showLanguages opens the page and discovers installed servers off the UI thread.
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

func (a *App) startInstallLanguage(language lsp.Language) {
	p := &a.languages
	p.initSignals()
	if p.installing[language.ID] {
		return
	}
	p.installing[language.ID] = true
	p.bump()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), lspInstallTimeout)
		defer cancel()
		err := lsp.InstallServer(ctx, language.Server)
		installed := lsp.Installed(language.Server)
		a.post(func() {
			delete(a.languages.installing, language.ID)
			if a.languages.installed == nil {
				a.languages.installed = map[string]bool{}
			}
			a.languages.installed[language.ID] = installed
			a.languages.bump()
			if err != nil {
				slog.Warn("install language server", "server", language.Server.Name, "error", err)
				a.tell(toast{title: locales.LspInstallFailed(language.Server.Name), detail: err.Error()})
				return
			}
			a.tell(toast{tone: toneInfo, title: locales.LspInstallSucceeded(language.Server.Name)})
		})
	}()
}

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

func (a *App) openLanguageConfig() {
	c := ui.Current()
	if err := writeLanguageTemplate(a.languageFile); err != nil {
		slog.Warn("create language servers file", "file", a.languageFile, "error", err)
		a.setNotice(toast{title: locales.LanguageConfigWriteFailed(), detail: err.Error()})
		return
	}
	c.OpenURL((&url.URL{Scheme: "file", Path: filepath.ToSlash(a.languageFile)}).String())
}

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
	p := &a.languages
	p.initSignals()
	ui.Watch(p.querySig.Get, func(q string, _ string) {
		p.query = q
		p.bump()
	})
	matchesQuery := func(fields ...string) bool {
		q := strings.ToLower(strings.TrimSpace(p.querySig.Get()))
		if q == "" {
			return true
		}
		for _, f := range fields {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
		}
		return false
	}

	// Top bar: search + summary stat pills.
	ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.TextInput(p.querySig).Placeholder(locales.LspSearchPlaceholder()).
			Label(locales.LspSearchPlaceholder()).
			Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(32), s.FontSize(smallFontSize+0.5))
		statChip := func(labelFn func() string, dotFn func() s.Color) {
			ui.Row().Style(
				s.Height(26),
				s.Padding(0, 9),
				s.Gap(5),
				s.Radius(radiusPill),
				s.NoShrink(true),
				s.Align(s.Center),
				s.Background(func() s.Color { return a.sidebarPillFill(false) }),
			).Children(func() {
				if dotFn != nil {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(dotFn))
				}
				ui.Text(labelFn).Style(
					s.FontSize(smallFontSize-0.5),
					s.FontWeight(500),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
				)
			})
		}
		statChip(func() string { return locales.LspStatBuiltin("4") }, func() s.Color { return a.currentPalette().added })
		statChip(func() string {
			p.revSig.Get()
			count := 0
			for _, lang := range p.languages {
				if p.installed[lang.ID] {
					count++
				}
			}
			return locales.LspStatReady(strconv.Itoa(count))
		}, nil)
		statChip(func() string {
			p.revSig.Get()
			a.definition.revSig.Get()
			running := 0
			if a.definition.pool != nil {
				running = a.definition.pool.Running()
			}
			return locales.LspStatRunning(strconv.Itoa(running))
		}, nil)
	})

	// Group 1: Zero-dependency built-in engines.
	ui.Show(func() bool {
		return matchesQuery("go", "go/format", "json", "yaml", "markdown")
	}, func() {
		a.lspSectionHeader(locales.LspSectionBuiltin(), locales.LspSectionBuiltinHint())
		a.settingsCard(func() {
			builtins := []struct{ title, detail, key string }{
				{"Go · go/format", locales.LspBuiltinGoDetail(), "go"},
				{"JSON", locales.LspBuiltinJSONDetail(), "json"},
				{locales.LspBuiltinDocsName(), locales.LspBuiltinDocsDetail(), "yaml markdown"},
			}
			shown := 0
			for _, b := range builtins {
				item := b
				ui.Show(func() bool { return matchesQuery(item.title, item.key) }, func() {
					if shown > 0 {
						a.settingsInsetDivider()
					}
					shown++
					ui.Row().Style(s.Width(s.Fill), s.MinHeight(languageRowHeight), s.Padding(8, 16), s.Gap(12), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Text(item.title).Style(s.FontSize(13), s.FontWeight(500))
							ui.Text(item.detail).Style(s.FontSize(smallFontSize-0.5), s.TextColor(func() s.Color { return a.currentPalette().muted }))
						})
						a.statusPill(locales.LspBuiltinBadge(), func() s.Color { return a.currentPalette().added })
					})
				})
			}
		})
	})

	// Group 2: Installed & ready servers on this Mac.
	readyMemo := ui.NewMemoFunc(func() []lsp.Language {
		p.revSig.Get()
		var out []lsp.Language
		for _, lang := range p.languages {
			if p.installed[lang.ID] && matchesQuery(lang.Name, lang.Server.Name, lang.ID) {
				out = append(out, lang)
			}
		}
		return out
	}, nil)
	a.lspSectionHeader(locales.LspSectionReady(), locales.LspSectionReadyHint())
	a.settingsCard(func() {
		ui.DynamicOn(func() bool { return len(readyMemo.Get()) == 0 }, func(empty bool) {
			if empty {
				ui.Row().Style(s.Width(s.Fill), s.MinHeight(44), s.Padding(8, 16), s.Align(s.Center)).Children(func() {
					label := locales.LspNoReadyMatches()
					if !p.checked {
						label = locales.LanguageChecking()
					}
					ui.Text(label).Style(s.FontSize(smallFontSize), s.TextColor(func() s.Color { return a.currentPalette().muted }))
				})
				return
			}
			ui.For(readyMemo, func(l lsp.Language) string { return l.ID }, func(language lsp.Language) {
				ui.Show(func() bool {
					return slices.IndexFunc(readyMemo.Get(), func(it lsp.Language) bool { return it.ID == language.ID }) > 0
				}, a.settingsInsetDivider)
				a.readyLanguageRow(language)
			})
		})
	})

	// Group 3: Recommended servers available for one-click install (NO fake switches).
	recMemo := ui.NewMemoFunc(func() []lsp.Language {
		p.revSig.Get()
		var out []lsp.Language
		for _, lang := range p.languages {
			if !p.installed[lang.ID] && slices.Contains(featuredLanguageIDs, lang.ID) && matchesQuery(lang.Name, lang.Server.Name, lang.ID) {
				out = append(out, lang)
			}
		}
		return out
	}, nil)
	a.lspSectionHeader(locales.LspSectionRecommended(), locales.LspSectionRecommendedHint())
	a.settingsCard(func() {
		ui.DynamicOn(func() bool { return len(recMemo.Get()) == 0 }, func(empty bool) {
			if empty {
				ui.Row().Style(s.Width(s.Fill), s.MinHeight(44), s.Padding(8, 16), s.Align(s.Center)).Children(func() {
					ui.Text(locales.LspAllRecommendedReady()).Style(s.FontSize(smallFontSize), s.TextColor(func() s.Color { return a.currentPalette().muted }))
				})
				return
			}
			ui.For(recMemo, func(l lsp.Language) string { return l.ID }, func(language lsp.Language) {
				ui.Show(func() bool {
					return slices.IndexFunc(recMemo.Get(), func(it lsp.Language) bool { return it.ID == language.ID }) > 0
				}, a.settingsInsetDivider)
				a.installLanguageRow(language)
			})
		})
	})

	// Group 4: Collapsible catalog of remaining & custom languages.
	extraMemo := ui.NewMemoFunc(func() []lsp.Language {
		p.revSig.Get()
		var out []lsp.Language
		for _, lang := range p.languages {
			isExtra := (!p.installed[lang.ID] && !slices.Contains(featuredLanguageIDs, lang.ID)) || lang.Custom
			if isExtra && matchesQuery(lang.Name, lang.Server.Name, lang.ID) {
				out = append(out, lang)
			}
		}
		return out
	}, nil)
	ui.Show(func() bool { return len(extraMemo.Get()) > 0 }, func() {
		a.settingsCard(func() {
			hovered := ui.NewSignal(false)
			isOpenFn := func() bool {
				return p.extraOpenSig.Get() || strings.TrimSpace(p.querySig.Get()) != ""
			}
			ui.ButtonBase().Role(ui.RoleButton).Label(func() string {
				return locales.LspMoreLanguages(strconv.Itoa(len(extraMemo.Get())))
			}).Style(
				s.Width(s.Fill),
				s.Height(42),
				s.Padding(0, 16),
				s.Align(s.Center),
				s.Justify(s.Start),
				s.Background(func() s.Color {
					if hovered.Get() {
						return a.currentPalette().glassHover
					}
					return s.Transparent
				}),
			).OnHover(hovered.Set).OnClick(func() {
				next := !p.extraOpen
				p.extraOpen = next
				p.extraOpenSig.Set(next)
			}).Children(func() {
				ui.Text(func() string {
					return locales.LspMoreLanguages(strconv.Itoa(len(extraMemo.Get())))
				}).Style(s.FontSize(smallFontSize), s.FontWeight(500), s.TextColor(func() s.Color { return a.currentPalette().muted }), s.Grow(1))
				chromeIconBound(symChevronDown, 12, func() s.Color { return a.currentPalette().muted })
			})
			ui.Show(isOpenFn, func() {
				ui.For(extraMemo, func(l lsp.Language) string { return l.ID }, func(language lsp.Language) {
					a.settingsInsetDivider()
					if p.installed[language.ID] {
						a.readyLanguageRow(language)
					} else {
						a.installLanguageRow(language)
					}
				})
			})
		})
	})

	a.languagesFooterView()
}

func (a *App) lspSectionHeader(title string, hint string) {
	ui.Row().Style(s.Width(s.Fill), s.Padding(2, 4, 0, 4), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(
			s.FontSize(smallFontSize),
			s.FontWeight(600),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
		)
		ui.Spacer()
		if hint != "" {
			ui.Text(hint).Style(
				s.FontSize(smallFontSize-1),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
		}
	})
}

func (a *App) readyLanguageRow(language lsp.Language) {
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
	isRunningFn := func() bool {
		a.definition.revSig.Get()
		d := a.activeDocument()
		if d == nil || a.definition.pool == nil || a.definition.pool.StartCount() == 0 {
			return false
		}
		return a.definition.pool.IsRunning(language.Server, d.absolutePath(a.root))
	}
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(languageRowHeight), s.Gap(12), s.Padding(8, 16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Box().Style(
					s.Width(7), s.Height(7), s.Radius(3.5), s.NoShrink(true),
					s.Background(func() s.Color {
						if isRunningFn() {
							return a.currentPalette().added
						}
						return a.activeAccent()
					}),
				)
				ui.Text(language.Name).Style(s.FontSize(13), s.FontWeight(500), s.MaxLines(1))
				if language.Custom {
					a.statusPill(locales.LanguageCustom(), a.activeAccent)
				}
				ui.Show(isRunningFn, func() {
					a.statusPill(locales.LspStatusRunning(), a.activeAccent)
				}, func() {
					a.statusPill(locales.LspStatusStandby(), func() s.Color { return a.currentPalette().muted })
				})
			})
			ui.Text(language.Server.Name).Style(
				s.FontSize(smallFontSize-0.5),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
			)
		})
		ui.Show(isRunningFn, func() {
			a.settingsGhostButton(locales.LspRestartShort(), func() {
				if d := a.activeDocument(); d != nil {
					a.restartLSPForDocument(d)
				}
			})
		})
		ui.Switch(onSig, language.Name)
	})
}

func (a *App) installLanguageRow(language lsp.Language) {
	page := &a.languages
	installingFn := func() bool {
		page.revSig.Get()
		return page.installing[language.ID]
	}
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(languageRowHeight), s.Gap(10), s.Padding(8, 16), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Gap(7), s.Align(s.Center)).Children(func() {
				ui.Text(language.Name).Style(s.FontSize(13), s.FontWeight(500), s.MaxLines(1))
				if language.Custom {
					a.statusPill(locales.LanguageCustom(), a.activeAccent)
				}
			})
			ui.Text(language.Server.Name).Style(
				s.FontSize(smallFontSize-0.5),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.MaxLines(1),
			)
		})
		if language.Server.Install != "" {
			ui.Show(installingFn, func() {
				a.statusPill(locales.LspInstalling(), a.activeAccent)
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
				hovered := ui.NewSignal(false)
				ui.ButtonBase().Role(ui.RoleButton).Label(locales.LspInstallNow()).Style(
					s.Height(26),
					s.Padding(0, 12),
					s.Radius(radiusPill),
					s.NoShrink(true),
					s.Align(s.Center),
					s.Justify(s.Center),
					ui.Animate(motionMicro),
					s.Background(func() s.Color {
						if hovered.Get() {
							return a.activeAccent().Alpha(0.88)
						}
						return a.activeAccent()
					}),
				).OnHover(hovered.Set).OnClick(func() {
					a.startInstallLanguage(language)
				}).Children(func() {
					ui.Text(locales.LspInstallNow()).Style(
						s.FontSize(smallFontSize-0.5),
						s.FontWeight(600),
						s.TextColor(func() s.Color { return a.currentPalette().accentText }),
					)
				})
			})
		}
	})
}

func (a *App) languagesFooterView() {
	ui.Row().Style(s.Width(s.Fill), s.Padding(4, 2, 0, 2), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(locales.LanguageConfigHint()).Style(
			s.FontSize(smallFontSize-1),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.Grow(1),
			s.Shrink(1),
			s.MinWidth(0),
		)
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
			a.settingsGhostButton(locales.OpenLanguageConfig(), func() {
				a.openLanguageConfig()
			})
		}
	})
}
