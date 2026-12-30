package app

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/locales"
)

const (
	inlineDiffMaxLines  int = 8
	inlineDiffLCSLimit  int = 2_000_000
	inlineDiffHeaderH       = float32(28)
	inlineDiffPadV          = float32(10)
	inlineDiffOverflowH     = float32(18)
)

// inlineDiffHunk is a contiguous baseline change rendered as an interactive
// inline card inside the live code editor.
type inlineDiffHunk struct {
	anchorLine int
	above      bool
	removed    []string
	addedCount int
}

// splitLinesForDiff splits text into logical lines without a trailing empty
// element caused by a final newline.
func splitLinesForDiff(text string) []string {
	if text == "" {
		return nil
	}
	trimmed := strings.TrimSuffix(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if trimmed == "" {
		return []string{""}
	}
	return strings.Split(trimmed, "\n")
}

// computeInlineDiffHunks computes compact line-level hunks from baseText to
// currentText. When the differing window is too large for fast LCS, it falls
// back to a single summary hunk spanning the differing slice.
func computeInlineDiffHunks(baseText string, currentText string) []inlineDiffHunk {
	if baseText == currentText {
		return nil
	}
	oldLines := splitLinesForDiff(baseText)
	newLines := splitLinesForDiff(currentText)

	prefix := 0
	for prefix < len(oldLines) && prefix < len(newLines) && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	oldEnd := len(oldLines)
	newEnd := len(newLines)
	for oldEnd > prefix && newEnd > prefix && oldLines[oldEnd-1] == newLines[newEnd-1] {
		oldEnd--
		newEnd--
	}
	if prefix == oldEnd && prefix == newEnd {
		return nil
	}

	oldMid := oldLines[prefix:oldEnd]
	newMid := newLines[prefix:newEnd]

	if len(oldMid)*len(newMid) > inlineDiffLCSLimit || len(oldMid) == 0 || len(newMid) == 0 {
		return []inlineDiffHunk{buildInlineHunk(prefix, len(newLines), oldMid, len(newMid))}
	}

	type diffOp struct {
		kind byte // '=', '-', '+'
		line string
	}
	m, n := len(oldMid), len(newMid)
	dp := make([]int, (m+1)*(n+1))
	stride := n + 1
	for i := m - 1; i >= 0; i-- {
		row := i * stride
		nextRow := (i + 1) * stride
		for j := n - 1; j >= 0; j-- {
			if oldMid[i] == newMid[j] {
				dp[row+j] = dp[nextRow+j+1] + 1
			} else if dp[nextRow+j] >= dp[row+j+1] {
				dp[row+j] = dp[nextRow+j]
			} else {
				dp[row+j] = dp[row+j+1]
			}
		}
	}

	var ops []diffOp
	i, j := 0, 0
	for i < m && j < n {
		switch {
		case oldMid[i] == newMid[j]:
			ops = append(ops, diffOp{kind: '=', line: oldMid[i]})
			i++
			j++
		case dp[(i+1)*stride+j] >= dp[i*stride+j+1]:
			ops = append(ops, diffOp{kind: '-', line: oldMid[i]})
			i++
		default:
			ops = append(ops, diffOp{kind: '+', line: newMid[j]})
			j++
		}
	}
	for i < m {
		ops = append(ops, diffOp{kind: '-', line: oldMid[i]})
		i++
	}
	for j < n {
		ops = append(ops, diffOp{kind: '+', line: newMid[j]})
		j++
	}

	var hunks []inlineDiffHunk
	newLine := prefix
	for k := 0; k < len(ops); {
		if ops[k].kind == '=' {
			newLine++
			k++
			continue
		}
		hunkStart := newLine
		var removed []string
		addedCount := 0
		for k < len(ops) && ops[k].kind != '=' {
			if ops[k].kind == '-' {
				removed = append(removed, ops[k].line)
			} else {
				addedCount++
				newLine++
			}
			k++
		}
		hunks = append(hunks, buildInlineHunk(hunkStart, len(newLines), removed, addedCount))
	}
	return hunks
}

func buildInlineHunk(startLine int, totalNewLines int, removed []string, addedCount int) inlineDiffHunk {
	if totalNewLines == 0 {
		return inlineDiffHunk{
			anchorLine: 0,
			above:      true,
			removed:    removed,
			addedCount: addedCount,
		}
	}
	if startLine >= totalNewLines {
		return inlineDiffHunk{
			anchorLine: totalNewLines - 1,
			above:      false,
			removed:    removed,
			addedCount: addedCount,
		}
	}
	return inlineDiffHunk{
		anchorLine: startLine,
		above:      true,
		removed:    removed,
		addedCount: addedCount,
	}
}

func (a *App) hasInlineDiffChanges(d *document) bool {
	if d == nil || a.root == "" || d.outsideWorkspace() || d.untitled || d.editor == nil || d.editor.DiffBase == nil {
		return false
	}
	if d.editor.DiffBase.Len() != d.editor.Buffer.Len() {
		return true
	}
	return d.editor.DiffBase.String() != d.editor.Buffer.String()
}

func (a *App) syncInlineDiffBlocks(d *document) {
	if d == nil || d.editor == nil {
		return
	}
	if !d.inlineDiff || d.editor.DiffBase == nil {
		d.editor.SetBlocks(nil)
		return
	}
	hunks := computeInlineDiffHunks(d.editor.DiffBase.String(), d.editor.Buffer.String())
	if len(hunks) == 0 {
		d.editor.SetBlocks(nil)
		return
	}
	lineH := max(float32(16), float32(a.settings.FontSize)*codeLineHeight*0.88)
	blocks := make([]editor.Block, 0, len(hunks))
	for idx, h := range hunks {
		shown := min(len(h.removed), inlineDiffMaxLines)
		height := inlineDiffHeaderH + inlineDiffPadV + float32(shown)*lineH
		if len(h.removed) > inlineDiffMaxLines {
			height += inlineDiffOverflowH
		}
		hunk := h
		blocks = append(blocks, editor.Block{
			Line:        hunk.anchorLine,
			Above:       hunk.above,
			Height:      height,
			Interactive: true,
			Label:       locales.InlineDiffBaseline(),
			Key:         fmt.Sprintf("inline-diff-%d-%d-%t", idx, hunk.anchorLine, hunk.above),
			Content: func(_ ui.Element, _ editor.Block) {
				a.inlineDiffBlockView(d, hunk, lineH)
			},
		})
	}
	d.editor.SetBlocks(blocks)
}

func (a *App) inlineDiffBlockView(d *document, hunk inlineDiffHunk, lineH float32) {
	ui.Box().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(4, 14, 4, 12),
	).Children(func() {
		ui.Column().Style(
			s.Width(s.Fill),
			s.Height(s.Fill),
			s.Radius(radiusControl),
			s.Overflow(s.Clip),
			s.BorderWidth(1),
			s.BorderColor(func() s.Color { return a.currentPalette().removed.Alpha(0.28) }),
			s.Background(func() s.Color { return a.currentPalette().elevated }),
		).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill),
				s.Height(inlineDiffHeaderH),
				s.NoShrink(true),
				s.Gap(8),
				s.Padding(0, 8, 0, 10),
				s.Align(s.Center),
				s.Background(func() s.Color { return a.currentPalette().removed.Alpha(0.06) }),
			).Children(func() {
				chromeIconBound(symGit, 11, func() s.Color { return a.currentPalette().muted })
				ui.Text(locales.InlineDiffBaseline()).Style(
					s.FontSize(smallFontSize-1),
					s.FontWeight(500),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
				)
				if len(hunk.removed) > 0 {
					ui.Text("−"+strconv.Itoa(len(hunk.removed))).Style(
						s.Font("monospace"),
						s.FontSize(smallFontSize-1),
						s.FontWeight(600),
						s.TextColor(func() s.Color { return a.currentPalette().removed }),
					)
				}
				if hunk.addedCount > 0 {
					ui.Text("+"+strconv.Itoa(hunk.addedCount)).Style(
						s.Font("monospace"),
						s.FontSize(smallFontSize-1),
						s.FontWeight(600),
						s.TextColor(func() s.Color { return a.currentPalette().added }),
					)
				}
				ui.Spacer()
				a.inlineDiffActionButton(locales.InlineDiffOpenFull(), false, func() {
					a.openChangeForPath(d.path)
				})
				a.inlineDiffActionButton(locales.MarkReviewed(), true, func() {
					a.setReviewed(d.path, true)
					d.setInlineDiff(false)
					a.syncInlineDiffBlocks(d)
				})
			})
			shown := min(len(hunk.removed), inlineDiffMaxLines)
			for idx := range shown {
				line := hunk.removed[idx]
				ui.Row().Style(
					s.Width(s.Fill),
					s.Height(lineH),
					s.NoShrink(true),
					s.Gap(6),
					s.Padding(0, 10),
					s.Align(s.Center),
					s.Background(func() s.Color { return a.currentPalette().removed.Alpha(0.09) }),
				).Children(func() {
					ui.Text("−").Style(
						s.Font("monospace"),
						s.FontSize(func() float32 { return max(11, float32(a.settingsSig.Get().FontSize)-1) }),
						s.TextColor(func() s.Color { return a.currentPalette().removed }),
						s.NoShrink(true),
					)
					ui.Text(line).Style(
						s.Font("monospace"),
						s.FontSize(func() float32 { return max(11, float32(a.settingsSig.Get().FontSize)-1) }),
						s.TextColor(func() s.Color { return a.currentPalette().text.Alpha(0.84) }),
						s.MaxLines(1),
						s.Shrink(1),
						s.MinWidth(0),
					)
				})
			}
			if extra := len(hunk.removed) - shown; extra > 0 {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Height(inlineDiffOverflowH),
					s.NoShrink(true),
					s.Padding(0, 10),
					s.Align(s.Center),
				).Children(func() {
					ui.Text(locales.InlineDiffMoreRemoved(extra)).Style(
						s.FontSize(smallFontSize-2),
						s.TextColor(func() s.Color { return a.currentPalette().muted }),
					)
				})
			}
		})
	})
}

