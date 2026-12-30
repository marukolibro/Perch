package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCommandPaletteFiltersAndTogglesSettings(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "main.go", "package main\n")
	a, tester := openWorkspace(t, root)
	tester.Frame()

	if a.settings.Minimap {
		t.Fatal("expected Minimap off by default")
	}
	a.showCommandPalette()
	tester.Frame()
	if !a.palette.open {
		t.Fatal("palette did not open")
	}
	tester.Type("minimap")
	tester.Frame()
	if len(a.palette.items) == 0 {
		t.Fatalf("expected minimap command match, got none; query=%q", a.palette.query)
	}
	tester.Key(0, ui.KeyEnter)
	tester.Frame()
	if a.palette.open {
		t.Fatal("palette stayed open after running command")
	}
	if !a.settings.Minimap {
		t.Fatal("expected Minimap toggled on after running palette command")
	}
}
