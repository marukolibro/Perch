package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/marukolibro/Perch/locales"
)

const (
	updaterFileName                 = "updater.json"
	updaterCheckInterval            = 24 * time.Hour
	updaterStartupDelay             = 8 * time.Second
	updaterProgressThrottle         = 60 * time.Millisecond
	perchReleasesURL                = "https://github.com/marukolibro/Perch/releases"
	updaterHeroIconSize     float32 = 52
)

// updaterPhase tracks the in-app software update flow rendered inside Settings.
type updaterPhase uint8

const (
	updaterIdle updaterPhase = iota
	updaterChecking
	updaterUpToDate
	updaterAvailable
	updaterDownloading
	updaterInstalling
	updaterReady
	updaterError
	updaterUnavailable
)

// updateCandidate is a newer signed release returned by the updater backend.
type updateCandidate struct {
	version string
	notes   string
	date    time.Time
	install func(ctx context.Context, progress func(downloaded, total int64)) error
}

// updaterBackend abstracts mygo.Updater and mygo.App so production runs talk to
// GitHub Releases with Ed25519 signature verification while tests drive every
// transition deterministically without network access.
type updaterBackend struct {
	enabled  func() bool
	version  func() string
	check    func(ctx context.Context) (*updateCandidate, error)
	relaunch func()
}

func liveUpdaterBackend() *updaterBackend {
	return &updaterBackend{
		enabled: mygo.Updater.Enabled,
		version: mygo.App.Version,
		check: func(ctx context.Context) (*updateCandidate, error) {
			up, err := mygo.Updater.Check(ctx)
			if err != nil || up == nil {
				return nil, err
			}
			return &updateCandidate{
				version: up.Version,
				notes:   up.Notes,
				date:    up.Date,
				install: up.Install,
			}, nil
		},
		relaunch: func() { mygo.App.Relaunch() },
	}
}

type updaterPrefs struct {
	AutomaticChecks    bool      `json:"automaticChecks"`
	AutomaticDownloads bool      `json:"automaticDownloads"`
	LastCheck          time.Time `json:"lastCheck,omitempty"`
	SkippedVersion     string    `json:"skippedVersion,omitempty"`
}

func defaultUpdaterPrefs() updaterPrefs {
	return updaterPrefs{
		AutomaticChecks:    true,
		AutomaticDownloads: false,
	}
}

type updaterSnapshot struct {
	enabled            bool
	version            string
	phase              updaterPhase
	availableVersion   string
	notes              string
	releaseDate        time.Time
	downloaded         int64
	total              int64
	errMsg             string
	installFailed      bool
	lastCheck          time.Time
	automaticChecks    bool
	automaticDownloads bool
}

// updaterController manages signed background checks, manual checks, progress
// tracking, and preference persistence entirely inside Perch's Liquid Glass UI
// without spawning an external legacy dialog window.
type updaterController struct {
	mu            sync.Mutex
	backend       *updaterBackend
	prefsFile     string
	prefs         updaterPrefs
	enabled       bool
	enabledCached bool
	phase         updaterPhase
	candidate     *updateCandidate
	downloaded    int64
	total         int64
	errMsg        string
	installFailed bool
	cancel        context.CancelFunc
	onChange      func()
	bgStarted     bool
	stopBG        chan struct{}
	revSig        *ui.Signal[uint64]
}

func newUpdaterController(backend *updaterBackend) *updaterController {
	return &updaterController{
		backend: backend,
		prefs:   defaultUpdaterPrefs(),
		revSig:  ui.NewSignal[uint64](0),
	}
}

func (u *updaterController) initSignals() {
	if u.revSig == nil {
		u.revSig = ui.NewSignal[uint64](0)
	}
}

func (u *updaterController) bump() {
	if u == nil {
		return
	}
	u.initSignals()
	u.revSig.Set(u.revSig.Peek() + 1)
}

