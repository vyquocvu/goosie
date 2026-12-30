package browser

import "github.com/vyquocvu/goosie/internal/perms"

func PermissionStateString(state perms.PermissionState) string {
	switch state {
	case perms.StateAllow:
		return "granted"
	case perms.StateBlock:
		return "denied"
	default:
		return "prompt"
	}
}

func ClipboardPermissionForName(name string) (perms.Permission, bool) {
	switch name {
	case "clipboard-read":
		return perms.PermissionClipboardRead, true
	case "clipboard-write":
		return perms.PermissionClipboardWrite, true
	}
	return "", false
}

func DocumentPermissions(mgr *perms.Manager, rawURL string) (origin string, jsAllowed, imgAllowed, cookiesAllowed bool) {
	origin = perms.NormalizeOrigin(rawURL)
	jsAllowed = mgr == nil || mgr.IsAllowed(origin, perms.PermissionJavaScript)
	imgAllowed = mgr == nil || mgr.IsAllowed(origin, perms.PermissionImages)
	cookiesAllowed = mgr == nil || mgr.IsAllowed(origin, perms.PermissionCookies)
	return origin, jsAllowed, imgAllowed, cookiesAllowed
}

func ClipboardPermissionStateFunc(mgr *perms.Manager) func(documentURL, name string) string {
	if mgr == nil {
		return nil
	}
	return func(documentURL, name string) string {
		permission, ok := ClipboardPermissionForName(name)
		if !ok {
			return "prompt"
		}
		return PermissionStateString(mgr.State(perms.NormalizeOrigin(documentURL), permission))
	}
}
