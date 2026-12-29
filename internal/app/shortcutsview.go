package app

import (
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/locales"
)

// shortcutEdit keeps the draft in its window until Save.
type shortcutEdit struct {
	action shortcutAction
	keys   keyCombo

	activeSig *ui.Signal[bool]
	modsSig   *ui.Signal[ui.Modifiers]
	keySig    *ui.Signal[string]
	revSig    *ui.Signal[uint64]
}

func (e *shortcutEdit) initSignals() {
	if e.activeSig == nil {
		e.activeSig = ui.NewSignal(e.action.id != "")
	}
	if e.modsSig == nil {
		e.modsSig = ui.NewSignal(e.keys.mods)
	}
	if e.keySig == nil {
		e.keySig = ui.NewSignal(e.keys.key)
	}
	if e.revSig == nil {
		e.revSig = ui.NewSignal[uint64](0)
	}
}

func (e *shortcutEdit) bump() {
	e.initSignals()
	e.revSig.Set(e.revSig.Peek() + 1)
}

func (e *shortcutEdit) start(action shortcutAction, keys keyCombo) {
	e.initSignals()
	e.action = action
	e.keys = keys
	e.modsSig.Set(keys.mods)
	e.keySig.Set(keys.key)
	e.activeSig.Set(action.id != "")
	e.bump()
}

func (e *shortcutEdit) clear() {
	e.initSignals()
	e.action = shortcutAction{}
	e.keys = keyCombo{}
	e.modsSig.Set(0)
	e.keySig.Set("")
	e.activeSig.Set(false)
	e.bump()
}

func (e *shortcutEdit) setKeys(keys keyCombo) {
	e.initSignals()
	e.keys = keys
	e.modsSig.Set(keys.mods)
	e.keySig.Set(keys.key)
	e.bump()
}

func (a *App) shortcutSettingsView() {
	ui.DynamicOn(a.shortcutEdit.activeSig.Get, func(editing bool) {
		if editing {
			a.editShortcutView()
			return
		}
		for _, group := range shortcutGroups {
			var rows []settingLine
			for _, action := range group.actions {
				act := action
				name := strings.TrimSuffix(act.label(), "…")
				rows = append(rows, settingLine{label: name, control: func() {
					labelFn := func() string { return act.binding(a.settingsSig.Get()).label() }
					btn := ui.ButtonBase().Role(ui.RoleButton).Label(locales.ChangeShortcut(name)).
						Style(
							s.Height(28),
							s.Padding(0, 10),
							s.Radius(8),
							s.NoShrink(true),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Dynamic(func() s.Attr {
								if labelFn() == "" {
									return s.Of(s.Background(a.sidebarPillFill(false).Alpha(0.5)))
								}
								return s.Of(
									s.Background(a.settingsRecessedBackground()),
									s.BorderWidth(1),
									s.BorderColor(a.currentPalette().border),
								)
							}),
							s.Dynamic(func() s.Attr {
								if labelFn() == "" {
									return s.Hover(s.Background(a.sidebarPillFill(true)))
								}
								return s.Hover(
									s.Background(a.sidebarPillFill(true)),
									s.BorderWidth(1),
									s.BorderColor(a.activeAccent().Alpha(0.55)),
								)
							}),
						).
						OnClick(func() {
							a.shortcutEdit.start(act, act.binding(a.settings))
						})
					btn.Children(func() {
						ui.Text(func() string {
							if l := labelFn(); l != "" {
								return l
							}
							return locales.ShortcutUnassigned()
						}).Style(
							s.Font(func() string {
								if labelFn() == "" {
									return ""
								}
								return "monospace"
							}),
							s.FontSize(func() float32 {
								if labelFn() == "" {
									return smallFontSize - 0.5
								}
								return smallFontSize
							}),
							s.FontWeight(func() s.Weight {
								if labelFn() == "" {
									return 400
								}
								return 500
							}),
							s.TextColor(func() s.Color {
								colors := a.currentPalette()
								if labelFn() == "" {
									return colors.muted
								}
								return colors.text
							}),
						)
					})
				}})
			}
			a.settingsGroup(group.title(), rows...)
		}
	})
}

