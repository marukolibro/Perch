package fileassoc

import (
	"runtime"
	"testing"
)

func TestNormalizeExtensionAndHelpers(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"md", "md"},
		{".MD", "md"},
		{"  ..yaml  ", "yaml"},
		{"c++", "c++"},
		{"ts-node", "ts-node"},
		{"", ""},
		{"...", ""},
		{"a/b", ""},
		{"foo bar", ""},
		{"a.b", ""},
	}
	for _, tc := range cases {
		if got := NormalizeExtension(tc.in); got != tc.want {
			t.Errorf("NormalizeExtension(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := FallbackRestoreBundleID("log"); got != "com.apple.Console" {
		t.Errorf("log fallback = %q", got)
	}
	if got := FallbackRestoreBundleID(".HTML"); got != "com.apple.Safari" {
		t.Errorf("html fallback = %q", got)
	}
	if got := FallbackRestoreBundleID("go"); got != "com.apple.TextEdit" {
		t.Errorf("go fallback = %q", got)
	}
	if len(Presets()) == 0 {
		t.Fatal("Presets() returned empty slice")
	}
}

func TestReadOnlyDarwinInspection(t *testing.T) {
	if runtime.GOOS != "darwin" {
		if Supported() {
			t.Fatal("expected unsupported outside darwin")
		}
		return
	}
	if !Supported() {
		t.Fatal("expected Supported() == true on darwin")
	}
	for _, ext := range []string{"md", "go", "yaml"} {
		uti := UTIForExtension(ext)
		if uti == "" {
			t.Errorf("UTIForExtension(%q) returned empty string", ext)
		}
	}
	bundle := BundleInfo()
	if bundle.BundleID == "" {
		t.Fatal("BundleInfo().BundleID is empty")
	}
	groups := InspectPresets(bundle.BundleID)
	if len(groups) != len(Presets()) {
		t.Fatalf("InspectPresets len = %d, want %d", len(groups), len(Presets()))
	}
	for _, g := range groups {
		if len(g.UTIs) == 0 {
			t.Errorf("preset %q resolved no UTIs", g.Preset.ID)
		}
	}
}