func (u *updaterController) configure(prefsFile string, onChange func()) {
	u.mu.Lock()
	u.prefsFile = prefsFile
	u.onChange = onChange
	u.prefs = loadUpdaterPrefs(prefsFile)
	u.mu.Unlock()
	u.refreshEnabled()
}

func (u *updaterController) refreshEnabled() bool {
	enabled := false
	if u.backend != nil && u.backend.enabled != nil {
		enabled = u.backend.enabled()
	}
	u.mu.Lock()
	u.enabled = enabled
	u.enabledCached = true
	u.mu.Unlock()
	return enabled
}

func (u *updaterController) notify() {
	u.mu.Lock()
	fn := u.onChange
	u.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (u *updaterController) startBackground() {
	u.mu.Lock()
	if u.bgStarted {
		u.mu.Unlock()
		return
	}
	u.bgStarted = true
	stop := make(chan struct{})
	u.stopBG = stop
	u.mu.Unlock()

	go func() {
		timer := time.NewTimer(updaterStartupDelay)
		defer timer.Stop()
		select {
		case <-stop:
			return
		case <-timer.C:
		}
		u.maybeBackgroundCheck()
		ticker := time.NewTicker(updaterCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				u.maybeBackgroundCheck()
			}
		}
	}()
}

func (u *updaterController) maybeBackgroundCheck() {
	if !u.refreshEnabled() {
		return
	}
	u.mu.Lock()
	auto := u.prefs.AutomaticChecks
	last := u.prefs.LastCheck
	busy := u.phase == updaterChecking || u.phase == updaterDownloading || u.phase == updaterInstalling || u.phase == updaterReady
	u.mu.Unlock()
	if !auto || busy {
		return
	}
	if !last.IsZero() && time.Since(last) < updaterCheckInterval {
		return
	}
	u.check(false)
}

func (u *updaterController) checkManual() {
	u.check(true)
}

