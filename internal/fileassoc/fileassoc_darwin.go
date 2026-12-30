//go:build darwin

package fileassoc

import (
	"bytes"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	kCFStringEncodingUTF8 uint32 = 0x08000100
	kLSRolesAll           uint32 = 0xFFFFFFFF

	utTagClassFilenameExtension = "public.filename-extension"
	utTypeData                  = "public.data"
)

var (
	selMainBundle          = objc.RegisterName("mainBundle")
	selBundleIdentifier    = objc.RegisterName("bundleIdentifier")
	selBundleURL           = objc.RegisterName("bundleURL")
	selBundleWithURL       = objc.RegisterName("bundleWithURL:")
	selPath                = objc.RegisterName("path")
	selSharedWorkspace     = objc.RegisterName("sharedWorkspace")
	selURLsForAppsWithBid  = objc.RegisterName("URLsForApplicationsWithBundleIdentifier:")
	selURLForAppWithBid    = objc.RegisterName("URLForApplicationWithBundleIdentifier:")
	selURLForAppToOpenType = objc.RegisterName("URLForApplicationToOpenContentType:")
	selTypeWithIdentifier  = objc.RegisterName("typeWithIdentifier:")
	selDefaultManager      = objc.RegisterName("defaultManager")
	selDisplayNameAtPath   = objc.RegisterName("displayNameAtPath:")
	selCount               = objc.RegisterName("count")
	selObjectAtIndex       = objc.RegisterName("objectAtIndex:")
)

var ls struct {
	once                 sync.Once
	ok                   bool
	poolPush             uintptr
	poolPop              uintptr
	cfStringCreateBytes  func(alloc uintptr, bytes *byte, numBytes int64, encoding uint32, isExternal bool) uintptr
	cfStringGetLength    func(str uintptr) int64
	cfStringGetMaxSize   func(length int64, encoding uint32) int64
	cfStringGetCString   func(str uintptr, buf *byte, bufSize int64, encoding uint32) bool
	cfRelease            func(cf uintptr)
	cfURLFromFSPath      func(alloc uintptr, buf *byte, bufLen int64, isDir bool) uintptr
	utPreferredForTag    func(tagClass uintptr, tag uintptr, conformingTo uintptr) uintptr
	lsCopyDefaultHandler func(contentType uintptr, role uint32) uintptr
	lsSetDefaultHandler  func(contentType uintptr, role uint32, bundleID uintptr) int32
	lsRegisterURL        func(url uintptr, update bool) int32
	registerBundleOnce   sync.Once
}

func loadLS() bool {
	ls.once.Do(func() {
		frameworks := []string{
			"/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation",
			"/System/Library/Frameworks/CoreServices.framework/CoreServices",
			"/System/Library/Frameworks/UniformTypeIdentifiers.framework/UniformTypeIdentifiers",
			"/System/Library/Frameworks/AppKit.framework/AppKit",
		}
		handles := make([]uintptr, len(frameworks))
		for i, path := range frameworks {
			h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				return
			}
			handles[i] = h
		}
		libobjc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		if ls.poolPush, err = purego.Dlsym(libobjc, "objc_autoreleasePoolPush"); err != nil {
			return
		}
		if ls.poolPop, err = purego.Dlsym(libobjc, "objc_autoreleasePoolPop"); err != nil {
			return
		}
		cf, cs := handles[0], handles[1]
		purego.RegisterLibFunc(&ls.cfStringCreateBytes, cf, "CFStringCreateWithBytes")
		purego.RegisterLibFunc(&ls.cfStringGetLength, cf, "CFStringGetLength")
		purego.RegisterLibFunc(&ls.cfStringGetMaxSize, cf, "CFStringGetMaximumSizeForEncoding")
		purego.RegisterLibFunc(&ls.cfStringGetCString, cf, "CFStringGetCString")
		purego.RegisterLibFunc(&ls.cfRelease, cf, "CFRelease")
		purego.RegisterLibFunc(&ls.cfURLFromFSPath, cf, "CFURLCreateFromFileSystemRepresentation")
		purego.RegisterLibFunc(&ls.utPreferredForTag, cs, "UTTypeCreatePreferredIdentifierForTag")
		purego.RegisterLibFunc(&ls.lsCopyDefaultHandler, cs, "LSCopyDefaultRoleHandlerForContentType")
		purego.RegisterLibFunc(&ls.lsSetDefaultHandler, cs, "LSSetDefaultRoleHandlerForContentType")
		purego.RegisterLibFunc(&ls.lsRegisterURL, cs, "LSRegisterURL")
		ls.ok = true
	})
	return ls.ok
}

func withAutoreleasePool(fn func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool, _, _ := purego.SyscallN(ls.poolPush)
	defer purego.SyscallN(ls.poolPop, pool)
	fn()
}

func goToCFString(s string) uintptr {
	b := []byte(s)
	var ptr *byte
	if len(b) > 0 {
		ptr = &b[0]
	} else {
		var zero byte
		ptr = &zero
	}
	cf := ls.cfStringCreateBytes(0, ptr, int64(len(b)), kCFStringEncodingUTF8, false)
	runtime.KeepAlive(b)
	return cf
}

