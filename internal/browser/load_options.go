package browser

import (
	"github.com/vyquocvu/goosie/internal/download"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/perms"
	"github.com/vyquocvu/goosie/internal/userscript"
)

type LoadOptionKind uint8

const (
	LoadOptionUnknown LoadOptionKind = iota
	LoadOptionDownloadManager
	LoadOptionStorageRegistry
	LoadOptionSessionID
	LoadOptionUserScriptManager
	LoadOptionPermsManager
	LoadOptionBroadcastHub
	LoadOptionClipboardProvider
	LoadOptionSavePathPicker
)

func ClassifyLoadOption(ex any) LoadOptionKind {
	switch ex.(type) {
	case *download.Manager:
		return LoadOptionDownloadManager
	case *js.OriginStorageRegistry:
		return LoadOptionStorageRegistry
	case string:
		return LoadOptionSessionID
	case *userscript.Manager:
		return LoadOptionUserScriptManager
	case *perms.Manager:
		return LoadOptionPermsManager
	case *js.BroadcastHub:
		return LoadOptionBroadcastHub
	}
	if _, ok := ex.(js.ClipboardProvider); ok {
		return LoadOptionClipboardProvider
	}
	if _, ok := ex.(SavePathPicker); ok {
		return LoadOptionSavePathPicker
	}
	return LoadOptionUnknown
}

func ExecuteLoadURLOptions(extra []any, apply func(ex any, kind LoadOptionKind)) {
	for _, ex := range extra {
		apply(ex, ClassifyLoadOption(ex))
	}
}