func (u *updaterController) check(manual bool) {
	if u == nil || u.backend == nil || u.backend.check == nil {
		return
	}
	u.mu.Lock()
	if u.phase == updaterDownloading || u.phase == updaterInstalling || u.phase == updaterReady {
		u.mu.Unlock()
		return
	}
	if u.phase == updaterChecking {
		u.mu.Unlock()
		return
	}
	u.mu.Unlock()

	if !u.refreshEnabled() {
		if manual {
			u.mu.Lock()
			u.phase = updaterUnavailable
			u.errMsg = ""
			u.installFailed = false
			u.mu.Unlock()
			u.notify()
		}
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	u.mu.Lock()
	if u.cancel != nil {
		u.cancel()
	}
	u.cancel = cancel
	if manual {
		u.phase = updaterChecking
		u.errMsg = ""
		u.installFailed = false
	}
	u.mu.Unlock()
	if manual {
		u.notify()
	}

	go func() {
		cand, err := u.backend.check(ctx)
		now := time.Now().UTC()

		u.mu.Lock()
		u.cancel = nil
		if errors.Is(err, context.Canceled) {
			if u.candidate != nil {
				u.phase = updaterAvailable
			} else {
				u.phase = updaterIdle
			}
			u.mu.Unlock()
			u.notify()
			return
		}
		if err != nil {
			if manual {
				u.phase = updaterError
				u.errMsg = friendlyUpdaterError(err)
				u.installFailed = false
			}
			u.mu.Unlock()
			if manual {
				u.notify()
			}
			return
		}

		u.prefs.LastCheck = now
		prefsFile := u.prefsFile
		autoDownload := u.prefs.AutomaticDownloads

		if cand == nil {
			u.candidate = nil
			if manual || u.phase == updaterChecking {
				u.phase = updaterUpToDate
			}
			prefs := u.prefs
			u.mu.Unlock()
			saveUpdaterPrefs(prefsFile, prefs)
			u.notify()
			return
		}

		if !manual && u.prefs.SkippedVersion == cand.version {
			prefs := u.prefs
			u.mu.Unlock()
			saveUpdaterPrefs(prefsFile, prefs)
			return
		}

		if manual && u.prefs.SkippedVersion == cand.version {
			u.prefs.SkippedVersion = ""
		}
		u.candidate = cand
		u.phase = updaterAvailable
		u.errMsg = ""
		u.installFailed = false
		prefs := u.prefs
		u.mu.Unlock()

		saveUpdaterPrefs(prefsFile, prefs)
		u.notify()

		if !manual && autoDownload {
			u.downloadAndInstall()
		}
	}()
}

func (u *updaterController) downloadAndInstall() {
	if u == nil {
		return
	}
	u.mu.Lock()
	cand := u.candidate
	if cand == nil || cand.install == nil || u.phase == updaterDownloading || u.phase == updaterInstalling || u.phase == updaterReady {
		u.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	if u.cancel != nil {
		u.cancel()
	}
	u.cancel = cancel
	u.phase = updaterDownloading
	u.downloaded = 0
	u.total = 0
	u.errMsg = ""
	u.installFailed = false
	u.mu.Unlock()
	u.notify()

	go func() {
		var lastReport time.Time
		err := cand.install(ctx, func(downloaded, total int64) {
			now := time.Now()
			u.mu.Lock()
			u.downloaded = downloaded
			u.total = total
			finished := total > 0 && downloaded >= total
			if finished {
				u.phase = updaterInstalling
			}
			shouldNotify := finished || lastReport.IsZero() || now.Sub(lastReport) >= updaterProgressThrottle
			if shouldNotify {
				lastReport = now
			}
			u.mu.Unlock()
			if shouldNotify {
				u.notify()
			}
		})

		u.mu.Lock()
		u.cancel = nil
		switch {
		case err == nil:
			u.phase = updaterReady
			u.errMsg = ""
			u.installFailed = false
		case errors.Is(err, context.Canceled):
			u.phase = updaterAvailable
			u.downloaded = 0
			u.total = 0
		default:
			u.phase = updaterError
			u.errMsg = friendlyUpdaterError(err)
			u.installFailed = true
		}
		u.mu.Unlock()
		u.notify()
	}()
}

func (u *updaterController) cancelActive() {
	if u == nil {
		return
	}
	u.mu.Lock()
	cancel := u.cancel
	u.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (u *updaterController) skipAvailable() {
	if u == nil {
		return
	}
	u.mu.Lock()
	if u.candidate == nil {
		u.mu.Unlock()
		return
	}
	u.prefs.SkippedVersion = u.candidate.version
	u.candidate = nil
	u.phase = updaterIdle
	u.errMsg = ""
	prefs := u.prefs
	prefsFile := u.prefsFile
	u.mu.Unlock()
	saveUpdaterPrefs(prefsFile, prefs)
	u.bump()
	u.notify()
}

func (u *updaterController) relaunch() {
	if u == nil || u.backend == nil || u.backend.relaunch == nil {
		return
	}
	u.backend.relaunch()
}

func (u *updaterController) setAutomaticChecks(on bool) {
	if u == nil {
		return
	}
	u.mu.Lock()
	u.prefs.AutomaticChecks = on
	prefs := u.prefs
	prefsFile := u.prefsFile
	u.mu.Unlock()
	saveUpdaterPrefs(prefsFile, prefs)
	u.bump()
	u.notify()
}

func (u *updaterController) setAutomaticDownloads(on bool) {
	if u == nil {
		return
	}
	u.mu.Lock()
	u.prefs.AutomaticDownloads = on
	prefs := u.prefs
	prefsFile := u.prefsFile
	u.mu.Unlock()
	saveUpdaterPrefs(prefsFile, prefs)
	u.bump()
	u.notify()
}

func (u *updaterController) availableVersion() string {
	if u == nil {
		return ""
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.candidate == nil {
		return ""
	}
	switch u.phase {
	case updaterAvailable, updaterDownloading, updaterInstalling, updaterReady:
		return strings.TrimSpace(u.candidate.version)
	default:
		return ""
	}
}

func (u *updaterController) snapshot() updaterSnapshot {
	if u == nil {
		return updaterSnapshot{phase: updaterUnavailable}
	}
	u.mu.Lock()
	if !u.enabledCached && u.backend != nil && u.backend.enabled != nil {
		u.enabled = u.backend.enabled()
		u.enabledCached = true
	}
	snap := updaterSnapshot{
		enabled:            u.enabled,
		phase:              u.phase,
		downloaded:         u.downloaded,
		total:              u.total,
		errMsg:             u.errMsg,
		installFailed:      u.installFailed,
		lastCheck:          u.prefs.LastCheck,
		automaticChecks:    u.prefs.AutomaticChecks,
		automaticDownloads: u.prefs.AutomaticDownloads,
	}
	if u.backend != nil && u.backend.version != nil {
		snap.version = strings.TrimSpace(u.backend.version())
	}
	if u.candidate != nil {
		snap.availableVersion = strings.TrimSpace(u.candidate.version)
		snap.notes = strings.TrimSpace(u.candidate.notes)
		snap.releaseDate = u.candidate.date
	}
	u.mu.Unlock()
	if !snap.enabled && snap.phase == updaterIdle {
		snap.phase = updaterUnavailable
	}
	return snap
}

func loadUpdaterPrefs(file string) updaterPrefs {
	prefs := defaultUpdaterPrefs()
	if file == "" {
		return prefs
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return prefs
	}
	if err := json.Unmarshal(data, &prefs); err != nil {
		slog.Warn("read updater preferences", "file", file, "error", err)
		return defaultUpdaterPrefs()
	}
	return prefs
}

func saveUpdaterPrefs(file string, prefs updaterPrefs) {
	if file == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		slog.Warn("create updater folder", "file", file, "error", err)
		return
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return
	}
	if err := os.WriteFile(file, append(data, '\n'), 0o600); err != nil {
		slog.Warn("write updater preferences", "file", file, "error", err)
	}
}

func (a *App) updaterAvailableVersion() string {
	return a.updater.availableVersion()
}

func (a *App) appVersionShort() string {
	v := ""
	if a.updater != nil && a.updater.backend != nil && a.updater.backend.version != nil {
		v = strings.TrimSpace(a.updater.backend.version())
	}
	if v == "" {
		return "dev"
	}
	if !strings.HasPrefix(v, "v") {
		return "v" + v
	}
	return v
}

func formatVersionTag(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	if !strings.HasPrefix(v, "v") {
		return "v" + v
	}
	return v
}

func formatVersionLabel(v string) string {
	tag := formatVersionTag(v)
	if tag == "" {
		return locales.CurrentVersionDev()
	}
	return locales.CurrentVersion(tag)
}

func formatMegabytes(bytes int64) string {
	if bytes <= 0 {
		return "0.0 MB"
	}
	mb := float64(bytes) / (1024 * 1024)
	if mb < 0.1 {
		return fmt.Sprintf("%.0f KB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%.1f MB", mb)
}

// updateAvailableDot paints a subtle accent badge on the Settings gear when a
// signed release is waiting to be installed or relaunched.
func (a *App) updateAvailableDot() {
	ui.Show(func() bool {
		a.updaterRevSig.Get()
		if a.updater == nil {
			return false
		}
		a.updater.initSignals()
		a.updater.revSig.Get()
		return a.updaterAvailableVersion() != ""
	}, func() {
		ui.Box().Style(
			s.Position(s.Absolute),
			s.Top(3),
			s.Right(3),
			s.Width(6),
			s.Height(6),
			s.Radius(3),
			s.Background(a.activeAccent),
		).PassThrough(true)
	})
}

// updatesSettingsView renders Perch's native Liquid Glass software update
// experience inline inside Settings — replacing the legacy external dialog.
func (a *App) updatesSettingsView() {
	type updaterViewState struct {
		u    *updaterController
		snap updaterSnapshot
	}
	ui.DynamicOn(func() updaterViewState {
		a.updaterRevSig.Get()
		u := a.updater
		if u != nil {
			u.initSignals()
			u.revSig.Get()
		}
		return updaterViewState{u: u, snap: u.snapshot()}
	}, func(st updaterViewState) {
		u, snap := st.u, st.snap
		a.updaterHeroCard(u, snap)
		if u != nil {
			autoCheckSig := ui.NewSignal(snap.automaticChecks)
			autoDownloadSig := ui.NewSignal(snap.automaticDownloads)
			ui.Watch(autoCheckSig.Get, func(on bool, _ bool) {
				if on != snap.automaticChecks {
					u.setAutomaticChecks(on)
				}
			})
			ui.Watch(autoDownloadSig.Get, func(on bool, _ bool) {
				if on != snap.automaticDownloads {
					u.setAutomaticDownloads(on)
				}
			})
			a.settingsGroup("",
				settingLine{
					label:  locales.SettingAutoCheckUpdates(),
					detail: locales.SettingAutoCheckDetail(),
					control: func() {
						ui.Switch(autoCheckSig, locales.SettingAutoCheckUpdates())
					},
				},
				settingLine{
					label:  locales.SettingAutoDownloadUpdates(),
					detail: locales.SettingAutoDownloadDetail(),
					control: func() {
						ui.Switch(autoDownloadSig, locales.SettingAutoDownloadUpdates())
					},
				},
			)
		}
	})

	ui.DynamicOn(func() string {
		a.cliCheckedSig.Get()
		return a.cliPathSig.Get()
	}, func(cliPath string) {
		cliInstalled := cliPath != ""
		cliDetail := locales.SettingCLIDetail()
		cliAction := locales.CliActionInstall()
		if cliInstalled {
			cliDetail = locales.SettingCLIInstalledDetail(cliPath)
			cliAction = locales.CliActionUninstall()
		}
		cliBusyFn := func() bool {
			return a.desktop != nil && a.desktop.cliBusy
		}
		a.settingsGroup("",
			settingLine{
				label:  locales.SettingCLILabel(),
				detail: cliDetail,
				control: func() {
					a.settingsGhostButton(cliAction, func() {
						if a.desktop != nil && !cliBusyFn() {
							a.desktop.toggleCLIInstall(a, cliInstalled)
						}
					}).Disabled(func() bool {
						return a.desktop == nil || cliBusyFn()
					})
				},
			},
			settingLine{
				label:  locales.UpdateSourceLabel(),
				detail: locales.UpdateSourceDetail(),
				control: func() {
					a.settingsGhostButton(locales.UpdateViewReleases(), func() {
						ui.Current().OpenURL(perchReleasesURL)
					})
				},
			},
		)
	})
}

func (a *App) updaterHeroCard(u *updaterController, snap updaterSnapshot) {
	emeraldFn := func() s.Color {
		if emerald := a.currentPalette().added; emerald.A != 0 {
			return emerald
		}
		return s.Hex("#129b58")
	}

	card := a.settingsCardElement()
	switch snap.phase {
	case updaterAvailable, updaterDownloading, updaterInstalling:
		card.Style(s.BorderWidth(1), s.BorderColor(func() s.Color { return a.activeAccent().Alpha(0.36) }))
	case updaterReady:
		card.Style(s.BorderWidth(1), s.BorderColor(func() s.Color { return emeraldFn().Alpha(0.42) }))
	case updaterError:
		card.Style(s.BorderWidth(1), s.BorderColor(func() s.Color { return a.currentPalette().warning.Alpha(0.40) }))
	}

	card.Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(18, 18, 16, 18), s.Gap(16), s.Align(s.Center)).Children(func() {
			a.updaterHeroIcon(snap, emeraldFn)
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				a.updaterHeroHeadline(snap, emeraldFn)
				a.updaterHeroSubtitle(snap)
			})
			a.updaterHeroAction(u, snap)
		})

		if snap.phase == updaterDownloading || snap.phase == updaterInstalling {
			a.settingsInsetDivider()
			a.updaterProgressSection(snap)
		}

		if (snap.phase == updaterAvailable || snap.phase == updaterReady) && snap.notes != "" {
			a.settingsInsetDivider()
			a.updaterReleaseNotesSection(u, snap)
		} else if snap.phase == updaterAvailable && u != nil {
			a.settingsInsetDivider()
			ui.Row().Style(s.Width(s.Fill), s.Padding(10, 18, 12, 18), s.Align(s.Center)).Children(func() {
				ui.Spacer()
				a.settingsGhostButton(locales.UpdateSkipVersion(), func() {
					u.skipAvailable()
				})
			})
		}
	})
}

