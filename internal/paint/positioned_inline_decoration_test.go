package paint

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/frame"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func TestPositionedInlineWithoutFragmentsPaintsItsOwnBackground(t *testing.T) {
	a := layout.NewArena()
	rootID, root := a.Alloc()
	root.Style = &style.ComputedStyle{Display: style.DisplayBlock, Visibility: "visible"}
	kidID, kid := a.Alloc()
	kid.Style = &style.ComputedStyle{
		Display:         style.DisplayInline,
		Position:        style.PositionAbsolute,
		Visibility:      "visible",
		BackgroundColor: css.Color{R: 255, A: 255},
	}
	kid.W, kid.H = 40, 30
	a.Link(rootID, kidID)

	list := NewList(8)
	NewBuilder(list, a, 1, nil).Build(rootID)

	want := frame.Rect{X0: 0, Y0: 0, X1: 40, Y1: 30}
	for _, c := range list.All() {
		if c.Kind == CmdFill && c.Rect == want {
			return
		}
	}
	t.Fatalf("the positioned inline box %v painted no background of its own: %v", want, list.All())
}

func TestInFlowInlineWithFragmentsKeepsFragmentDecoration(t *testing.T) {
	a := layout.NewArena()
	rootID, root := a.Alloc()
	root.Style = &style.ComputedStyle{Display: style.DisplayBlock, Visibility: "visible"}
	kidID, kid := a.Alloc()
	kid.Style = &style.ComputedStyle{
		Display:         style.DisplayInline,
		Visibility:      "visible",
		BackgroundColor: css.Color{R: 255, A: 255},
	}
	kid.W, kid.H = 40, 30
	kid.InlineFragments = append(kid.InlineFragments, frame.RectF{X0: 0, Y0: 0, X1: 20, Y1: 30})
	a.Link(rootID, kidID)

	list := NewList(8)
	NewBuilder(list, a, 1, nil).Build(rootID)

	want := frame.Rect{X0: 0, Y0: 0, X1: 40, Y1: 30}
	for _, c := range list.All() {
		if c.Kind == CmdFill && c.Rect == want {
			t.Fatalf("an in-flow inline box with fragments painted its whole border box %v on top of its fragments", want)
		}
	}
}
