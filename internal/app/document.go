package app

import (
	"bytes"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"

	"github.com/marukolibro/Perch/internal/htmlblock"
	"github.com/marukolibro/Perch/internal/workspace"
)

// conflict says how the file on disk disagrees with an open document.
type conflict uint8

const (
	conflictNone conflict = iota
	// conflictChanged is a file rewritten while the document has unsaved
	// edits.
	conflictChanged
	// conflictRemoved is a file that no longer exists.
	conflictRemoved
)

// codeLineHeight is the height of code lines as a multiple of the font size.
const codeLineHeight float32 = 1.6

// externalPathParts is how much of a path outside the workspace shows.
const externalPathParts int = 3

// Indexes of the preview switch of Markdown and SVG documents.
const (
	markdownPreview int = 0
	markdownSource  int = 1
	markdownSplit   int = 2
)

// document is an open file.
type document struct {
	// path is relative to the workspace root.
	path    string
	pathSig *ui.Signal[string]
	editor  *editor.State
	// image is the preview of an image document, nil for text documents.
	image *imageView
	// external marks a read-only file outside the workspace, whose path is
	// absolute.
	external bool
	// untitled marks a ⌘N scratchpad buffer that has not been saved to disk yet.
	untitled bool
	// savedOutside marks an untitled file saved to an absolute path outside the
	// workspace root (editable, unlike read-only external files).
	savedOutside bool
	// langManual stops automatic paste detection after an explicit user choice.
	langManual bool
	langSig    *ui.Signal[string]
	// focusEl is the editor's view element, to move the keyboard to it.
	focusEl ui.Element
	// digest identifies the disk content the buffer was last in step with.
	digest      workspace.Digest
	conflict    conflict
	conflictSig *ui.Signal[conflict]
	// disk is the version on disk during a conflictChanged.
	disk workspace.TextFile

	// restoredScroll is where a restored tab scrolls once its editor has
	// laid out, which SetScrollY needs before it can clamp the position.
	restoredScroll float64
	scrollPending  bool

	// markdownView is the Preview/Source/Split choice for Markdown (and
	// Preview/Source for SVG).
	markdownView     int
	markdownViewSig  *ui.Signal[int]
	markdownSplitSig *ui.Signal[float32]
	tocOpen          bool
	tocOpenSig       *ui.Signal[bool]
	// previewScroll keeps the rendered Markdown where it was while the
	// document shows its source.
	previewScroll   *ui.ScrollState
	markdownOptions *markdown.Options
	mdView          *markdown.ViewElement
	anchorSig       *ui.Signal[string]
	// previewText holds the rendered source only once a preview has shown,
	// so that code files keep one copy of their text in memory.
	previewText string
	// previewFront is the front matter the rendered text starts after.
	previewFront   frontMatter
	previewVersion uint64
	previewLoaded  bool
	// htmlParsed keeps the HTML blocks of the preview until the text changes.
	htmlParsed map[string][]htmlblock.Block
	images     map[string]ui.ImageSource
	// blame is who last changed each line, while the person asks for it.
	blame        *blameState
	blameRevSig  *ui.Signal[uint64]
	imageRevSig  *ui.Signal[uint64]
	focusPending bool
	// LSP diagnostics counts and debounced buffer-sync state.
	diagErrors      int
	diagWarnings    int
	diagSig         *ui.Signal[[2]int]
	diagSyncVersion uint64
	diagSyncStarts  uint64
	diagSyncCancel  func()
	// inlineDiff toggles Concept A's interactive baseline diff blocks in the live editor.
	inlineDiff    bool
	inlineDiffSig *ui.Signal[bool]
	diffBaseSig   *ui.Signal[uint64]
}

