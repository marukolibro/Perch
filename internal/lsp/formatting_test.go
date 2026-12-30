package lsp

import (
	"encoding/json"
	"testing"
)

func TestParseCapabilitiesDocumentFormatting(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "true", raw: `{"capabilities":{"documentFormattingProvider":true}}`, want: true},
		{name: "object", raw: `{"capabilities":{"documentFormattingProvider":{"workDoneProgress":true}}}`, want: true},
		{name: "false", raw: `{"capabilities":{"documentFormattingProvider":false}}`, want: false},
		{name: "null", raw: `{"capabilities":{"documentFormattingProvider":null}}`, want: false},
		{name: "omitted", raw: `{"capabilities":{}}`, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caps, err := parseCapabilities(json.RawMessage(tc.raw))
			if err != nil {
				t.Fatalf("parseCapabilities: %v", err)
			}
			if caps.DocumentFormatting != tc.want {
				t.Fatalf("DocumentFormatting = %v, want %v", caps.DocumentFormatting, tc.want)
			}
		})
	}
}
