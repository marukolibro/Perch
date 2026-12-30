package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// formatBuiltin formats supported languages directly inside Perch with zero
// external LSP dependencies. It returns handled=false for other languages.
func formatBuiltin(langName string, src string, tabSize int) (formatted string, handled bool, err error) {
	switch strings.ToLower(strings.TrimSpace(langName)) {
	case "go":
		out, fmtErr := format.Source([]byte(src))
		if fmtErr != nil {
			return "", true, fmtErr
		}
		return string(out), true, nil
	case "json":
		indentWidth := tabSize
		if indentWidth <= 0 {
			indentWidth = 2
		}
		var buf bytes.Buffer
		if indentErr := json.Indent(&buf, []byte(src), "", strings.Repeat(" ", indentWidth)); indentErr != nil {
			return "", true, describeJSONError(src, indentErr)
		}
		if strings.HasSuffix(src, "\n") || len(buf.Bytes()) > 0 {
			buf.WriteByte('\n')
		}
		return buf.String(), true, nil
	default:
		return "", false, nil
	}
}

func describeJSONError(src string, err error) error {
	var synErr *json.SyntaxError
	if !errors.As(err, &synErr) {
		return err
	}
	offset := int(max(0, min(synErr.Offset-1, int64(len(src)))))
	prefix := src[:offset]
	line := strings.Count(prefix, "\n") + 1
	lastNL := strings.LastIndexByte(prefix, '\n')
	col := offset - lastNL
	return fmt.Errorf("%s (line %d, col %d)", synErr.Error(), line, col)
}

// minimalReplaceEdit shrinks a full-document replacement to its differing middle
// span so Buffer.Edit preserves cursor locality and creates a single undo step.
func minimalReplaceEdit(oldText string, newText string) editor.Edit {
	prefix := 0
	minLen := min(len(oldText), len(newText))
	for prefix < minLen && oldText[prefix] == newText[prefix] {
		prefix++
	}
	oldEnd := len(oldText)
	newEnd := len(newText)
	for oldEnd > prefix && newEnd > prefix && oldText[oldEnd-1] == newText[newEnd-1] {
		oldEnd--
		newEnd--
	}
	return editor.Edit{Start: prefix, End: oldEnd, Text: newText[prefix:newEnd]}
}
