package engine

import (
	"testing"
	"time"

	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/layout"
	"github.com/vyquocvu/goosie/internal/style"
)

func makeRefreshPaintOnlySession(n int) *Session {
	s := &Session{}
	s.Arena = layout.NewArena()
	s.Arena.Objects = make([]layout.Object, 0, n)
	s.Styles = make(map[dom.NodeID]*style.ComputedStyle, n)
	for i := 0; i < n; i++ {
		id := dom.NodeID(i + 1)
		node := &dom.Node{ID: id}
		st := &style.ComputedStyle{Opacity: 1}
		s.Styles[id] = st
		s.Arena.Objects = append(s.Arena.Objects, layout.Object{Node: node, Style: st})
	}
	animID := dom.NodeID(1)
	s.Transitions = &TransitionTracker{active: []*ActiveTransition{{
		NodeID:    animID,
		Property:  "opacity",
		StartNum:  0,
		EndNum:    1,
		StartTime: time.Unix(0, 0),
		Duration:  0,
	}}}
	return s
}

func TestRefreshPaintOnlyAnimationStylesAllocsDoNotScaleWithArena(t *testing.T) {
	small := makeRefreshPaintOnlySession(16)
	big := makeRefreshPaintOnlySession(4096)
	now := time.Unix(1, 0)

	smallAllocs := testing.AllocsPerRun(100, func() { small.refreshPaintOnlyAnimationStyles(now) })
	bigAllocs := testing.AllocsPerRun(100, func() { big.refreshPaintOnlyAnimationStyles(now) })

	if bigAllocs > smallAllocs+2 {
		t.Fatalf("refreshPaintOnlyAnimationStyles allocs scaled with arena size: small=%v big=%v", smallAllocs, bigAllocs)
	}
}
