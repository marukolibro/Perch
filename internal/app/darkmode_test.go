package app

import (
	"testing"

	"github.com/marukolibro/Perch/internal/settings"
)

func TestDarkModeFollowsAppearanceAndSwitchesThemes(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "main.go", "package main\n\nfunc main() {}\n")
	writeFile(t, root, "notes.md", "# Title\n\nBody.\n")

	a, tester := openWorkspace(t, root)
	a.openFile("main.go")
	tester.SetDark(false)
	tester.Frame()

	doc := a.activeDocument()
	if doc == nil || doc.editor == nil {
		t.Fatal("expected open Go document")
	}
	lightAlabaster := paletteFor(settings.ThemeAlabaster, settings.AccentAuto, false)
	if a.look.theme.Dark || a.look.palette.background != lightAlabaster.background {
		t.Fatalf("light mode mismatch: dark=%v bg=%v want=%v", a.look.theme.Dark, a.look.palette.background, lightAlabaster.background)
	}
	if doc.editor.Theme != a.look.code {
		t.Fatal("editor theme did not match light look")
	}

	// Switching to dark appearance must flip the entire look (theme, palette, editor, markdown).
	tester.SetDark(true)
	tester.Frame()
	darkAlabaster := paletteFor(settings.ThemeAlabaster, settings.AccentAuto, true)
	if !a.look.theme.Dark || a.look.palette.background != darkAlabaster.background {
		t.Fatalf("dark mode did not apply: dark=%v bg=%v want=%v", a.look.theme.Dark, a.look.palette.background, darkAlabaster.background)
	}
	if a.look.theme.Scrollbar.R != 255 {
		t.Fatalf("expected light scrollbar on dark theme, got %+v", a.look.theme.Scrollbar)
	}
	if a.look.palette.text != darkAlabaster.text || a.look.treeGlass.Background != darkAlabaster.background {
		t.Fatalf("dark palette/treeGlass mismatch: text=%v treeBg=%v", a.look.palette.text, a.look.treeGlass.Background)
	}
	if a.look.code.Text != darkAlabaster.code || a.look.markdown.Text != darkAlabaster.text {
		t.Fatalf("dark code/markdown colors mismatch: code=%v md=%v", a.look.code.Text, a.look.markdown.Text)
	}
	if doc.editor.Theme != a.look.code {
		t.Fatal("editor theme did not update to dark look")
	}

	// Switching theme + accent while dark keeps dark polarity and loads grain reactively.
	next := a.settings
	next.Theme = settings.ThemeEditorial
	next.Accent = settings.AccentEmerald
	a.setWindowSettings(next)
	tester.Frame()
	darkEditorial := paletteFor(settings.ThemeEditorial, settings.AccentEmerald, true)
	if !a.look.theme.Dark || a.look.palette.background != darkEditorial.background || a.look.grain == nil {
		t.Fatalf("editorial dark mismatch: dark=%v bg=%v want=%v grainNil=%v",
			a.look.theme.Dark, a.look.palette.background, darkEditorial.background, a.look.grain == nil)
	}

	// Switching back to light restores the matching light palette.
	tester.SetDark(false)
	tester.Frame()
	lightEditorial := paletteFor(settings.ThemeEditorial, settings.AccentEmerald, false)
	if a.look.theme.Dark || a.look.palette.background != lightEditorial.background {
		t.Fatalf("editorial light mismatch: dark=%v bg=%v want=%v",
			a.look.theme.Dark, a.look.palette.background, lightEditorial.background)
	}
}
