package app

import (
	"maps"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/fileassoc"
	"github.com/marukolibro/Perch/locales"
)

type fileAssocState struct {
	loaded       bool
	busy         bool
	bundle       fileassoc.BundleStatus
	groups       []fileassoc.GroupStatus
	customExtSig *ui.Signal[string]
	customStatus fileassoc.ExtensionStatus
}

func (st *fileAssocState) initSignals() {
	if st.customExtSig == nil {
		st.customExtSig = ui.NewSignal("")
	}
}

func (a *App) bumpFileAssoc() {
	bumpSignal(a.fileAssocRevSig)
}

func presetDisplayName(p fileassoc.Preset) string {
	switch p.ID {
	case "text":
		return locales.FileTypesPresetText()
	case "log":
		return locales.FileTypesPresetLog()
	case "env":
		return locales.FileTypesPresetEnv()
	default:
		return p.Name
	}
}

func categoryDisplayName(cat fileassoc.Category) string {
	switch cat {
	case fileassoc.CategoryDocs:
		return locales.FileTypesCategoryDocs()
	case fileassoc.CategoryConfig:
		return locales.FileTypesCategoryConfig()
	default:
		return locales.FileTypesCategoryCode()
	}
}

// refreshFileAssociations queries macOS Launch Services off the main thread.
func (a *App) refreshFileAssociations() {
	if !fileassoc.Supported() {
		return
	}
	go func() {
		bundle := fileassoc.BundleInfo()
		groups := fileassoc.InspectPresets(bundle.BundleID)
		a.post(func() {
			a.fileAssoc.loaded = true
			a.fileAssoc.bundle = bundle
			a.fileAssoc.groups = groups
			if a.fileAssoc.customStatus.Extension != "" {
				a.fileAssoc.customStatus = fileassoc.InspectExtension(a.fileAssoc.customStatus.Extension, bundle.BundleID)
			}
			a.bumpFileAssoc()
		})
	}()
}

func (a *App) recordPreviousHandlers(utis []string, bundleID string) {
	if bundleID == "" {
		return
	}
	next := a.settings
	var prev map[string]string
	if next.PreviousFileHandlers != nil {
		prev = maps.Clone(next.PreviousFileHandlers)
	} else {
		prev = map[string]string{}
	}
	changed := false
	for _, uti := range utis {
		curID, _ := fileassoc.DefaultHandler(uti)
		if curID != "" && !strings.EqualFold(curID, bundleID) {
			prev[uti] = curID
			changed = true
		}
	}
	if !changed {
		return
	}
	next.PreviousFileHandlers = prev
	a.updateSettings(next)
}

func (a *App) restoreTargetsForPreset(g fileassoc.GroupStatus) map[string]string {
	targets := make(map[string]string, len(g.UTIs))
	fallback := fileassoc.FallbackRestoreBundleID(g.Preset.Extensions[0])
	for _, uti := range g.UTIs {
		if prev := a.settings.PreviousFileHandlers[uti]; prev != "" && !strings.EqualFold(prev, a.fileAssoc.bundle.BundleID) {
			targets[uti] = prev
		} else {
			targets[uti] = fallback
		}
	}
	return targets
}

func (a *App) applyPresetAssociation(preset fileassoc.Preset, enable bool) {
	if !fileassoc.Supported() || a.fileAssoc.busy || !a.fileAssoc.bundle.Registered {
		return
	}
	bundleID := a.fileAssoc.bundle.BundleID
	utis := fileassoc.UTIsForPreset(preset)
	if len(utis) == 0 {
		return
	}
	var restoreTargets map[string]string
	if enable {
		a.recordPreviousHandlers(utis, bundleID)
	} else {
		for _, g := range a.fileAssoc.groups {
			if g.Preset.ID == preset.ID {
				restoreTargets = a.restoreTargetsForPreset(g)
				break
			}
		}
		if restoreTargets == nil {
			fallback := fileassoc.FallbackRestoreBundleID(preset.Extensions[0])
			restoreTargets = make(map[string]string, len(utis))
			for _, uti := range utis {
				restoreTargets[uti] = fallback
			}
		}
	}
	name := presetDisplayName(preset)
	a.fileAssoc.busy = true
	a.bumpFileAssoc()
	go func() {
		var applyErr error
		for _, uti := range utis {
			targetID := bundleID
			if !enable {
				targetID = restoreTargets[uti]
			}
			if err := fileassoc.SetDefaultHandler(uti, targetID); err != nil && applyErr == nil {
				applyErr = err
			}
		}
		groups := fileassoc.InspectPresets(bundleID)
		a.post(func() {
			a.fileAssoc.busy = false
			a.fileAssoc.groups = groups
			if applyErr != nil {
				a.tell(toast{title: locales.FileTypesFailed(name), detail: applyErr.Error()})
			} else if enable {
				a.tell(toast{tone: toneInfo, title: locales.FileTypesApplied(name)})
			} else {
				a.tell(toast{tone: toneInfo, title: locales.FileTypesRestored(name)})
			}
			a.bumpFileAssoc()
		})
	}()
}

