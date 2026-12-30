package app

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/marukolibro/Perch/locales"
)

const (
	tocPopoverWidth     float32 = 276
	tocPopoverMaxHeight float32 = 340
	tocLevelIndent      float32 = 12
)

// markdownTOCButton renders the Table of Contents trigger on the Markdown
// path bar and its floating heading popover.
func (a *App) markdownTOCButton(d *document) {
	btn := a.pathBarButton(symOutline, locales.TableOfContents(), func() bool { return d.tocOpenSig.Get() }, func() {
		d.setTocOpen(!d.tocOpen)
	})
	ui.Effect(func() {
		if d.tocOpenSig.Get() {
			a.pathPopover = d.tocOpenSig
		} else if a.pathPopover == d.tocOpenSig {
			a.pathPopover = nil
		}
	})
	ui.Popover(btn, d.tocOpenSig, func(_ ui.Element) {
		a.markdownTOCPopoverView(d)
	})
}

func (a *App) markdownTOCPopoverView(d *document) {
	headings := a.markdownHeadingsFor(d)
	ui.Column().Style(s.Width(tocPopoverWidth), s.Gap(2), s.Padding(4)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(4, 8, 6, 8), s.Align(s.Center)).Children(func() {
			ui.Text(locales.TableOfContents()).Style(
				s.FontSize(smallFontSize-1),
				s.FontWeight(600),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
			)
			ui.Spacer()
			if len(headings) > 0 {
				ui.Text(intLabel(len(headings))).Style(
					s.FontSize(smallFontSize-2),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
				)
			}
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(0, 4, 2, 4), s.Background(func() s.Color { return a.currentPalette().border.Alpha(0.7) }))
		if len(headings) == 0 {
			ui.Text(locales.NoHeadings()).Style(
				s.FontSize(smallFontSize),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.Padding(8, 8),
			)
			return
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(tocPopoverMaxHeight)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
				for _, sym := range headings {
					a.markdownTOCRowView(d, sym)
				}
			})
		})
	})
}

func (a *App) markdownTOCRowView(d *document, sym outlineSymbol) {
	depth := max(0, sym.level-1)
	padLeft := 8 + float32(depth)*tocLevelIndent
	slug := markdown.Slug(sym.name)
	activeFn := func() bool {
		return slug != "" && d.anchorSig.Get() == slug
	}
	row := ui.ButtonBase().Style(
		s.Width(s.Fill),
		s.Padding(5, 8, 5, padLeft),
		s.Radius(radiusSmall),
		s.Justify(s.Start),
		s.Align(s.Center),
		s.Gap(6),
		ui.Animate(motionMicro),
		s.Dynamic(func() s.Attr {
			if activeFn() {
				return s.Background(a.activeAccent().Alpha(0.11))
			}
			return s.Attr{}
		}),
		hoverBg(func() s.Color {
			if activeFn() {
				return a.activeAccent().Alpha(0.14)
			}
			return a.currentPalette().glassHover
		}),
	).Role(ui.RoleButton).Label(sym.name).OnClick(func() {
		d.setTocOpen(false)
		a.jumpToMarkdownHeading(d, sym)
	})
	weight := 400
	muted := false
	switch {
	case sym.level <= 1:
		weight = 600
	case sym.level == 2:
		weight = 500
	case sym.level >= 4:
		muted = true
	}
	row.Children(func() {
		ui.Show(activeFn, func() {
			ui.Box().Style(s.Width(2), s.Height(12), s.Radius(1), s.NoShrink(true), s.Background(a.activeAccent)).AccessHidden(true)
		})
		ui.Text(sym.name).Style(
			s.FontSize(smallFontSize),
			s.FontWeight(func() s.Weight {
				if activeFn() {
					return 600
				}
				return s.Weight(weight)
			}),
			s.TextColor(func() s.Color {
				if activeFn() {
					return a.activeAccent()
				}
				if muted {
					return a.currentPalette().muted
				}
				return a.currentPalette().text
			}),
			s.MaxLines(1),
			s.Shrink(1),
		)
	})
}

// markdownHeadingsFor returns the document's headings, reusing the breadcrumb
// parse when up to date.
func (a *App) markdownHeadingsFor(d *document) []outlineSymbol {
	if d == nil || d.editor == nil || !d.isMarkdown() {
		return nil
	}
	if a.breadcrumbMatches(d) && a.breadcrumb.version == d.editor.Buffer.Version() && len(a.breadcrumb.symbols) > 0 {
		return a.breadcrumb.symbols
	}
	return markdownOutlineSymbols(d)
}

// jumpToMarkdownHeading scrolls smoothly inside Preview (without leaving it),
// syncs both panes in Split mode, or reveals the line in Source mode.
func (a *App) jumpToMarkdownHeading(d *document, sym outlineSymbol) {
	if d == nil || d.editor == nil {
		return
	}
	pos := editorPos(d, sym.span.Start)
	slug := markdown.Slug(sym.name)
	switch d.markdownView {
	case markdownPreview:
		if slug != "" {
			d.anchorSig.Set(slug)
			if d.mdView != nil {
				d.mdView.ScrollToAnchor(slug)
			}
		}
	case markdownSplit:
		if slug != "" {
			d.anchorSig.Set(slug)
			if d.mdView != nil {
				d.mdView.ScrollToAnchor(slug)
			}
		}
		d.editor.GoTo(pos)
	default:
		d.reveal(pos, pos)
	}
}
