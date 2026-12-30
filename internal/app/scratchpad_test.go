package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewUntitledAutoDetectsJSONFormatsAndSaves(t *testing.T) {
	root := t.TempDir()
	a, tester := openWorkspace(t, root)
	tester.Frame()

	a.newUntitledDocument()
	tester.Frame()
	d := a.activeDocument()
	if d == nil || !d.untitled {
		t.Fatalf("expected untitled document, got %+v", d)
	}
	if d.modified() {
		t.Fatal("empty untitled scratchpad should report unmodified")
	}

	d.editor.Buffer.Set(`{"hello":"perch","n":1}`)
	tester.Frame()
	if got := d.languageName(); got != "JSON" {
		t.Fatalf("auto-detected language = %q, want JSON", got)
	}
	if !d.modified() {
		t.Fatal("non-empty untitled scratchpad should report modified")
	}

	a.formatActiveDocument()
	want := "{\n  \"hello\": \"perch\",\n  \"n\": 1\n}\n"
	if got := d.editor.Buffer.String(); got != want {
		t.Fatalf("formatted JSON:\n got: %q\nwant: %q", got, want)
	}
	if !d.editor.Buffer.Undo() || strings.Contains(d.editor.Buffer.String(), "\n") {
		t.Fatalf("expected single-step undo back to compact JSON, got %q", d.editor.Buffer.String())
	}

	// Promote untitled scratchpad into a real workspace file.
	dest := filepath.Join(root, "note.json")
	if err := a.saveUntitledTo(d, dest); err != nil {
		t.Fatal(err)
	}
	if d.untitled || d.path != "note.json" {
		t.Fatalf("promoted doc untitled=%v path=%q", d.untitled, d.path)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != `{"hello":"perch","n":1}` {
		t.Fatalf("saved file data=%q err=%v", string(data), err)
	}
}

func TestEmptyUntitledClosesSilently(t *testing.T) {
	a, tester := openWorkspace(t, t.TempDir())
	a.newUntitledDocument()
	tester.Frame()
	a.closeActiveTab()
	tester.Frame()
	if a.askCloseTab {
		t.Fatal("empty untitled scratchpad should close without prompting")
	}
	if len(a.documents) != 0 {
		t.Fatalf("expected 0 documents after close, got %d", len(a.documents))
	}
}
