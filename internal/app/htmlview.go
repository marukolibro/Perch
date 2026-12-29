package app

import (
	"net/url"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/marukolibro/Perch/internal/htmlblock"
	"github.com/marukolibro/Perch/locales"
)

const (
	htmlBlockGap  float32 = 10
	htmlItemGap   float32 = 6
	htmlPillRound float32 = 5
)

// htmlHeadingSizes are the font sizes of the heading levels, from level 1.
var htmlHeadingSizes = [...]float32{30, 24, 20, 17, 15, 14}

// attachMarkdownActions makes a document's links, context menus, and HTML blocks work.
func (a *App) attachMarkdownActions(d *document) {
	d.markdownOptions.Anchor = func() string { return d.anchorSig.Get() }
	d.markdownOptions.OnLink = func(target string) bool {
		a.openLink(d, target)
		return true
	}
	d.markdownOptions.LinkMenu = func(m *ui.Menu, target string) {
		m.Item(locales.OpenLink()).OnClick(func() {
			a.openLink(d, target)
		})
		m.Item(locales.CopyLink()).OnClick(func() {
			a.copyText(target)
		})
		m.Separator()
		m.EditItems()
	}
	d.markdownOptions.HTML = func(source string) { a.htmlBlocksView(d, source) }
}

// openLink follows a link of a document: an anchor in the same Markdown view,
// a web address in the browser, or a path to a file of the workspace in a tab.
func (a *App) openLink(d *document, target string) {
	address, err := url.Parse(target)
	if err != nil {
		a.tell(toast{title: locales.LinkFailed(), detail: target})
		return
	}
	switch address.Scheme {
	case "http", "https", "mailto":
		go a.openExternal(target)
	case "":
		if address.Path == "" && address.Fragment != "" {
			d.anchorSig.Set(address.Fragment)
			if d.mdView != nil {
				d.mdView.ScrollToAnchor(address.Fragment)
			}
			return
		}
		a.openRelativeLink(d, address.Path, address.Fragment)
	default:
		a.tell(toast{title: locales.LinkUnsupported(address.Scheme), detail: target})
	}
}

// openExternal runs off the main thread, which the system call needs free.
func (a *App) openExternal(target string) {
	if err := mygo.Shell.OpenExternal(target); err != nil {
		a.post(func() { a.tell(toast{title: locales.LinkFailed(), detail: err.Error()}) })
	}
}

func (a *App) openRelativeLink(d *document, target string, fragment string) {
	if target == "" {
		return
	}
	target = filepath.ToSlash(target)
	relPath := path.Join(path.Dir(d.path), target)
	if strings.HasPrefix(target, "/") {
		relPath = strings.TrimPrefix(target, "/")
	}
	a.openFile(relPath)
	if current := a.activeDocument(); current != nil && current.path == relPath {
		a.chooseTab(a.active)
		if fragment != "" && current.isMarkdown() {
			current.anchorSig.Set(fragment)
			if current.mdView != nil {
				current.mdView.ScrollToAnchor(fragment)
			}
		}
	}
}

// htmlBlocksView shows an HTML block of a Markdown file.
func (a *App) htmlBlocksView(d *document, source string) {
	blocks, err := d.htmlBlocks(source)
	if err != nil {
		ui.Text(source).Style(s.TextColor(func() s.Color { return a.currentPalette().muted }))
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(htmlBlockGap)).Children(func() {
		for index, block := range blocks {
			ui.Box().Key(index).Style(s.Width(s.Fill)).Children(func() {
				a.htmlBlockView(d, block)
			})
		}
	})
}

func (a *App) htmlBlockView(d *document, block htmlblock.Block) {
	if block.Rule {
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(func() s.Color { return a.currentPalette().border }))
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(htmlItemGap)).Children(func() {
		for index, line := range block.Lines {
			ui.Box().Key(index).Style(s.Width(s.Fill)).Children(func() {
				a.htmlLineView(d, block, line)
			})
		}
	})
}

func (a *App) htmlLineView(d *document, block htmlblock.Block, line []htmlblock.Item) {
	if !hasImage(line) {
		a.htmlTextView(d, block, line)
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(htmlItemGap), s.Align(s.Center), s.Justify(flexAlign(block.Align))).Children(func() {
		for index, item := range line {
			ui.Box().Key(index).Children(func() {
				if item.Image != nil {
					a.htmlImageView(d, item)
					return
				}
				a.htmlTextView(d, htmlblock.Block{Heading: block.Heading}, []htmlblock.Item{item})
			})
		}
	})
}

func hasImage(line []htmlblock.Item) bool {
	for _, item := range line {
		if item.Image != nil {
			return true
		}
	}
	return false
}