func cfStringToGo(cf uintptr) string {
	if cf == 0 {
		return ""
	}
	n := ls.cfStringGetLength(cf)
	if n <= 0 {
		return ""
	}
	maxSize := ls.cfStringGetMaxSize(n, kCFStringEncodingUTF8) + 1
	buf := make([]byte, maxSize)
	if !ls.cfStringGetCString(cf, &buf[0], maxSize, kCFStringEncodingUTF8) {
		return ""
	}
	if idx := bytes.IndexByte(buf, 0); idx >= 0 {
		buf = buf[:idx]
	}
	return string(buf)
}

func cfRelease(cf uintptr) {
	if cf != 0 {
		ls.cfRelease(cf)
	}
}

func nsStringToGo(id objc.ID) string {
	return cfStringToGo(uintptr(id))
}

func registerAppBundle(appPath string) {
	ls.registerBundleOnce.Do(func() {
		b := []byte(appPath)
		if len(b) == 0 {
			return
		}
		url := ls.cfURLFromFSPath(0, &b[0], int64(len(b)), true)
		runtime.KeepAlive(b)
		if url == 0 {
			return
		}
		defer cfRelease(url)
		_ = ls.lsRegisterURL(url, true)
	})
}

// Supported reports whether this platform manages default file associations.
func Supported() bool {
	return loadLS()
}

// BundleInfo identifies the registered Perch macOS app bundle.
func BundleInfo() BundleStatus {
	if !loadLS() {
		return BundleStatus{BundleID: DefaultBundleID}
	}
	var status BundleStatus
	withAutoreleasePool(func() {
		mainBundle := objc.Send[objc.ID](objc.ID(objc.GetClass("NSBundle")), selMainBundle)
		bid := ""
		path := ""
		if mainBundle != 0 {
			bid = nsStringToGo(objc.Send[objc.ID](mainBundle, selBundleIdentifier))
			if url := objc.Send[objc.ID](mainBundle, selBundleURL); url != 0 {
				path = nsStringToGo(objc.Send[objc.ID](url, selPath))
			}
		}
		if bid != "" && strings.HasSuffix(path, ".app") {
			registerAppBundle(path)
			status = BundleStatus{BundleID: bid, AppPath: path, Registered: true}
			return
		}
		ws := objc.Send[objc.ID](objc.ID(objc.GetClass("NSWorkspace")), selSharedWorkspace)
		if ws == 0 {
			status = BundleStatus{BundleID: DefaultBundleID}
			return
		}
		cfBid := goToCFString(DefaultBundleID)
		defer cfRelease(cfBid)
		urls := objc.Send[objc.ID](ws, selURLsForAppsWithBid, objc.ID(cfBid))
		if urls == 0 {
			status = BundleStatus{BundleID: DefaultBundleID}
			return
		}
		count := objc.Send[uint](urls, selCount)
		chosen := ""
		for i := range count {
			url := objc.Send[objc.ID](urls, selObjectAtIndex, i)
			if url == 0 {
				continue
			}
			p := nsStringToGo(objc.Send[objc.ID](url, selPath))
			if p == "/Applications/Perch.app" {
				chosen = p
				break
			}
			if chosen == "" && p != "" {
				chosen = p
			}
		}
		if chosen != "" {
			status = BundleStatus{BundleID: DefaultBundleID, AppPath: chosen, Registered: true}
			return
		}
		status = BundleStatus{BundleID: DefaultBundleID}
	})
	return status
}

// UTIForExtension resolves the preferred Uniform Type Identifier for ext.
func UTIForExtension(rawExt string) string {
	ext := NormalizeExtension(rawExt)
	if ext == "" || !loadLS() {
		return ""
	}
	cfClass := goToCFString(utTagClassFilenameExtension)
	defer cfRelease(cfClass)
	cfExt := goToCFString(ext)
	defer cfRelease(cfExt)
	cfData := goToCFString(utTypeData)
	defer cfRelease(cfData)
	cfUTI := ls.utPreferredForTag(cfClass, cfExt, cfData)
	defer cfRelease(cfUTI)
	return cfStringToGo(cfUTI)
}

func appDisplayName(bundleID string) string {
	if bundleID == "" || !loadLS() {
		return ""
	}
	name := ""
	withAutoreleasePool(func() {
		ws := objc.Send[objc.ID](objc.ID(objc.GetClass("NSWorkspace")), selSharedWorkspace)
		fm := objc.Send[objc.ID](objc.ID(objc.GetClass("NSFileManager")), selDefaultManager)
		if ws == 0 || fm == 0 {
			return
		}
		cfBid := goToCFString(bundleID)
		defer cfRelease(cfBid)
		url := objc.Send[objc.ID](ws, selURLForAppWithBid, objc.ID(cfBid))
		if url == 0 {
			return
		}
		path := objc.Send[objc.ID](url, selPath)
		if path == 0 {
			return
		}
		display := nsStringToGo(objc.Send[objc.ID](fm, selDisplayNameAtPath, path))
		name = strings.TrimSuffix(display, ".app")
	})
	if name == "" {
		return bundleID
	}
	return name
}