func (a *App) updaterHeroIcon(snap updaterSnapshot, emeraldFn func() s.Color) {
	wrap := ui.Box().Style(s.Width(updaterHeroIconSize), s.Height(updaterHeroIconSize), s.NoShrink(true))
	wrap.Children(func() {
		iconWrap := ui.Box().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(12),
			s.Shadow(func() s.BoxShadow {
				if a.currentLook().theme.Dark {
					return s.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: s.RGBA(0, 0, 0, 0.45)}
				}
				return s.BoxShadow{X: 0, Y: 4, Blur: 12, Spread: 0, Color: s.RGBA(15, 23, 42, 0.22)}
			}),
		)
		iconWrap.Children(func() {
			appIconView(updaterHeroIconSize)
		})

		switch snap.phase {
		case updaterUpToDate, updaterReady:
			badge := ui.Box().Style(
				s.Position(s.Absolute), s.Right(-3), s.Bottom(-3),
				s.Width(19), s.Height(19), s.Radius(9.5),
				s.Align(s.Center), s.Justify(s.Center),
				s.Background(emeraldFn),
				s.BorderWidth(2),
				s.BorderColor(a.settingsCardBackground),
			)
			badge.Children(func() {
				chromeIconView(symCheck, 10.5, s.Hex("#ffffff"))
			})
		case updaterAvailable:
			badge := ui.Box().Style(
				s.Position(s.Absolute), s.Right(-3), s.Bottom(-3),
				s.Width(19), s.Height(19), s.Radius(9.5),
				s.Align(s.Center), s.Justify(s.Center),
				s.Background(a.activeAccent),
				s.BorderWidth(2),
				s.BorderColor(a.settingsCardBackground),
			)
			badge.Children(func() {
				chromeIconBound(symDownload, 10.5, func() s.Color { return a.currentPalette().accentText })
			})
		case updaterError:
			badge := ui.Box().Style(
				s.Position(s.Absolute), s.Right(-3), s.Bottom(-3),
				s.Width(19), s.Height(19), s.Radius(9.5),
				s.Align(s.Center), s.Justify(s.Center),
				s.Background(func() s.Color { return a.currentPalette().warning }),
				s.BorderWidth(2),
				s.BorderColor(a.settingsCardBackground),
			)
			badge.Children(func() {
				chromeIconView(symWarning, 10.5, s.Hex("#ffffff"))
			})
		}
	})
}

