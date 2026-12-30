// Package fileassoc queries and updates default application associations for
// source code, configuration, and markup files.
package fileassoc

import (
	"errors"
	"slices"
	"strings"
)

// ErrUnsupported is returned on platforms where Perch does not manage system
// default file associations.
var ErrUnsupported = errors.New("default file associations are only supported on macOS")

// DefaultBundleID identifies Perch's packaged macOS application.
const DefaultBundleID = "dev.perch.app"

// Category groups related file type presets in Settings.
type Category uint8

const (
	// CategoryDocs groups markup and plain text presets.
	CategoryDocs Category = iota
	// CategoryConfig groups structured configuration presets.
	CategoryConfig
	// CategoryCode groups programming language presets.
	CategoryCode
)

// Preset describes a toggleable group of file extensions.
type Preset struct {
	ID         string
	Category   Category
	Name       string
	Extensions []string
	ExtraUTIs  []string
}

// BundleStatus describes the registered Perch app bundle on this system.
type BundleStatus struct {
	BundleID   string
	AppPath    string
	Registered bool
}

// GroupStatus summarizes the current system default handler for a Preset.
type GroupStatus struct {
	Preset     Preset
	UTIs       []string
	IsDefault  bool
	Partial    bool
	CurrentApp string
	CurrentID  string
	ByUTI      map[string]string
}

// ExtensionStatus summarizes the current system default handler for one extension.
type ExtensionStatus struct {
	Extension string
	UTI       string
	BundleID  string
	AppName   string
	IsPerch   bool
}

var allPresets = []Preset{
	// Documentation & text.
	{ID: "markdown", Category: CategoryDocs, Name: "Markdown", Extensions: []string{"md", "markdown", "mdx"}},
	{ID: "text", Category: CategoryDocs, Name: "Plain Text", Extensions: []string{"txt"}},
	{ID: "log", Category: CategoryDocs, Name: "Logs", Extensions: []string{"log"}},
	// Configuration & data.
	{ID: "yaml", Category: CategoryConfig, Name: "YAML", Extensions: []string{"yaml", "yml"}},
	{ID: "json", Category: CategoryConfig, Name: "JSON", Extensions: []string{"json", "jsonc", "jsonl"}},
	{ID: "toml", Category: CategoryConfig, Name: "TOML", Extensions: []string{"toml"}},
	{ID: "env", Category: CategoryConfig, Name: "Env & INI", Extensions: []string{"env", "ini", "conf", "cfg"}},
	{ID: "xml", Category: CategoryConfig, Name: "XML", Extensions: []string{"xml"}},
	// Source code.
	{ID: "go", Category: CategoryCode, Name: "Go", Extensions: []string{"go"}},
	{ID: "typescript", Category: CategoryCode, Name: "TypeScript", Extensions: []string{"ts", "tsx"}, ExtraUTIs: []string{"com.microsoft.typescript"}},
	{ID: "javascript", Category: CategoryCode, Name: "JavaScript", Extensions: []string{"js", "jsx", "mjs"}},
	{ID: "python", Category: CategoryCode, Name: "Python", Extensions: []string{"py"}},
	{ID: "rust", Category: CategoryCode, Name: "Rust", Extensions: []string{"rs"}},
	{ID: "shell", Category: CategoryCode, Name: "Shell", Extensions: []string{"sh", "zsh", "bash"}},
	{ID: "sql", Category: CategoryCode, Name: "SQL", Extensions: []string{"sql"}},
	{ID: "web", Category: CategoryCode, Name: "HTML & CSS", Extensions: []string{"html", "css"}},
	{ID: "c_cpp", Category: CategoryCode, Name: "C / C++", Extensions: []string{"c", "h", "cpp", "hpp"}},
	{ID: "swift", Category: CategoryCode, Name: "Swift", Extensions: []string{"swift"}},
}

// Presets returns a copy of Perch's built-in file type presets.
func Presets() []Preset {
	return slices.Clone(allPresets)
}

// NormalizeExtension trims whitespace and leading dots, lowercases, and
// validates raw as a safe file extension. It returns "" when invalid.
func NormalizeExtension(raw string) string {
	ext := strings.TrimSpace(raw)
	ext = strings.TrimLeft(ext, ".")
	ext = strings.ToLower(ext)
	if ext == "" || len(ext) > 32 {
		return ""
	}
	for i := range len(ext) {
		ch := ext[i]
		validChar := (ch >= 'a' && ch <= 'z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '-' || ch == '_' || ch == '+'
		if !validChar {
			return ""
		}
	}
	return ext
}

// FallbackRestoreBundleID returns a sensible macOS system app bundle ID when
// disabling an association that has no recorded prior handler.
func FallbackRestoreBundleID(ext string) string {
	switch NormalizeExtension(ext) {
	case "log":
		return "com.apple.Console"
	case "html", "htm":
		return "com.apple.Safari"
	default:
		return "com.apple.TextEdit"
	}
}
