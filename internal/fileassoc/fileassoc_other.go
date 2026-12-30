//go:build !darwin

package fileassoc

// Supported reports whether this platform manages default file associations.
func Supported() bool {
	return false
}

// BundleInfo identifies the registered Perch app bundle.
func BundleInfo() BundleStatus {
	return BundleStatus{BundleID: DefaultBundleID}
}

// UTIForExtension resolves the preferred Uniform Type Identifier for ext.
func UTIForExtension(string) string {
	return ""
}

// DefaultHandler returns the default handler bundle ID and display name for uti.
func DefaultHandler(string) (string, string) {
	return "", ""
}

// SetDefaultHandler registers bundleID as the system default handler for uti.
func SetDefaultHandler(string, string) error {
	return ErrUnsupported
}

// UTIsForPreset returns the deduplicated UTIs associated with p.
func UTIsForPreset(Preset) []string {
	return nil
}

// InspectPresets queries the current default handler state for every preset.
func InspectPresets(string) []GroupStatus {
	return nil
}

// InspectExtension queries the default handler state for a single extension.
func InspectExtension(string, string) ExtensionStatus {
	return ExtensionStatus{}
}
