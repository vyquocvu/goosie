package browser

import (
	"fmt"

	"github.com/vyquocvu/goosie/internal/frame"
)

type PaintStageNames struct {
	Build  string
	Paint  string
	Bounds string
	Budget string
}

type PaintedDocument struct {
	Layer      *frame.Layer
	DocHeight  int32
	Background frame.Color
	Session    any
	FinalURL   string
}

type HTMLPaintCallbacks struct {
	Build      func(html string, authorCSS []string, viewportW float32) (any, error)
	Paint      func(sess any) (any, error)
	BuildLayer func(list any) any
	Extent     func(dl any) frame.Rect
	Bounds     func(sess any, painted frame.Rect) (frame.Rect, error)
	TileBudget func(extent frame.Rect) (int, int64, error)
	Assemble   func(dl any, extent frame.Rect, tiles int, bytes int64) *frame.Layer
	Background func(sess any) frame.Color
}

func PaintHTMLDocument(cb HTMLPaintCallbacks, stages PaintStageNames, html string, authorCSS []string, viewportW float32, finalURL string) (PaintedDocument, error) {
	sess, err := cb.Build(html, authorCSS, viewportW)
	if err != nil {
		return PaintedDocument{}, fmt.Errorf("goosie: %s: %w", stages.Build, err)
	}
	list, err := cb.Paint(sess)
	if err != nil {
		return PaintedDocument{}, fmt.Errorf("goosie: %s: %w", stages.Paint, err)
	}
	dl := cb.BuildLayer(list)
	extent, err := cb.Bounds(sess, cb.Extent(dl))
	if err != nil {
		return PaintedDocument{}, fmt.Errorf("goosie: %s: %w", stages.Bounds, err)
	}
	tiles, bytes, err := cb.TileBudget(extent)
	if err != nil {
		return PaintedDocument{}, fmt.Errorf("goosie: %s: %w", stages.Budget, err)
	}
	return PaintedDocument{
		Layer:      cb.Assemble(dl, extent, tiles, bytes),
		DocHeight:  extent.H(),
		Background: cb.Background(sess),
		Session:    sess,
		FinalURL:   finalURL,
	}, nil
}