func (a *App) inlineDiffActionButton(label string, primary bool, onClick func()) {
	hovered := ui.NewSignal(false)
	btn := ui.ButtonBase().Role(ui.RoleButton).Label(label).Style(
		s.Height(20),
		s.Padding(0, 8),
		s.Radius(radiusPill),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.NoShrink(true),
		ui.Animate(motionMicro),
		s.Dynamic(func() s.Attr {
			colors := a.currentPalette()
			switch {
			case primary && hovered.Get():
				return s.Background(a.activeAccent().Alpha(0.24))
			case primary:
				return s.Background(a.activeAccent().Alpha(0.15))
			case hovered.Get():
				return s.Background(colors.glassHover)
			default:
				return s.Attr{}
			}
		}),
	).OnHover(hovered.Set).OnClick(onClick)
	btn.Children(func() {
		ui.Text(label).Style(
			s.FontSize(smallFontSize-1),
			s.FontWeight(func() s.Weight {
				if primary {
					return 500
				}
				return 400
			}),
			s.TextColor(func() s.Color {
				if primary {
					return a.activeAccent()
				}
				return a.currentPalette().muted
			}),
		)
	})
}

func (a *App) openChangeForPath(relPath string) {
	a.showChanges()
	a.selectChange(relPath)
}

func (a *App) toggleInlineDiff() {
	d := a.activeTextDocument()
	if d == nil || a.root == "" || d.outsideWorkspace() || d.untitled || d.editor == nil || !a.hasInlineDiffChanges(d) {
		a.tell(toast{tone: toneInfo, title: locales.InlineDiffNoChanges()})
		return
	}
	next := !d.inlineDiff
	d.setInlineDiff(next)
	a.syncInlineDiffBlocks(d)
}

