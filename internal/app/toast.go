package app

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/workspace"
	"github.com/marukolibro/Perch/locales"
)

const (
	toastDuration  time.Duration = 4 * time.Second
	toastWidth     float32       = 340
	toastEdgeSpace float32       = 14
	bytesPerMB     int64         = 1 << 20
)

// toastTone says whether a message reports a problem or only informs.
type toastTone uint8

const (
	toneProblem toastTone = iota
	toneInfo
)

// toast is a short message that floats over the window.
type toast struct {
	title  string
	detail string
	tone   toastTone
}

// tell shows a message that goes away by itself, replacing the last one.
func (a *App) tell(message toast) {
	a.setBrief(message)
	a.briefID++
	a.scheduleBriefEnd(a.briefID)
}

func (a *App) scheduleBriefEnd(id uint64) {
	a.after(toastDuration, func() { a.endBrief(id) })
}

// endBrief removes a message whose time is up, waiting while the pointer rests
// on it so that it can be read.
func (a *App) endBrief(id uint64) {
	if id != a.briefID {
		return
	}
	if a.briefHovered {
		a.scheduleBriefEnd(id)
		return
	}
	a.setBrief(toast{})
}

// openFailure says in plain words why a file did not open.
func openFailure(file string, err error) toast {
	name := filepath.Base(file)
	var tooLarge *workspace.FileTooLargeError
	switch {
	case errors.As(err, &tooLarge):
		return toast{
			title:  locales.FileTooLarge(name),
			detail: locales.FileTooLargeDetail(sizeInMB(tooLarge.Size), sizeInMB(tooLarge.Limit)),
		}
	case errors.Is(err, workspace.ErrBinaryFile):
		return toast{title: locales.NotTextFile(name), detail: locales.NotTextFileDetail()}
	case errors.Is(err, fs.ErrNotExist):
		return toast{title: locales.FileGone(name), detail: locales.FileGoneDetail()}
	case errors.Is(err, fs.ErrPermission):
		return toast{title: locales.CannotRead(name), detail: locales.CheckPermissions()}
	default:
		return toast{title: locales.CouldNotOpen(name), detail: err.Error()}
	}
}

// saveFailure says in plain words why a file was not saved.
func saveFailure(name string, err error) toast {
	if errors.Is(err, workspace.ErrChangedOnDisk) || errors.Is(err, errUnresolvedConflict) {
		return toast{title: locales.ChangedOnDisk(name), detail: locales.ChooseVersion()}
	}
	return toast{title: locales.SaveFailed(name), detail: err.Error()}
}

func sizeInMB(size int64) string {
	return fmt.Sprintf("%d MB", (size+bytesPerMB/2)/bytesPerMB)
}

// toastsView floats the current messages over the bottom corner of the window,
// where they cover no controls and move nothing.
func (a *App) toastsView() {
	hasAny := func() bool {
		return a.briefSig.Get() != (toast{}) || a.noticeSig.Get() != (toast{})
	}
	ui.Show(hasAny, func() {
		ui.Overlay(func() {
			ui.Column().Style(s.Position(s.Absolute), s.Right(toastEdgeSpace), s.Bottom(statusBarHeight+toastEdgeSpace+12), s.Width(toastWidth), s.Gap(8)).Children(func() {
				ui.Show(func() bool { return a.noticeSig.Get() != (toast{}) }, func() {
					a.toastCardView(a.noticeSig, false, func() { a.setNotice(toast{}) })
				})
				ui.Show(func() bool { return a.briefSig.Get() != (toast{}) }, func() {
					ui.OnCleanup(func() { a.briefHovered = false })
					a.toastCardView(a.briefSig, true, func() { a.setBrief(toast{}) })
				})
			})
		})
	})
}

// toastCardView builds a Liquid Glass notification card bound to messageSig.
func (a *App) toastCardView(messageSig *ui.Signal[toast], isBrief bool, dismiss func()) {
	card := ui.Row().Style(
		s.Width(s.Fill),
		s.Gap(10),
		s.Padding(11, 10, 11, 12),
		s.Align(s.Start),
		toastMotionAttrs(),
		s.Dynamic(func() s.Attr { return a.glassOverlayAttr(radiusCard) }),
	)
	if isBrief {
		card.OnHover(func(in bool) { a.briefHovered = in })
	}
	card.Children(func() {
		chromeIconDynamic(
			func() chromeIcon {
				if messageSig.Get().tone == toneInfo {
					return symInfo
				}
				return symAlert
			},
			16,
			func() s.Color {
				if messageSig.Get().tone == toneInfo {
					return a.activeAccent()
				}
				return a.currentPalette().danger
			},
		)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2)).Children(func() {
			ui.Text(func() string { return messageSig.Get().title }).Style(s.FontWeight(600))
			ui.Show(func() bool { return messageSig.Get().detail != "" }, func() {
				ui.Text(func() string { return messageSig.Get().detail }).Style(
					s.FontSize(smallFontSize),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
				)
			})
		})
		button := ui.Box().Style(
			s.Width(20),
			s.Height(20),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.Radius(radiusSmall),
			s.NoShrink(true),
			hoverBg(func() s.Color { return a.currentPalette().glassHover }),
		).Label(locales.Dismiss()).OnClick(dismiss)
		button.Children(func() {
			chromeIconDynamic(func() chromeIcon { return symClose }, 11, func() s.Color { return a.currentPalette().muted })
		})
	})
}
