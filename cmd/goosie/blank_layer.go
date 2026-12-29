package main

import (
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/paint"
)

func blankLayer(dev frame.Size) (*paint.LayerDL, *frame.Layer) {
	list := paint.NewList(1)
	list.Append(paint.DisplayCmd{
		Kind:  paint.CmdFill,
		Rect:  frame.Rect4(0, 0, dev.W, dev.H),
		Color: frame.RGB(255, 255, 255),
	})
	dl := list.Build(1)
	cols := (dev.W + frame.TileSize - 1) / frame.TileSize
	rows := (dev.H + frame.TileSize - 1) / frame.TileSize
	budgetTiles := int64(rows*cols) + 8
	pool := frame.NewBitmapPool(frame.Size{W: frame.TileSize, H: frame.TileSize}, int(budgetTiles))
	layer := frame.NewLayer(1, dl.Extent(), budgetTiles*frame.TileSizeBytes(), pool)
	layer.SetContent(dl)
	return dl, layer
}