func friendlyUpdaterError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	for _, prefix := range []string{
		"mygo: checking for updates: ",
		"mygo: installing update: ",
		"mygo: ",
	} {
		msg = strings.TrimPrefix(msg, prefix)
	}
	return msg
}

func (a *App) updaterHeroHeadline(snap updaterSnapshot, emeraldFn func() s.Color) {
	title := formatVersionLabel(snap.version)
	badgeText := ""
	badgeColorFn := func() s.Color { return a.currentPalette().muted }

	switch snap.phase {
	case updaterChecking:
		title = locales.UpdateCheckingTitle()
	case updaterUpToDate:
		title = locales.UpdateUpToDateTitle()
		badgeText = locales.UpdateUpToDateBadge()
		badgeColorFn = emeraldFn
	case updaterAvailable:
		ver := formatVersionTag(snap.availableVersion)
		title = locales.UpdateAvailableTitle(ver)
	case updaterDownloading:
		title = locales.UpdateDownloadingTitle(formatVersionTag(snap.availableVersion))
	case updaterInstalling:
		title = locales.UpdateInstallingTitle(formatVersionTag(snap.availableVersion))
	case updaterReady:
		title = locales.UpdateReadyTitle(formatVersionTag(snap.availableVersion))
		badgeText = locales.UpdateReadyBadge()
		badgeColorFn = emeraldFn
	case updaterError:
		if snap.installFailed {
			title = locales.UpdateInstallErrorTitle()
		} else {
			title = locales.UpdateErrorTitle()
		}
	case updaterUnavailable:
		if snap.version == "" {
			title = locales.CurrentVersionDev()
		} else {
			title = locales.UpdateUnavailableTitle()
		}
	}

	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		if snap.phase == updaterChecking || snap.phase == updaterInstalling {
			ui.Spinner().Style(s.Width(14), s.Height(14), s.NoShrink(true))
		}
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(600), s.LetterSpacing(-0.15))
		if badgeText != "" {
			a.statusPill(badgeText, badgeColorFn)
		}
	})
}

