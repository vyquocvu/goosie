package browser

import (
	"strconv"
	"strings"

	"github.com/vyquocvu/goosie/internal/history"
	"github.com/vyquocvu/goosie/internal/js"
)

type NavHistoryAction uint8

const (
	NavHistoryNone NavHistoryAction = iota
	NavHistoryReplace
	NavHistoryPush
)

func NavHistoryActionFor(replaceHistory, noHistory bool) NavHistoryAction {
	if replaceHistory {
		return NavHistoryReplace
	}
	if !noHistory {
		return NavHistoryPush
	}
	return NavHistoryNone
}

func ShouldClearTraverseRequest(isPost bool, finalURL, requestedURL string) bool {
	return isPost && finalURL != requestedURL
}

func ShouldRecordVisit(incognito, hasHistory bool, finalURL string) bool {
	return !incognito && hasHistory && !strings.HasPrefix(strings.ToLower(finalURL), "goosie://")
}

func VisitTransitionOrOther(transition history.Transition) history.Transition {
	if transition == "" {
		return history.TransitionOther
	}
	return transition
}

func TitleOrURL(title, url string) string {
	if title == "" {
		return url
	}
	return title
}

func BroadcastHubFor(isPrivate bool, normal, incognito *js.BroadcastHub) *js.BroadcastHub {
	if isPrivate {
		return incognito
	}
	return normal
}

func StorageRegistryFor(isPrivate bool, normal, incognito *js.OriginStorageRegistry) *js.OriginStorageRegistry {
	if isPrivate {
		return incognito
	}
	return normal
}

func TabSessionID(ownerTabID uint64) string {
	if ownerTabID == 0 {
		return ""
	}
	return strconv.FormatUint(ownerTabID, 10)
}

func HasLoadSeed(urlCount int, windowHandle string) bool {
	return urlCount > 0 || windowHandle != ""
}

func TraversalScrollY(requested int32, hasLayer bool, layerBottomY1, viewportH int32) int32 {
	y := requested
	if hasLayer {
		if maxY := layerBottomY1 - viewportH; y > maxY {
			y = maxY
		}
	}
	if y < 0 {
		y = 0
	}
	return y
}
