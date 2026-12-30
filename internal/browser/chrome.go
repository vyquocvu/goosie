package browser

import "github.com/vyquocvu/goosie/internal/frame"

func ChromeHeight(fullscreen, standalone, showBookmarksBar bool, scale, totalH, bookmarksH int32) int32 {
	if fullscreen || standalone {
		return 0
	}
	h := totalH
	if showBookmarksBar {
		h += bookmarksH
	}
	return h * scale
}

type HoverZone uint8

const (
	HoverZoneNone HoverZone = iota
	HoverZoneContent
	HoverZoneBookmarksBar
	HoverZoneTabBar
)

func ClassifyHoverZone(posY, chromeH, tabBarBottom, totalBottom int32, showBookmarksBar, hasContentCursor bool) HoverZone {
	switch {
	case posY >= chromeH && hasContentCursor:
		return HoverZoneContent
	case showBookmarksBar && posY >= totalBottom && posY < chromeH:
		return HoverZoneBookmarksBar
	case posY >= tabBarBottom && posY < totalBottom:
		return HoverZoneTabBar
	}
	return HoverZoneNone
}

func HitRectIndex(count int, rectAt func(int) frame.Rect, x, y int32) int32 {
	for i := 0; i < count; i++ {
		r := rectAt(i)
		if x >= r.X0 && x < r.X1 && y >= r.Y0 && y < r.Y1 {
			return int32(i)
		}
	}
	return -1
}

func ClampStripOffset(offset, max int32) int32 {
	if offset > max {
		return max
	}
	return offset
}