func (a *App) updaterHeroSubtitle(snap updaterSnapshot) {
	detail := ""
	isWarning := false

	switch snap.phase {
	case updaterChecking:
		detail = locales.UpdateCheckingDetail()
	case updaterUpToDate, updaterIdle:
		ver := formatVersionLabel(snap.version)
		if !snap.lastCheck.IsZero() {
			detail = ver + "  ·  " + locales.UpdateLastChecked(snap.lastCheck.Local().Format("2006-01-02 15:04"))
		} else {
			detail = ver + "  ·  " + locales.UpdateSignedDetail()
		}
	case updaterAvailable:
		cur := formatVersionTag(snap.version)
		next := formatVersionTag(snap.availableVersion)
		if cur != "" && next != "" {
			detail = cur + " → " + next
		} else {
			detail = locales.UpdateAvailableDetail(next)
		}
		if !snap.releaseDate.IsZero() {
			detail += "  ·  " + snap.releaseDate.Local().Format("2006-01-02")
		}
	case updaterDownloading:
		cur := formatVersionTag(snap.version)
		next := formatVersionTag(snap.availableVersion)
		if cur != "" && next != "" {
			detail = cur + " → " + next
		}
		if snap.total > 0 {
			pct := min(100, int(snap.downloaded*100/snap.total))
			if detail != "" {
				detail += fmt.Sprintf("  ·  %d%%", pct)
			} else {
				detail = fmt.Sprintf("%d%%", pct)
			}
		} else if detail == "" {
			detail = locales.UpdateCheckingDetail()
		}
	case updaterInstalling:
		detail = locales.UpdateInstallingDetail()
	case updaterReady:
		detail = locales.UpdateReadyDetail()
	case updaterError:
		detail = snap.errMsg
		isWarning = true
	case updaterUnavailable:
		detail = locales.UpdateDevDetail()
	}

	if detail != "" {
		ui.Text(detail).Style(s.FontSize(smallFontSize-0.5), s.TextColor(func() s.Color {
			colors := a.currentPalette()
			if isWarning {
				return colors.warning
			}
			return colors.muted
		}))
	}
}

