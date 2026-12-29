package engine

import (
	"strings"

	"github.com/vyquocvu/goosie/internal/ax"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func (b *axBuilder) collect(obj *layout.Object) ([]ax.Node, string) {
	var kids []ax.Node
	var words []string
	lastWasText := false
	appendText := func(t string, bx0, by0, bx1, by1 float32) {
		if n := len(kids); lastWasText && n > 0 && kids[n-1].Role == ax.RoleStaticText {
			k := &kids[n-1]
			k.Label += " " + t
			if bx0 < k.X0 {
				k.X0 = bx0
			}
			if by0 < k.Y0 {
				k.Y0 = by0
			}
			if bx1 > k.X1 {
				k.X1 = bx1
			}
			if by1 > k.Y1 {
				k.Y1 = by1
			}
			return
		}
		kids = append(kids, ax.Node{Role: ax.RoleStaticText, Label: t,
			X0: bx0, Y0: by0, X1: bx1, Y1: by1})
		lastWasText = true
	}
	for k := obj.FirstKid; k != 0 && int(k) < len(b.objs); k = b.objs[k].NextSibling {
		ck := &b.objs[k]
		if ck.Node != nil && ck.Node.Type == dom.NodeText {
			if t := strings.TrimSpace(ck.TextContent()); t != "" {
				if rx0, ry0, rx1, ry1 := ck.BorderRect(); rx0 < rx1 && ry0 < ry1 {
					words = append(words, t)
					appendText(t, rx0, ry0, rx1, ry1)
				}
			}
			continue
		}
		node, bubble := b.visit(k)
		if node != nil {
			kids = append(kids, *node)
			lastWasText = false
			continue
		}
		if bubble.text != "" {
			words = append(words, bubble.text)
			appendText(bubble.text, bubble.x0, bubble.y0, bubble.x1, bubble.y1)
		}
	}
	return kids, strings.Join(words, " ")
}

func (b *axBuilder) bounds(obj *layout.Object, kids []ax.Node) (x0, y0, x1, y1 float32) {
	x0, y0, x1, y1 = obj.BorderRect()
	if x0 < x1 && y0 < y1 {
		return
	}
	for _, k := range kids {
		if k.X1 <= k.X0 && k.Y1 <= k.Y0 {
			continue
		}
		if x1 <= x0 && y1 <= y0 {
			x0, y0, x1, y1 = k.X0, k.Y0, k.X1, k.Y1
			continue
		}
		if k.X0 < x0 {
			x0 = k.X0
		}
		if k.Y0 < y0 {
			y0 = k.Y0
		}
		if k.X1 > x1 {
			x1 = k.X1
		}
		if k.Y1 > y1 {
			y1 = k.Y1
		}
	}
	return
}

func (b *axBuilder) inlineBox(obj *layout.Object) bool {
	return obj.Style != nil && obj.Style.Display == style.DisplayInline
}