func (a *App) applyCategoryAssociations(cat fileassoc.Category) {
	if !fileassoc.Supported() || a.fileAssoc.busy || !a.fileAssoc.bundle.Registered {
		return
	}
	bundleID := a.fileAssoc.bundle.BundleID
	var utis []string
	for _, g := range a.fileAssoc.groups {
		if g.Preset.Category != cat || g.IsDefault {
			continue
		}
		for _, uti := range g.UTIs {
			if !slices.Contains(utis, uti) {
				utis = append(utis, uti)
			}
		}
	}
	if len(utis) == 0 {
		return
	}
	a.recordPreviousHandlers(utis, bundleID)
	label := categoryDisplayName(cat)
	a.fileAssoc.busy = true
	a.bumpFileAssoc()
	go func() {
		var applyErr error
		for _, uti := range utis {
			if err := fileassoc.SetDefaultHandler(uti, bundleID); err != nil && applyErr == nil {
				applyErr = err
			}
		}
		groups := fileassoc.InspectPresets(bundleID)
		a.post(func() {
			a.fileAssoc.busy = false
			a.fileAssoc.groups = groups
			if applyErr != nil {
				a.tell(toast{title: locales.FileTypesFailed(label), detail: applyErr.Error()})
			} else {
				a.tell(toast{tone: toneInfo, title: locales.FileTypesApplied(label)})
			}
			a.bumpFileAssoc()
		})
	}()
}

func (a *App) restoreAllFileAssociations() {
	if !fileassoc.Supported() || a.fileAssoc.busy || !a.fileAssoc.bundle.Registered {
		return
	}
	bundleID := a.fileAssoc.bundle.BundleID
	restoreTargets := map[string]string{}
	for _, g := range a.fileAssoc.groups {
		if !g.IsDefault && !g.Partial {
			continue
		}
		for uti, target := range a.restoreTargetsForPreset(g) {
			if _, exists := restoreTargets[uti]; !exists {
				restoreTargets[uti] = target
			}
		}
	}
	if st := a.fileAssoc.customStatus; st.IsPerch && st.UTI != "" {
		if _, exists := restoreTargets[st.UTI]; !exists {
			if prev := a.settings.PreviousFileHandlers[st.UTI]; prev != "" && !strings.EqualFold(prev, bundleID) {
				restoreTargets[st.UTI] = prev
			} else {
				restoreTargets[st.UTI] = fileassoc.FallbackRestoreBundleID(st.Extension)
			}
		}
	}
	if len(restoreTargets) == 0 {
		return
	}
	customExt := a.fileAssoc.customStatus.Extension
	label := locales.SectionFileTypes()
	a.fileAssoc.busy = true
	a.bumpFileAssoc()
	go func() {
		var applyErr error
		for uti, targetID := range restoreTargets {
			if err := fileassoc.SetDefaultHandler(uti, targetID); err != nil && applyErr == nil {
				applyErr = err
			}
		}
		groups := fileassoc.InspectPresets(bundleID)
		var customStatus fileassoc.ExtensionStatus
		if customExt != "" {
			customStatus = fileassoc.InspectExtension(customExt, bundleID)
		}
		a.post(func() {
			a.fileAssoc.busy = false
			a.fileAssoc.groups = groups
			if customExt != "" {
				a.fileAssoc.customStatus = customStatus
			}
			if applyErr != nil {
				a.tell(toast{title: locales.FileTypesFailed(label), detail: applyErr.Error()})
			} else {
				a.tell(toast{tone: toneInfo, title: locales.FileTypesRestored(label)})
			}
			a.bumpFileAssoc()
		})
	}()
}

