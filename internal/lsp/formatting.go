package lsp

import (
	"context"
	"encoding/json"
	"fmt"
)

// TextEdit is a single replacement returned by textDocument/formatting.
type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

// FormattingOptions configures server-side document formatting.
type FormattingOptions struct {
	TabSize      int  `json:"tabSize"`
	InsertSpaces bool `json:"insertSpaces"`
}

// FormatDocument asks the server to format document using textDocument/formatting.
func (c *Client) FormatDocument(ctx context.Context, document Document, options FormattingOptions) ([]TextEdit, error) {
	if !c.capabilities.DocumentFormatting {
		return nil, ErrUnsupported
	}
	if err := c.Sync(document); err != nil {
		return nil, err
	}
	if options.TabSize <= 0 {
		options.TabSize = 4
	}
	params, err := json.Marshal(struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Options FormattingOptions `json:"options"`
	}{
		TextDocument: struct {
			URI string `json:"uri"`
		}{URI: pathToURI(document.Path)},
		Options: options,
	})
	if err != nil {
		return nil, fmt.Errorf("encode formatting request: %w", err)
	}
	result, err := c.call(ctx, "textDocument/formatting", params)
	if err != nil {
		return nil, fmt.Errorf("format document %q: %w", document.Path, err)
	}
	if len(result) == 0 || string(result) == "null" {
		return nil, nil
	}
	var edits []TextEdit
	if err := json.Unmarshal(result, &edits); err != nil {
		return nil, fmt.Errorf("decode formatting edits for %q: %w", document.Path, err)
	}
	return edits, nil
}