func (a *App) updaterHeroAction(u *updaterController, snap updaterSnapshot) {
	canCheck := u != nil && u.backend != nil && u.backend.check != nil
	switch snap.phase {
	case updaterChecking, updaterDownloading:
		a.glassActionButton(locales.Cancel(), func() {
			if u != nil {
				u.cancelActive()
			}
		})
	case updaterInstalling:
		// Non-cancellable atomic verification/replacement step.
	case updaterAvailable:
		a.glassTintButton(locales.UpdateInstallNow(), func() {
			if u != nil {
				u.downloadAndInstall()
			}
		})
	case updaterReady:
		a.glassTintButton(locales.UpdateRelaunchNow(), func() {
			if u != nil {
				u.relaunch()
			}
		})
	case updaterError:
		a.glassTintButton(locales.UpdateRetry(), func() {
			if u == nil {
				return
			}
			if snap.installFailed && snap.availableVersion != "" {
				u.downloadAndInstall()
			} else {
				u.checkManual()
			}
		})
	default:
		a.glassActionButton(locales.CheckForUpdates(), func() {
			if canCheck {
				u.checkManual()
			}
		}).Disabled(!canCheck)
	}
}

func (a *App) updaterProgressSection(snap updaterSnapshot) {
	pct := float32(0)
	if snap.phase == updaterInstalling {
		pct = 100
	} else if snap.total > 0 {
		pct = min(100, max(2, float32(snap.downloaded)*100/float32(snap.total)))
	}

	ui.Column().Style(s.Width(s.Fill), s.Padding(12, 18, 16, 18), s.Gap(8)).Children(func() {
		track := ui.Box().Style(
			s.Width(s.Fill),
			s.Height(6),
			s.Radius(3),
			s.Background(func() s.Color { return a.sidebarPillFill(false) }),
			s.Overflow(s.Clip),
		)
		track.Children(func() {
			if pct > 0 {
				ui.Box().Style(s.Height(s.Fill), s.Width(s.Percent(pct)), s.Radius(3), s.Background(a.activeAccent))
			} else {
				ui.Box().Style(s.Height(s.Fill), s.Width(s.Percent(28)), s.Radius(3), s.Background(func() s.Color { return a.activeAccent().Alpha(0.72) }))
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			left := locales.UpdateInstallingDetail()
			if snap.phase == updaterDownloading {
				left = locales.UpdateSourceDetail()
			}
			ui.Text(left).Style(s.FontSize(smallFontSize-1), s.TextColor(func() s.Color { return a.currentPalette().muted }))
			ui.Spacer()
			if snap.total > 0 {
				right := fmt.Sprintf("%s / %s", formatMegabytes(snap.downloaded), formatMegabytes(snap.total))
				ui.Text(right).Style(s.Font("monospace"), s.FontSize(smallFontSize-1), s.TextColor(func() s.Color { return a.currentPalette().muted }))
			}
		})
	})
}

func (a *App) updaterReleaseNotesSection(u *updaterController, snap updaterSnapshot) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(12, 18, 16, 18), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(locales.UpdateReleaseNotes()).Style(
				s.FontSize(smallFontSize),
				s.FontWeight(600),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
			ui.Spacer()
			if snap.phase == updaterAvailable && u != nil {
				a.settingsGhostButton(locales.UpdateSkipVersion(), func() {
					u.skipAvailable()
				})
			}
		})
		well := ui.Box().Style(
			s.Width(s.Fill),
			s.Radius(radiusControl),
			s.Background(a.settingsRecessedBackground),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color { return a.currentPalette().border.Alpha(0.75) }),
			s.Overflow(s.Clip),
		)
		well.Children(func() {
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(152)).Children(func() {
				ui.Box().Style(s.Width(s.Fill), s.Padding(10, 12)).Children(func() {
					ui.DynamicOn(a.hoverOptions, func(opts *markdown.Options) {
						markdown.View(snap.notes, opts).Style(s.Width(s.Fill))
					})
				})
			})
		})
	})
}

func (a *App) statusPill(label string, toneFn func() s.Color) {
	ui.Box().Style(
		s.Padding(2, 8),
		s.Radius(radiusPill),
		s.Background(func() s.Color { return toneFn().Alpha(0.14) }),
		s.NoShrink(true),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(smallFontSize-1), s.FontWeight(600), s.TextColor(toneFn), s.MaxLines(1))
	})
}
