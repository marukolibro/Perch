package app

import (
	"strings"
	"testing"
)

func TestFormatBuiltinGoAndJSON(t *testing.T) {
	goOut, handled, err := formatBuiltin("Go", "package main\nfunc  foo()  {println(1)}\n", 0)
	if !handled || err != nil {
		t.Fatalf("Go format: handled=%v err=%v", handled, err)
	}
	if !strings.Contains(goOut, "func foo() { println(1) }") {
		t.Fatalf("unexpected Go output: %q", goOut)
	}

	jsonOut, handled, err := formatBuiltin("JSON", `{"a":1,"b":[2,3]}`, 2)
	if !handled || err != nil {
		t.Fatalf("JSON format: handled=%v err=%v", handled, err)
	}
	wantJSON := "{\n  \"a\": 1,\n  \"b\": [\n    2,\n    3\n  ]\n}\n"
	if jsonOut != wantJSON {
		t.Fatalf("JSON output:\n got: %q\nwant: %q", jsonOut, wantJSON)
	}

	if _, handled, err := formatBuiltin("JSON", `{"a":}`, 2); !handled || err == nil || !strings.Contains(err.Error(), "line 1") {
		t.Fatalf("expected JSON syntax error with line info, got handled=%v err=%v", handled, err)
	}

	if _, handled, err := formatBuiltin("Python", "x=1\n", 4); handled || err != nil {
		t.Fatalf("expected Python unhandled, got handled=%v err=%v", handled, err)
	}
}

func TestMinimalReplaceEdit(t *testing.T) {
	edit := minimalReplaceEdit("hello world!", "hello perch!")
	if edit.Start != 6 || edit.End != 11 || edit.Text != "perch" {
		t.Fatalf("edit = %+v, want {Start:6 End:11 Text:perch}", edit)
	}
}