func flexAlign(align htmlblock.Align) s.Alignment {
	switch align {
	case htmlblock.AlignCenter:
		return s.Center
	case htmlblock.AlignEnd:
		return s.End
	default:
		return s.Start
	}
}

func (a *App) htmlTextView(d *document, block htmlblock.Block, line []htmlblock.Item) {
	attrs := s.Of(s.Width(s.Fill), s.TextAlign(flexAlign(block.Align)))
	if block.Heading > 0 {
		attrs = s.Of(attrs, s.FontSize(htmlHeadingSizes[block.Heading-1]), s.FontWeight(650))
	}
	ui.RichText(func() {
		if block.Bullet {
			ui.Text("•  ")
		}
		for index, item := range line {
			a.htmlSpanView(d, index, item)
		}
	}).Style(attrs)
}

func (a *App) htmlSpanView(d *document, index int, item htmlblock.Item) {
	var span ui.Element
	if item.Link != "" {
		link := ui.Link(item.Text, item.Link)
		if isRelativeLink(item.Link) {
			link.OnClick(func() { a.openLink(d, item.Link) })
		}
		span = link
	} else {
		span = ui.Text(item.Text)
	}
	span.Key(index)
	if item.Bold {
		span.Style(s.FontWeight(600))
	}
	if item.Italic {
		span.Style(s.Italic(true))
	}
	if item.Code {
		span.Style(s.Background(func() s.Color { return a.currentPalette().hover }))
	}
}

// isRelativeLink reports a link to a file of the workspace.
func isRelativeLink(target string) bool {
	address, err := url.Parse(target)
	return err == nil && address.Scheme == ""
}

func (a *App) htmlImageView(d *document, item htmlblock.Item) {
	frame := ui.Box().Style(s.MaxWidth(s.Percent(100)))
	if item.Link != "" {
		frame.OnClick(func() { a.openLink(d, item.Link) })
	}
	frame.Children(func() {
		ui.Dynamic(func() {
			d.imageRevSig.Get()
			address := item.Image.Light
			if a.currentLook().theme.Dark {
				address = item.Image.Dark
			}
			if source := a.imageFor(d, address); source != nil {
				showImage(source, *item.Image)
				return
			}
			a.imagePillView(*item.Image, item.Link != "")
		})
	})
}

// showImage draws an image at the size the HTML gives it, keeping its shape.
func showImage(source ui.ImageSource, image htmlblock.Image) {
	width, height := ui.ImageSize(source)
	attrs := s.Of(s.Radius(radiusControl), s.MaxWidth(s.Percent(100)))
	if width > 0 && height > 0 {
		attrs = s.Of(attrs, s.AspectRatio(width/height))
	}
	switch {
	case image.Width > 0:
		attrs = s.Of(attrs, s.Width(float32(image.Width)))
	case image.Height > 0 && height > 0:
		attrs = s.Of(attrs, s.Width(float32(image.Height)*width/height))
	}
	ui.Image(func() ui.ImageSource { return source }).Style(attrs).Label(image.Alt)
}

// imagePillView stands in for a picture Perch does not show, such as a badge
// on the web, which Perch does not fetch.
func (a *App) imagePillView(image htmlblock.Image, linked bool) {
	label := image.Alt
	if label == "" {
		label = locales.ImageFallback()
	}
	ui.Row().Style(
		s.Padding(3, 8),
		s.Radius(htmlPillRound),
		s.Background(func() s.Color { return a.currentPalette().hover.Alpha(0.6) }),
	).Children(func() {
		ui.Text(label).Style(
			s.FontSize(smallFontSize),
			s.TextColor(func() s.Color {
				if linked {
					return a.currentPalette().accent
				}
				return a.currentPalette().muted
			}),
			s.MaxLines(1),
		)
	})
}

// imageFor returns a local image of a document once it has loaded, and starts
// loading it the first time it is asked for. An image that cannot be loaded
// stays nil and shows its text. The goroutine ends with the load.
func (a *App) imageFor(d *document, address string) ui.ImageSource {
	if !isWorkspaceImage(d.path, address) {
		return nil
	}
	if source, known := d.images[address]; known {
		return source
	}
	d.images[address] = nil
	load := d.markdownOptions.LoadImage
	go func() {
		source, err := load(filepath.FromSlash(address))
		a.post(func() {
			if err == nil {
				d.images[address] = source
				d.bumpImageRev()
			}
		})
	}()
	return nil
}

// isWorkspaceImage reports an image address that stays inside the workspace,
// so that a file cannot show pictures from elsewhere on the machine.
func isWorkspaceImage(documentPath string, address string) bool {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" || address == "" || address[0] == '/' || address[0] == filepath.Separator {
		return false
	}
	return filepath.IsLocal(filepath.Join(filepath.Dir(documentPath), address))
}