// inlineDiffTogglePill sits quietly in the canvas topbar only when the active
// document has changes against its review baseline.
func (a *App) inlineDiffTogglePill(d *document) {
	if d == nil || a.root == "" || d.outsideWorkspace() || d.untitled || d.editor == nil {
		return
	}
	showFn := func() bool {
		d.diffBaseSig.Get()
		d.editor.Version()
		return a.hasInlineDiffChanges(d)
	}
	ui.Show(showFn, func() {
		hovered := ui.NewSignal(false)
		activeFn := func() bool { return d.inlineDiffSig.Get() }
		pill := ui.ButtonBase().Role(ui.RoleButton).Label(locales.MenuToggleInlineDiff()).
			Tooltip(locales.MenuToggleInlineDiff()).
			Style(
				s.Height(pathBarButtonSize),
				s.Padding(0, 8),
				s.Gap(4),
				s.Radius(radiusPill),
				s.NoShrink(true),
				s.Align(s.Center),
				ui.Animate(motionMicro),
				s.Dynamic(func() s.Attr {
					switch {
					case activeFn():
						return s.Background(a.activeAccent().Alpha(0.16))
					case hovered.Get():
						return s.Background(a.currentPalette().glassHover)
					default:
						return s.Background(a.sidebarPillFill(false).Alpha(0.5))
					}
				}),
			).OnHover(hovered.Set).OnClick(func() {
			next := !d.inlineDiff
			d.setInlineDiff(next)
			a.syncInlineDiffBlocks(d)
		})
		tintFn := func() s.Color {
			if activeFn() {
				return a.activeAccent()
			}
			if hovered.Get() {
				return a.currentPalette().text
			}
			return a.currentPalette().muted
		}
		pill.Children(func() {
			chromeIconBound(symGit, 11, tintFn)
			ui.Text(locales.InlineDiffShort()).Style(
				s.FontSize(smallFontSize-1),
				s.FontWeight(func() s.Weight {
					if activeFn() {
						return 500
					}
					return 400
				}),
				s.TextColor(tintFn),
			)
		})
	})
}