func (a *App) applyCustomExtension(raw string) {
	if !fileassoc.Supported() || a.fileAssoc.busy || !a.fileAssoc.bundle.Registered {
		return
	}
	ext := fileassoc.NormalizeExtension(raw)
	if ext == "" {
		a.tell(toast{title: locales.FileTypesInvalidExt()})
		return
	}
	uti := fileassoc.UTIForExtension(ext)
	if uti == "" {
		a.tell(toast{title: locales.FileTypesInvalidExt()})
		return
	}
	bundleID := a.fileAssoc.bundle.BundleID
	a.recordPreviousHandlers([]string{uti}, bundleID)
	label := "." + ext
	a.fileAssoc.busy = true
	a.bumpFileAssoc()
	go func() {
		applyErr := fileassoc.SetDefaultHandler(uti, bundleID)
		status := fileassoc.InspectExtension(ext, bundleID)
		groups := fileassoc.InspectPresets(bundleID)
		a.post(func() {
			a.fileAssoc.busy = false
			a.fileAssoc.customStatus = status
			a.fileAssoc.groups = groups
			if applyErr != nil {
				a.tell(toast{title: locales.FileTypesFailed(label), detail: applyErr.Error()})
			} else {
				a.fileAssoc.customExtSig.Set("")
				a.tell(toast{tone: toneInfo, title: locales.FileTypesApplied(label)})
			}
			a.bumpFileAssoc()
		})
	}()
}

func (a *App) fileAssocSettingsView() {
	a.fileAssoc.initSignals()
	ui.DynamicOn(a.fileAssocRevSig.Get, func(_ uint64) {
		a.fileAssocHeroCard()
		if a.fileAssoc.loaded && !a.fileAssoc.bundle.Registered {
			a.fileAssocNoticeCard(locales.FileTypesNotInstalled())
		}
		a.fileAssocCustomCard()
		for _, cat := range []fileassoc.Category{fileassoc.CategoryDocs, fileassoc.CategoryConfig, fileassoc.CategoryCode} {
			a.fileAssocCategoryGroup(cat)
		}
	})
}

func (a *App) fileAssocHeroCard() {
	activeCount := 0
	canRestore := a.fileAssoc.customStatus.IsPerch
	for _, g := range a.fileAssoc.groups {
		if g.IsDefault {
			activeCount++
		}
		if g.IsDefault || g.Partial {
			canRestore = true
		}
	}
	a.settingsCardElement().Style(s.Padding(16), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			badge := ui.Box().Style(s.Width(36), s.Height(36), s.Radius(9), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center))
			badge.Children(func() { appIconView(36) })
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(locales.FileTypesHeading()).Style(s.FontSize(14), s.FontWeight(600))
					ui.Box().Style(
						s.Height(20),
						s.Padding(0, 8),
						s.Radius(radiusPill),
						s.Align(s.Center),
						s.Justify(s.Center),
						s.Background(func() s.Color {
							if activeCount > 0 {
								return a.activeAccent().Alpha(0.14)
							}
							return a.sidebarPillFill(false)
						}),
					).Children(func() {
						ui.Text(locales.FileTypesActiveCount(activeCount)).Style(
							s.FontSize(smallFontSize-1),
							s.FontWeight(600),
							s.TextColor(func() s.Color {
								if activeCount > 0 {
									return a.activeAccent()
								}
								return a.currentPalette().muted
							}),
						)
					})
				})
				ui.Text(locales.FileTypesSubtitle()).Style(
					s.FontSize(smallFontSize-0.5),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
				)
			})
			if canRestore && a.fileAssoc.bundle.Registered {
				a.settingsGhostButton(locales.FileTypesRestoreAll(), a.restoreAllFileAssociations)
			}
		})
	})
}

func (a *App) fileAssocNoticeCard(message string) {
	a.settingsCardElement().Style(s.Padding(12, 16)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			chromeIconBound(symWarning, 14, func() s.Color { return a.currentPalette().warning })
			ui.Text(message).Style(
				s.Grow(1),
				s.Shrink(1),
				s.MinWidth(0),
				s.FontSize(smallFontSize),
				s.TextColor(func() s.Color { return a.currentPalette().text }),
			)
		})
	})
}

