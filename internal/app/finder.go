package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// The floating finders, quick open and go to symbol, share this shape.
)

const (
	finderWidth      float32 = 600
	finderListHeight float32 = 336
	finderRowHeight  float32 = 32
	finderListInset  float32 = 6
	finderNoteHeight float32 = 88
	finderTopSpace   float32 = 84
)

// finderPanel builds the Spotlight-style Liquid Glass floating panel of a finder.
func (a *App) finderPanel(openSig *ui.Signal[bool], content func()) {
	ui.DialogBase(openSig, func(backdrop ui.Element, panel ui.Element) {
		backdrop.Style(
			s.Background(s.RGBA(0, 0, 0, 0.16)),
			s.Justify(s.Start),
			s.Padding(finderTopSpace, 0, 0, 0),
		)
		panel.Style(
			s.Width(finderWidth),
			s.Overflow(s.Clip),
			panelMotionAttrs(),
			s.Dynamic(func() s.Attr { return a.glassOverlayAttr(radiusDialog) }),
		)
		content()
	})
}

// finderMoveShortcuts moves a finder's choice with Up and Down.
func finderMoveShortcuts(move func(int)) {
	ui.Shortcut(0, ui.KeyDown, func() {
		move(1)
	})
	ui.Shortcut(0, ui.KeyUp, func() {
		move(-1)
	})
}

// finderRow builds one row of a finder, highlighted when it is chosen.
func (a *App) finderRow(chosenFn func() int, index int) ui.Element {
	return ui.Row().Style(
		s.Width(s.Fill),
		s.Height(finderRowHeight),
		s.Gap(9),
		s.Padding(0, 10),
		s.Radius(radiusControl),
		s.Align(s.Center),
		s.Background(func() s.Color {
			if index == chosenFn() {
				return a.currentPalette().accent.Alpha(0.14)
			}
			return s.Transparent
		}),
		hoverBg(func() s.Color {
			if index == chosenFn() {
				return a.currentPalette().accent.Alpha(0.14)
			}
			return a.currentPalette().glassHover
		}),
	)
}

// finderHeightFor fits a finder's list to its rows, up to its full height.
func finderHeightFor(rows int) float32 {
	return min(finderListHeight, float32(rows)*finderRowHeight+2*finderListInset)
}

// finderNote says why a finder shows no rows, with a hint when it has one.
func (a *App) finderNote(message string, detail string) {
	ui.Column().Style(s.Width(s.Fill), s.Height(finderNoteHeight), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.Padding(0, 24)).Children(func() {
		ui.Text(message).Style(s.TextColor(func() s.Color { return a.currentPalette().muted }), s.MaxLines(2))
		if detail != "" {
			ui.Text(detail).Style(s.FontSize(smallFontSize-1), s.TextColor(func() s.Color { return a.currentPalette().muted }), s.MaxLines(2))
		}
	})
}
