package main

import (
	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/raster"
	"github.com/vyquocvu/goosie/internal/tabs"
)

const (
	menuItemHeight = browser.MenuItemHeight
	menuWidth      = browser.MenuWidth
	menuPadding    = browser.MenuPadding
)

type ContextMenuItem = browser.ContextMenuItem

type ContextMenu = browser.ContextMenu

func NewContextMenu() *ContextMenu {
	return browser.NewContextMenu()
}

type menuTextDrawer struct{ fonts *raster.Fonts }

func (d menuTextDrawer) MenuText(buf *frame.Bitmap, text string, x, y int32, size int32, color frame.Color) {
	drawMenuText(buf, d.fonts, text, x, y, size, color)
}

func drawMenuText(buf *frame.Bitmap, fonts *raster.Fonts, text string, x, y int32, size int32, color frame.Color) {
	if fonts == nil || text == "" {
		return
	}
	var penFixed int32
	for _, rn := range text {
		g := fonts.Glyph(size, rn, frame.FontSlot{})
		advFixed := fonts.GlyphAdvanceFixed(size, rn, frame.FontSlot{})
		if g.Ok && g.Mask != nil {
			origin := frame.Point{X: x + (penFixed+32)>>6 + g.Bounds.X0, Y: y + g.Bounds.Y0}
			buf.BlitMask(g.Mask, origin, color, buf.Bounds(), nil)
		}
		penFixed += advFixed
	}
}

func BuildContextMenuItems(linkURL, imageURL, selText, focusedText string, isEditable, canBack, canForward bool) []ContextMenuItem {
	return browser.BuildContextMenuItems(linkURL, imageURL, selText, focusedText, isEditable, canBack, canForward)
}

func BuildTabContextMenuItems(tab *tabs.Tab, tabIndex, tabCount int, canReopen bool) []ContextMenuItem {
	return browser.BuildTabContextMenuItems(tab.Pinned(), tab.ID(), tab.URL(), tabIndex, tabCount, canReopen)
}
