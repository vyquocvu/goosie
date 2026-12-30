package browser

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/userscript"
)

func ShouldAttachUserScripts(hasManager, jsAllowed, policyDisabled bool, matchedCount int) bool {
	return hasManager && jsAllowed && !policyDisabled && matchedCount > 0
}

func ShouldAttachMedia(hasBackend, hasClient bool) bool {
	return hasBackend && hasClient
}

func ShouldSniffDocumentCharset(hasHeaders bool, contentTypeHeader string) bool {
	return !hasHeaders || !strings.Contains(strings.ToLower(contentTypeHeader), "charset=")
}

func ImagePolicyAllowed(imgAllowed, cspAllows bool) bool {
	return imgAllowed && cspAllows
}

type SessionBaseValues struct {
	ViewportH        float32
	DevicePixelRatio float32
	DarkMode         bool
	HighContrast     bool
}

func BaseSessionValues(viewportH int, scale float32, darkMode, highContrast bool) SessionBaseValues {
	return SessionBaseValues{
		ViewportH:        float32(viewportH),
		DevicePixelRatio: scale,
		DarkMode:         darkMode,
		HighContrast:     highContrast,
	}
}

type SessionAssemblySnapshot struct {
	HasJSRuntime         bool
	HasUserScriptManager bool
	JSAllowed            bool
	PolicyDisabled       bool
	MatchedUserScripts   int
	HasMediaBackend      bool
	HasMediaClient       bool
	IsXMLDocument        bool
	IsTextualDocument    bool
	DeferImages          bool
	DeferFonts           bool
}

type SessionAssemblyPlan struct {
	AttachJSRuntime   bool
	AttachUserScripts bool
	AttachMedia       bool
	AppendXMLTree     bool
	WrapTextual       bool
	ImageOptionKind   DeferredOptionKind
	FontOptionKind    DeferredOptionKind
}

func PlanSessionAssembly(snap SessionAssemblySnapshot) SessionAssemblyPlan {
	return SessionAssemblyPlan{
		AttachJSRuntime:   snap.HasJSRuntime,
		AttachUserScripts: ShouldAttachUserScripts(snap.HasUserScriptManager, snap.JSAllowed, snap.PolicyDisabled, snap.MatchedUserScripts),
		AttachMedia:       ShouldAttachMedia(snap.HasMediaBackend, snap.HasMediaClient),
		AppendXMLTree:     snap.IsXMLDocument,
		WrapTextual:       !snap.IsXMLDocument && snap.IsTextualDocument,
		ImageOptionKind:   DeferredOptionKindFor(snap.DeferImages),
		FontOptionKind:    DeferredOptionKindFor(snap.DeferFonts),
	}
}

type DeferredOptionKind uint8

const (
	DeferredOptionImmediate DeferredOptionKind = iota
	DeferredOptionDeferred
)

func DeferredOptionKindFor(deferred bool) DeferredOptionKind {
	if deferred {
		return DeferredOptionDeferred
	}
	return DeferredOptionImmediate
}

func CollectMatchedUserScripts(enabled bool, documentStart, documentEnd func() []*userscript.Script) []*userscript.Script {
	if !enabled {
		return nil
	}
	start := documentStart()
	end := documentEnd()
	return append(start, end...)
}
