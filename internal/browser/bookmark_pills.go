package browser

import (
	"github.com/vyquocvu/goosie/internal/bookmarks"
	"github.com/vyquocvu/goosie/internal/frame"
)

type BookmarkPill struct {
	Entry bookmarks.Entry
	Label string
	Rect  frame.Rect
}

func LayoutBookmarkPills(entries []bookmarks.Entry, barY, barH, pillH, pillX0, fontSize, maxW, scale int32, measure func(string, int32) int32) []BookmarkPill {
	pillY := barY + (barH-pillH)/2
	pillX := pillX0
	pills := make([]BookmarkPill, 0, len(entries))
	for _, bm := range entries {
		label := bm.Title
		if label == "" {
			label = bm.URL
		}
		if len(label) > 20 {
			label = label[:18] + "..."
		}
		label = "★ " + label
		textW := measure(label, fontSize)
		pillW := textW + 12*scale
		if pillX+pillW > maxW-8*scale {
			break
		}
		rect := frame.Rect4(pillX, pillY, pillX+pillW, pillY+pillH)
		pills = append(pills, BookmarkPill{Entry: bm, Label: label, Rect: rect})
		pillX += pillW + 4*scale
	}
	return pills
}

func DrawBookmarksBar(buf *frame.Bitmap, pills []BookmarkPill, hoverIdx int, scale, barY, barH int32, text MenuTextDrawer) {
	barW := int32(buf.W)
	buf.FillRect(frame.Rect4(0, barY, barW, barY+barH), frame.RGB(248, 249, 250), nil)
	buf.FillRect(frame.Rect4(0, barY+barH-scale, barW, barY+barH), frame.RGB(218, 220, 224), nil)

	fontSize := int32(11 * scale)
	textCol := frame.RGB(60, 64, 67)
	hoverBg := frame.RGB(232, 240, 254)
	hoverText := frame.RGB(26, 115, 232)

	for i, p := range pills {
		col := textCol
		if i == hoverIdx {
			buf.FillRounded(p.Rect, PillCorners(float32(4*scale)), hoverBg, nil)
			col = hoverText
		}
		textX := p.Rect.X0 + 6*scale
		textY := p.Rect.Y0 + (p.Rect.H()-fontSize)/2 + fontSize*4/5
		text.MenuText(buf, p.Label, textX, textY, fontSize, col)
	}
}