// DefaultHandler returns the default handler bundle ID and display name for uti.
func DefaultHandler(uti string) (bundleID string, appName string) {
	if uti == "" || !loadLS() {
		return "", ""
	}
	cfUTI := goToCFString(uti)
	defer cfRelease(cfUTI)
	if cfBid := ls.lsCopyDefaultHandler(cfUTI, kLSRolesAll); cfBid != 0 {
		bundleID = cfStringToGo(cfBid)
		cfRelease(cfBid)
	}
	if bundleID == "" {
		withAutoreleasePool(func() {
			utClass := objc.GetClass("UTType")
			ws := objc.Send[objc.ID](objc.ID(objc.GetClass("NSWorkspace")), selSharedWorkspace)
			if utClass == 0 || ws == 0 {
				return
			}
			ut := objc.Send[objc.ID](objc.ID(utClass), selTypeWithIdentifier, objc.ID(cfUTI))
			if ut == 0 {
				return
			}
			url := objc.Send[objc.ID](ws, selURLForAppToOpenType, ut)
			if url == 0 {
				return
			}
			if bundle := objc.Send[objc.ID](objc.ID(objc.GetClass("NSBundle")), selBundleWithURL, url); bundle != 0 {
				bundleID = nsStringToGo(objc.Send[objc.ID](bundle, selBundleIdentifier))
			}
			if path := objc.Send[objc.ID](url, selPath); path != 0 {
				if fm := objc.Send[objc.ID](objc.ID(objc.GetClass("NSFileManager")), selDefaultManager); fm != 0 {
					appName = strings.TrimSuffix(nsStringToGo(objc.Send[objc.ID](fm, selDisplayNameAtPath, path)), ".app")
				}
			}
		})
	}
	if appName == "" && bundleID != "" {
		appName = appDisplayName(bundleID)
	}
	return bundleID, appName
}

// SetDefaultHandler registers bundleID as the system default handler for uti.
func SetDefaultHandler(uti string, bundleID string) error {
	if !loadLS() {
		return ErrUnsupported
	}
	if uti == "" || bundleID == "" {
		return fmt.Errorf("set default handler for %q to %q: empty identifier", uti, bundleID)
	}
	cfUTI := goToCFString(uti)
	defer cfRelease(cfUTI)
	cfBid := goToCFString(bundleID)
	defer cfRelease(cfBid)
	if status := ls.lsSetDefaultHandler(cfUTI, kLSRolesAll, cfBid); status != 0 {
		return fmt.Errorf("set default handler for %q to %q: OSStatus %d", uti, bundleID, status)
	}
	return nil
}

// UTIsForPreset returns the deduplicated UTIs associated with p.
func UTIsForPreset(p Preset) []string {
	var utis []string
	appendUnique := func(uti string) {
		if uti != "" && !slices.Contains(utis, uti) {
			utis = append(utis, uti)
		}
	}
	for _, ext := range p.Extensions {
		appendUnique(UTIForExtension(ext))
	}
	for _, extra := range p.ExtraUTIs {
		appendUnique(extra)
	}
	return utis
}

// InspectPresets queries the current default handler state for every preset.
func InspectPresets(perchBundleID string) []GroupStatus {
	presets := Presets()
	out := make([]GroupStatus, 0, len(presets))
	for _, p := range presets {
		utis := UTIsForPreset(p)
		byUTI := make(map[string]string, len(utis))
		perchCount := 0
		currentID := ""
		currentApp := ""
		for _, uti := range utis {
			bid, name := DefaultHandler(uti)
			byUTI[uti] = bid
			if strings.EqualFold(bid, perchBundleID) && perchBundleID != "" {
				perchCount++
			} else if currentID == "" && bid != "" {
				currentID = bid
				currentApp = name
			}
		}
		isDefault := len(utis) > 0 && perchCount == len(utis)
		partial := perchCount > 0 && perchCount < len(utis)
		if isDefault && currentApp == "" {
			currentID = perchBundleID
			currentApp = "Perch"
		}
		out = append(out, GroupStatus{
			Preset:     p,
			UTIs:       utis,
			IsDefault:  isDefault,
			Partial:    partial,
			CurrentApp: currentApp,
			CurrentID:  currentID,
			ByUTI:      byUTI,
		})
	}
	return out
}

// InspectExtension queries the default handler state for a single extension.
func InspectExtension(rawExt string, perchBundleID string) ExtensionStatus {
	ext := NormalizeExtension(rawExt)
	if ext == "" {
		return ExtensionStatus{}
	}
	uti := UTIForExtension(ext)
	bid, name := DefaultHandler(uti)
	return ExtensionStatus{
		Extension: ext,
		UTI:       uti,
		BundleID:  bid,
		AppName:   name,
		IsPerch:   perchBundleID != "" && strings.EqualFold(bid, perchBundleID),
	}
}
