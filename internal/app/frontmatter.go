package app

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const frontMatterKeyWidth float32 = 120

// frontMatter is the YAML block that opens a Markdown file, as skills, posts
// and docs sites put their metadata there.
type frontMatter struct {
	// raw is the YAML between its fences.
	raw string
	// size is how many bytes of the file it takes, with its fences: 0 for a
	// file without one.
	size int
}

// frontField is one top-level "key: value" line of front matter.
type frontField struct {
	key   string
	value string
}

// splitFrontMatter finds the front matter that opens text: a line of "---",
// the YAML, and a line of "---" or "...".
func splitFrontMatter(text string) frontMatter {
	first, _, found := strings.Cut(text, "\n")
	if !found || strings.TrimRight(first, "\r") != "---" {
		return frontMatter{}
	}
	offset := len(first) + 1
	for offset <= len(text) {
		line, _, more := strings.Cut(text[offset:], "\n")
		fence := strings.TrimRight(line, "\r")
		if fence == "---" || fence == "..." {
			size := offset + len(line)
			if more {
				size++
			}
			raw := strings.TrimRight(text[len(first)+1:offset], "\r\n")
			return frontMatter{raw: raw, size: size}
		}
		if !more {
			break
		}
		offset += len(line) + 1
	}
	return frontMatter{}
}

// frontFields reads front matter made only of top-level "key: value" lines,
// and reports false for anything richer, which then shows as it is written.
func frontFields(raw string) ([]frontField, bool) {
	var fields []frontField
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, value, found := strings.Cut(line, ":")
		if !found || key == "" || strings.ContainsAny(key[:1], " \t-#") || strings.ContainsAny(key, " \t") {
			return nil, false
		}
		value = strings.TrimSpace(value)
		if value == "|" || value == ">" || strings.HasPrefix(value, "|-") || strings.HasPrefix(value, ">-") {
			return nil, false
		}
		fields = append(fields, frontField{key: key, value: unquoted(value)})
	}
	return fields, len(fields) > 0
}

// unquoted drops the quotes around a YAML scalar.
func unquoted(value string) string {
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		return value[1 : len(value)-1]
	}
	return value
}

// markdownPreviewView shows a document rendered, its front matter as a card
// above the rest.
func (a *App) markdownPreviewView(d *document, render func(body func() string) ui.Element) {
	bodyMemo := ui.NewMemo(func() string {
		if d.editor != nil {
			d.editor.Version()
		}
		return d.markdownText()
	})
	frontMemo := ui.NewMemo(func() frontMatter {
		bodyMemo.Get()
		return d.previewFront
	})
	ui.Column().Style(s.MaxWidth(markdownMaxWidth), s.Width(s.Fill), s.Gap(18)).Children(func() {
		ui.Show(func() bool { return frontMemo.Get().size > 0 }, func() {
			ui.DynamicOn(frontMemo.Get, func(front frontMatter) {
				a.frontMatterView(front)
			})
		})
		render(bodyMemo.Get).Style(s.Width(s.Fill))
	})
}

// frontMatterView shows metadata as a quiet elevated card of names and values,
// or as it is written when it is more than that.
func (a *App) frontMatterView(front frontMatter) {
	fields, simple := frontFields(front.raw)
	ui.Column().Key("front-matter").Style(
		s.Width(s.Fill),
		s.Radius(radiusControl),
		s.BorderWidth(1),
		s.BorderColor(func() s.Color { return a.currentPalette().chromeBorder }),
		s.Background(func() s.Color { return a.currentPalette().elevated }),
		s.Overflow(s.Clip),
	).Children(func() {
		if !simple {
			ui.Text(front.raw).Style(
				s.Font("monospace"),
				s.FontSize(smallFontSize),
				s.TextColor(func() s.Color { return a.currentPalette().muted }),
				s.Padding(10, 14),
			)
			return
		}
		for index, field := range fields {
			row := ui.Row().Key(field.key).Style(s.Width(s.Fill), s.Gap(16), s.Padding(8, 14), s.Align(s.Start))
			if index > 0 {
				row.Style(s.BorderWidth(1, 0, 0, 0), s.BorderColor(func() s.Color { return a.currentPalette().border }))
			}
			row.Children(func() {
				ui.Text(field.key).Style(
					s.Width(frontMatterKeyWidth),
					s.NoShrink(true),
					s.Font("monospace"),
					s.FontSize(smallFontSize),
					s.TextColor(func() s.Color { return a.currentPalette().muted }),
				)
				ui.Text(field.value).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(smallFontSize+1))
			})
		}
	})
}
