package app

import (
	"testing"

	"github.com/egoist/mygo/ui/editor"

	"github.com/marukolibro/Perch/internal/lsp"
)

func TestConvertTextEditsAndSingleUndo(t *testing.T) {
	original := "package main\nfunc  foo()  { return }\n// 😀 ok\n"
	buf := editor.NewBuffer(original)
	edits := []lsp.TextEdit{
		{
			Range: lsp.Range{
				Start: lsp.Position{Line: 2, Character: 6},
				End:   lsp.Position{Line: 2, Character: 8},
			},
			NewText: "done",
		},
		{
			Range: lsp.Range{
				Start: lsp.Position{Line: 1, Character: 4},
				End:   lsp.Position{Line: 1, Character: 13},
			},
			NewText: " foo() ",
		},
	}
	converted := convertTextEdits(buf, edits)
	buf.Edit(converted...)
	want := "package main\nfunc foo() { return }\n// 😀 done\n"
	if got := buf.String(); got != want {
		t.Fatalf("after format:\n got: %q\nwant: %q", got, want)
	}
	if !buf.Undo() {
		t.Fatal("expected single undo step")
	}
	if got := buf.String(); got != original {
		t.Fatalf("after undo:\n got: %q\nwant: %q", got, original)
	}
}

func TestDetectInsertSpaces(t *testing.T) {
	goBuf := editor.NewBuffer("package main\nfunc main() {\n\tprintln()\n}\n")
	if detectInsertSpaces(goBuf.Snapshot(), "go") {
		t.Error("expected tabs for Go buffer")
	}
	pyBuf := editor.NewBuffer("def f():\n    return 1\n")
	if !detectInsertSpaces(pyBuf.Snapshot(), "python") {
		t.Error("expected spaces for Python buffer")
	}
}
