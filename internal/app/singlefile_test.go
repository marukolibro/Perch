package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func openEmptyTestWindow(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := New()
	tester := ui.NewTester(a.view, float32(testWidth), float32(testHeight))
	t.Cleanup(func() { assertReactiveHygiene(t, tester) })
	return a, tester
}

func TestStandaloneFileLifecycleAndReopen(t *testing.T) {
	extDir := t.TempDir()
	extFile := filepath.Join(extDir, "notes.md")
	if err := os.WriteFile(extFile, []byte("# Hello\n\ninitial\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, tester := openEmptyTestWindow(t)
	a.openStandaloneFile(extFile)
	tester.Frame()

	if a.root != "" {
		t.Fatalf("root = %q, want empty for standalone file", a.root)
	}
	if !a.sidebarCollapsed() {
		t.Fatal("sidebar should remain collapsed without a workspace root")
	}
	d := a.activeDocument()
	if d == nil || !d.savedOutside || d.external || d.editor == nil || d.editor.ReadOnly {
		t.Fatalf("standalone doc flags unexpected: %+v", d)
	}
	if d.path != extFile {
		t.Fatalf("path = %q, want %q", d.path, extFile)
	}

	appendText(d, "updated\n")
	if !d.modified() {
		t.Fatal("expected modified standalone document")
	}
	if err := a.save(d); err != nil {
		t.Fatalf("save standalone doc: %v", err)
	}
	if d.modified() {
		t.Fatal("standalone doc still modified after save")
	}
	disk, err := os.ReadFile(extFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(disk) != "# Hello\n\ninitial\nupdated\n" {
		t.Fatalf("saved content = %q", string(disk))
	}

	a.closeTab(d)
	tester.Frame()
	if len(a.documents) != 0 {
		t.Fatalf("documents len after close = %d, want 0", len(a.documents))
	}

	a.reopenClosedTab()
	tester.Frame()
	reopened := a.activeDocument()
	if reopened == nil || !reopened.savedOutside || reopened.external || reopened.path != extFile {
		t.Fatalf("reopened standalone doc unexpected: %+v", reopened)
	}
}

func TestStandaloneFileCoexistsWithOpenWorkspace(t *testing.T) {
	wsDir := t.TempDir()
	extDir := t.TempDir()
	writeFile(t, wsDir, "main.go", "package main\n")
	extFile := filepath.Join(extDir, "config.yaml")
	if err := os.WriteFile(extFile, []byte("name: perch\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, tester := openWorkspace(t, wsDir)
	a.openFile("main.go")
	a.openStandaloneFile(extFile)
	tester.Frame()

	if a.root != wsDir {
		t.Fatalf("root changed to %q, want %q", a.root, wsDir)
	}
	extDoc := a.activeDocument()
	if extDoc == nil || !extDoc.savedOutside || extDoc.external {
		t.Fatalf("standalone doc unexpected: %+v", extDoc)
	}
	// Session snapshot excludes standalone files outside the workspace.
	snap := a.sessionSnapshot()
	if len(snap.Tabs) != 1 || snap.Tabs[0].Path != "main.go" {
		t.Fatalf("session snapshot polluted: %+v", snap.Tabs)
	}
	// Reconciling workspace events must not error on standalone files.
	a.reconcile(extDoc)
	if a.notice.title != "" {
		t.Fatalf("unexpected notice from reconcile: %+v", a.notice)
	}
}

func TestOpenDroppedPathsAndDesktopStandaloneRouting(t *testing.T) {
	wsDir := t.TempDir()
	extDir := t.TempDir()
	writeFile(t, wsDir, "in_ws.go", "package ws\n")
	extFile := filepath.Join(extDir, "readme.md")
	if err := os.WriteFile(extFile, []byte("# Ext\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	d, _ := newTestDesktop(t)
	// Cold openPath on a file outside open workspaces opens a standalone window.
	d.openPath(nil, extFile)
	if len(d.windows) != 1 {
		t.Fatalf("windows = %d, want 1", len(d.windows))
	}
	standaloneWin := d.windows[0]
	if standaloneWin.root != "" {
		t.Fatalf("standalone window root = %q, want empty", standaloneWin.root)
	}
	if doc := standaloneWin.activeDocument(); doc == nil || !doc.savedOutside || doc.path != extFile {
		t.Fatalf("standalone window active doc = %+v", doc)
	}

	// Opening a folder must not clobber a standalone window that has open files.
	dest := chooseDestination(d.windows, nil, wsDir)
	if dest.empty != nil {
		t.Fatalf("chooseDestination reused standalone window with open documents")
	}

	// Open workspace window; openPath for a file inside it routes into that workspace.
	wsWin := d.openFolderWindow(nil, wsDir)
	d.openPath(nil, filepath.Join(wsDir, "in_ws.go"))
	if got := wsWin.activeDocument(); got == nil || got.path != "in_ws.go" || got.savedOutside {
		t.Fatalf("workspace file routed wrong: %+v", got)
	}

	// openDroppedPaths handles a standalone file directly onto wsWin without changing root.
	wsWin.openDroppedPaths([]string{extFile})
	if wsWin.root != wsDir {
		t.Fatalf("wsWin root changed to %q", wsWin.root)
	}
	if got := wsWin.activeDocument(); got == nil || !got.savedOutside || got.path != extFile {
		t.Fatalf("dropped standalone file unexpected: %+v", got)
	}
}