func newDocument(root string, relPath string, file workspace.TextFile) *document {
	buffer := editor.NewBuffer(file.Text)
	lang := editor.LanguageForText(path.Base(relPath), file.Text)
	buffer.SetLanguage(lang)
	langName := ""
	if lang != nil {
		langName = lang.Name
	}
	dir := filepath.Join(root, filepath.FromSlash(path.Dir(relPath)))
	return &document{
		path:             relPath,
		pathSig:          ui.NewSignal(relPath),
		langSig:          ui.NewSignal(langName),
		editor:           &editor.State{Buffer: buffer, Label: relPath, LineHeight: codeLineHeight},
		digest:           file.Digest,
		conflictSig:      ui.NewSignal(conflictNone),
		markdownView:     markdownPreview,
		markdownViewSig:  ui.NewSignal(markdownPreview),
		markdownSplitSig: ui.NewSignal(initialSplitPercent),
		tocOpenSig:       ui.NewSignal(false),
		previewScroll:    ui.NewScrollState(),
		markdownOptions:  &markdown.Options{LoadImage: markdown.FileImages(dir)},
		anchorSig:        ui.NewSignal(""),
		htmlParsed:       map[string][]htmlblock.Block{},
		images:           map[string]ui.ImageSource{},
		blameRevSig:      ui.NewSignal(uint64(0)),
		imageRevSig:      ui.NewSignal(uint64(0)),
		diagSig:          ui.NewSignal([2]int{}),
		diagSyncVersion:  ^uint64(0),
		inlineDiffSig:    ui.NewSignal(false),
		diffBaseSig:      ui.NewSignal[uint64](0),
	}
}

func (d *document) setPath(p string) {
	d.path = p
	if d.pathSig != nil {
		d.pathSig.Set(p)
	}
}

func (d *document) setConflict(c conflict) {
	d.conflict = c
	if d.conflictSig != nil {
		d.conflictSig.Set(c)
	}
}

func (d *document) setMarkdownView(mode int) {
	d.markdownView = mode
	if d.markdownViewSig != nil {
		d.markdownViewSig.Set(mode)
	}
}

func (d *document) setTocOpen(open bool) {
	d.tocOpen = open
	if d.tocOpenSig != nil {
		d.tocOpenSig.Set(open)
	}
}

func (d *document) setDiagCounts(errs int, warnings int) {
	d.diagErrors = errs
	d.diagWarnings = warnings
	if d.diagSig != nil {
		d.diagSig.Set([2]int{errs, warnings})
	}
}

func (d *document) setInlineDiff(on bool) {
	d.inlineDiff = on
	if d.inlineDiffSig != nil {
		d.inlineDiffSig.Set(on)
	}
}

func (d *document) bumpDiffBase() {
	bumpSignal(d.diffBaseSig)
}

func (d *document) bumpImageRev() {
	bumpSignal(d.imageRevSig)
}

func (d *document) bumpBlameRev() {
	bumpSignal(d.blameRevSig)
}

func (d *document) focusEditor() {
	if d.focusEl.Valid() {
		d.focusEl.Focus()
		d.focusPending = false
		return
	}
	d.focusPending = true
}

// newExternalDocument opens a file outside the workspace for reading.
func newExternalDocument(file string, text workspace.TextFile) *document {
	d := newDocument(filepath.Dir(file), filepath.Base(file), text)
	d.setPath(file)
	d.external = true
	d.editor.ReadOnly = true
	d.editor.Label = file
	return d
}

func (d *document) languageName() string {
	if d == nil || d.editor == nil {
		return ""
	}
	if l := d.editor.Buffer.Language(); l != nil {
		return l.Name
	}
	return ""
}

func (d *document) setLanguage(lang *editor.Language, manual bool) {
	if d == nil || d.editor == nil {
		return
	}
	d.editor.Buffer.SetLanguage(lang)
	if manual {
		d.langManual = true
	}
	name := ""
	if lang != nil {
		name = lang.Name
	}
	if d.langSig != nil {
		d.langSig.Set(name)
	}
	d.editor.Refresh()
}

// outsideWorkspace reports whether the document lives outside a workspace root
// (either a read-only external definition file or an editable standalone file).
func (d *document) outsideWorkspace() bool {
	return d.external || d.savedOutside
}