func (a *App) editShortcutView() {
	edit := &a.shortcutEdit
	ui.Watch(edit.keySig.Get, func(key string, _ string) {
		edit.keys.key = key
		edit.bump()
	})
	issueFn := func() string {
		edit.revSig.Get()
		cfg := a.settingsSig.Get()
		cur := keyCombo{mods: edit.modsSig.Get(), key: edit.keySig.Get()}
		if !cur.valid() {
			return locales.ShortcutNeedsModifier()
		}
		if owner := shortcutConflict(cfg, edit.action, cur, mygo.App.Menu()); owner != "" {
			return locales.ShortcutConflict(strings.TrimSuffix(owner, "…"))
		}
		return ""
	}
	title := strings.TrimSuffix(edit.action.label(), "…")
	a.settingsGroup(title,
		settingLine{label: locales.ShortcutModifiers(), control: func() {
			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				for _, m := range shortcutModifiers {
					mod := m
					onFn := func() bool { return edit.modsSig.Get()&mod.mod != 0 }
					ui.ButtonBase().Role(ui.RoleButton).Label(mod.name).
						Style(
							s.Height(28),
							s.Padding(0, 11),
							s.Radius(8),
							s.NoShrink(true),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.Dynamic(func() s.Attr {
								colors := a.currentPalette()
								accent := a.activeAccent()
								if onFn() {
									return s.Of(
										s.Background(accent.Alpha(0.16)),
										s.BorderWidth(1),
										s.BorderColor(accent.Alpha(0.55)),
									)
								}
								return s.Of(
									s.Background(a.sidebarPillFill(false)),
									s.BorderWidth(1),
									s.BorderColor(colors.border.Alpha(0.7)),
								)
							}),
							s.Dynamic(func() s.Attr {
								accent := a.activeAccent()
								if onFn() {
									return s.Hover(
										s.Background(accent.Alpha(0.16)),
										s.BorderWidth(1),
										s.BorderColor(accent.Alpha(0.55)),
									)
								}
								return s.Hover(
									s.Background(a.sidebarPillFill(true)),
									s.BorderWidth(1),
									s.BorderColor(a.currentPalette().border),
								)
							}),
						).
						OnClick(func() {
							mods := edit.modsSig.Peek()
							if mods&mod.mod != 0 {
								mods &^= mod.mod
							} else {
								mods |= mod.mod
							}
							edit.keys.mods = mods
							edit.modsSig.Set(mods)
							edit.bump()
						}).
						Children(func() {
							ui.Text(mod.name).Style(
								s.FontSize(smallFontSize),
								s.FontWeight(func() s.Weight {
									if onFn() {
										return 600
									}
									return 500
								}),
								s.TextColor(func() s.Color {
									if onFn() {
										return a.activeAccent()
									}
									return a.currentPalette().muted
								}),
							)
						})
				}
			})
		}},
		settingLine{label: locales.ShortcutKey(), control: func() {
			ui.Combobox(edit.keySig, shortcutKeyNames).Style(s.Width(148)).Label(locales.ChooseShortcutKey())
		}},
	)
	ui.Show(func() bool {
		edit.revSig.Get()
		return slices.ContainsFunc(numberedTabKeys[:recentNumbered], func(action shortcutAction) bool { return action.id == edit.action.id })
	}, func() {
		ui.Text(locales.ShortcutRecentHint()).Style(
			s.FontSize(smallFontSize),
			s.TextColor(func() s.Color { return a.currentPalette().muted }),
			s.Padding(0, 4),
		)
	})
	ui.Show(func() bool { return issueFn() != "" }, func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(10, 14),
			s.Gap(8),
			s.Align(s.Center),
			s.Radius(radiusControl),
			s.Background(func() s.Color { return a.currentPalette().warning.Alpha(0.12) }),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color { return a.currentPalette().warning.Alpha(0.35) }),
		).Children(func() {
			chromeIconBound(symWarning, 14, func() s.Color { return a.currentPalette().warning })
			ui.Text(issueFn).Style(
				s.FontSize(smallFontSize),
				s.TextColor(func() s.Color { return a.currentPalette().warning }),
			)
		})
	})
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
		a.settingsGhostButton(locales.ShortcutDefault(), func() {
			edit.setKeys(edit.action.defaults)
		})
		a.settingsGhostButton(locales.ShortcutClear(), func() {
			edit.setKeys(keyCombo{})
		})
		ui.Spacer()
		a.glassActionButton(locales.Cancel(), func() {
			a.shortcutEdit.clear()
		})
		a.glassTintButton(locales.Save(), func() {
			if issueFn() == "" {
				cur := keyCombo{mods: edit.modsSig.Peek(), key: edit.keySig.Peek()}
				a.saveShortcut(edit.action, cur)
				a.shortcutEdit.clear()
			}
		}).Disabled(func() bool { return issueFn() != "" })
	})
}

func (a *App) saveShortcut(action shortcutAction, keys keyCombo) {
	next := a.settings
	next.Shortcuts = maps.Clone(next.Shortcuts)
	if keys == action.defaults {
		delete(next.Shortcuts, action.id)
	} else {
		if next.Shortcuts == nil {
			next.Shortcuts = make(map[string]string)
		}
		next.Shortcuts[action.id] = keys.accelerator()
	}
	a.updateSettings(next)
}
