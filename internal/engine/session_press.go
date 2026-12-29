package engine

import "github.com/vyquocvu/goosie/internal/dom"

type pressSelectionState struct {
	rangePointerNode  *dom.Node
	rangePointerMoved bool
	press             pressSequence
	pressRight        pressSequence
	pressMiddle       pressSequence
	auxPress          *auxPressSequence
	pressFocusChanged bool
	selActive         bool
	selAnchor         selPos
	selHead           selPos
	findMarks         []findMark
	findActive        int
}

type dragInteractionState struct {
	drag           *dragState
	testDriverDrag *testDriverDragCandidate
}