// absolutePath returns where the document's file is on the machine.
func (d *document) absolutePath(root string) string {
	if d.external || d.savedOutside || filepath.IsAbs(d.path) {
		return d.path
	}
	return filepath.Join(root, filepath.FromSlash(d.path))
}

// displayPath returns the path to show: the end of a path outside the workspace.
func (d *document) displayPath() string {
	if !d.external && !d.savedOutside {
		return d.path
	}
	parts := strings.Split(filepath.ToSlash(d.path), "/")
	return strings.Join(parts[max(len(parts)-externalPathParts, 0):], "/")
}

func (d *document) name() string {
	if d.untitled {
		return d.path
	}
	return filepath.Base(d.path)
}

func (d *document) modified() bool {
	if d.editor == nil {
		return false
	}
	if d.untitled {
		return d.editor.Buffer.Len() > 0
	}
	return d.editor.Buffer.Modified()
}

func (d *document) isMarkdown() bool {
	if d.editor == nil {
		return false
	}
	language := d.editor.Buffer.Language()
	return language != nil && language.Name == "Markdown"
}

// showsPreview reports whether the document shows rendered Markdown.
func (d *document) showsPreview() bool {
	return d.isMarkdown() && d.markdownView == markdownPreview
}

// showsMarkdownSplit reports whether the document shows Markdown source and
// live rendered preview side by side.
func (d *document) showsMarkdownSplit() bool {
	return d.isMarkdown() && d.markdownView == markdownSplit
}

// markdownText returns the text to render, without the front matter, which
// previewFront keeps. It reads the buffer only after it changes rather than
// on every frame.
func (d *document) markdownText() string {
	version := d.editor.Buffer.Version()
	if !d.previewLoaded || version != d.previewVersion {
		full := d.editor.Buffer.String()
		d.previewFront = splitFrontMatter(full)
		d.previewText = full[d.previewFront.size:]
		d.previewVersion = version
		d.previewLoaded = true
		d.htmlParsed = map[string][]htmlblock.Block{}
	}
	return d.previewText
}

// htmlBlocks returns the model of an HTML block of the preview.
func (d *document) htmlBlocks(source string) ([]htmlblock.Block, error) {
	if blocks, parsed := d.htmlParsed[source]; parsed {
		return blocks, nil
	}
	blocks, err := htmlblock.Parse(source)
	if err != nil {
		return nil, err
	}
	d.htmlParsed[source] = blocks
	return blocks, nil
}

// reveal shows the source with the range from start to end selected, and
// moves the keyboard to it.
func (d *document) reveal(start editor.Pos, end editor.Pos) {
	if d.editor == nil {
		return
	}
	d.setMarkdownView(markdownSource)
	d.editor.GoTo(start)
	if end != start {
		buffer := d.editor.Buffer
		d.editor.Select(buffer.Offset(start), buffer.Offset(end))
	}
	d.focusEditor()
}

// content returns the bytes a save writes, with each line's original ending.
func (d *document) content() ([]byte, error) {
	var out bytes.Buffer
	if _, err := d.editor.Buffer.WriteTo(&out); err != nil {
		return nil, fmt.Errorf("read buffer of %q: %w", d.path, err)
	}
	return out.Bytes(), nil
}

// markSaved records that the buffer now matches the disk content of digest.
func (d *document) markSaved(digest workspace.Digest) {
	d.digest = digest
	d.setConflict(conflictNone)
	d.disk = workspace.TextFile{}
	d.editor.Buffer.MarkSaved()
}

// reload replaces the buffer with the version on disk, keeping the scroll
// position.
func (d *document) reload(file workspace.TextFile) {
	scrollY := d.editor.ScrollY()
	d.editor.Buffer.Reset(file.Text)
	d.editor.SetScrollY(scrollY)
	d.digest = file.Digest
	d.setConflict(conflictNone)
	d.disk = workspace.TextFile{}
	if d.image != nil {
		d.image.size = int64(len(file.Text))
		d.bumpImageRev()
	}
}