func (a *App) fileAssocCustomCard() {
	disabled := !a.fileAssoc.bundle.Registered || a.fileAssoc.busy
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		a.settingsTitle(locales.FileTypesCustomTitle())
		a.settingsCardElement().Style(s.Padding(12, 16), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.TextInput(a.fileAssoc.customExtSig).
					Placeholder(locales.FileTypesCustomPlaceholder()).
					OnSubmit(func() {
						if !disabled {
							a.applyCustomExtension(a.fileAssoc.customExtSig.Peek())
						}
					}).
					Label(locales.FileTypesCustomTitle()).
					Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Height(30), s.FontSize(smallFontSize+0.5))
				a.settingsGhostButton(locales.FileTypesSetDefault(), func() {
					if !disabled {
						a.applyCustomExtension(a.fileAssoc.customExtSig.Peek())
					}
				}).Disabled(func() bool { return disabled })
			})
			if st := a.fileAssoc.customStatus; st.Extension != "" {
				statusText := locales.FileTypesStatusNone()
				switch {
				case st.IsPerch:
					statusText = locales.FileTypesStatusPerch()
				case st.AppName != "":
					statusText = locales.FileTypesStatusCurrent(st.AppName)
				}
				ui.Text("."+st.Extension+" · "+statusText).Style(
					s.FontSize(smallFontSize-0.5),
					s.TextColor(func() s.Color {
						colors := a.currentPalette()
						if st.IsPerch {
							if colors.added.A != 0 {
								return colors.added
							}
							return colors.accent
						}
						return colors.muted
					}),
				)
			}
		})
	})
}

func (a *App) fileAssocCategoryGroup(cat fileassoc.Category) {
	var rows []fileassoc.GroupStatus
	allEnabled := true
	for _, g := range a.fileAssoc.groups {
		if g.Preset.Category != cat {
			continue
		}
		rows = append(rows, g)
		if !g.IsDefault {
			allEnabled = false
		}
	}
	if len(rows) == 0 {
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 4)).Children(func() {
			ui.Text(categoryDisplayName(cat)).Style(
				s.FontSize(smallFontSize),
				s.FontWeight(600),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
			ui.Spacer()
			if !allEnabled && a.fileAssoc.bundle.Registered {
				a.settingsGhostButton(locales.FileTypesEnableAll(), func() {
					a.applyCategoryAssociations(cat)
				}).Disabled(func() bool { return a.fileAssoc.busy })
			}
		})
		a.settingsCard(func() {
			for index, g := range rows {
				group := g
				ui.Column().Key(group.Preset.ID).Style(s.Width(s.Fill)).Children(func() {
					if index > 0 {
						a.settingsInsetDivider()
					}
					a.fileAssocRow(group)
				})
			}
		})
	})
}

func (a *App) fileAssocRow(g fileassoc.GroupStatus) {
	disabled := !a.fileAssoc.bundle.Registered || a.fileAssoc.busy
	name := presetDisplayName(g.Preset)
	statusText := locales.FileTypesStatusNone()
	statusKind := 0
	switch {
	case g.IsDefault:
		statusText = locales.FileTypesStatusPerch()
		statusKind = 2
	case g.Partial:
		statusText = locales.FileTypesStatusPartial()
		statusKind = 1
	case g.CurrentApp != "":
		statusText = locales.FileTypesStatusCurrent(g.CurrentApp)
	}
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(50), s.Gap(12), s.Padding(10, 16), s.Align(s.Center)).Children(func() {
		a.fileIconView("file."+g.Preset.Extensions[0], 16)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(name).Style(s.FontSize(13.5), s.FontWeight(500), s.MaxLines(1))
				for _, ext := range g.Preset.Extensions {
					ui.Box().Style(
						s.Padding(1, 5),
						s.Radius(5),
						s.Background(func() s.Color { return a.sidebarPillFill(false) }),
					).Children(func() {
						ui.Text("."+ext).Style(
							s.Font("monospace"),
							s.FontSize(smallFontSize-2),
							s.TextColor(func() s.Color { return a.currentPalette().muted }),
						)
					})
				}
			})
			ui.Text(statusText).Style(
				s.FontSize(smallFontSize-0.5),
				s.TextColor(func() s.Color {
					colors := a.currentPalette()
					switch statusKind {
					case 2:
						if colors.added.A != 0 {
							return colors.added
						}
						return colors.accent
					case 1:
						return colors.accent
					default:
						return colors.muted
					}
				}),
			)
		})
		sig := ui.NewSignal(g.IsDefault)
		ui.Watch(sig.Get, func(on bool, _ bool) {
			if on != g.IsDefault {
				a.applyPresetAssociation(g.Preset, on)
			}
		})
		ui.Switch(sig, name).Disabled(func() bool { return disabled })
	})
}
