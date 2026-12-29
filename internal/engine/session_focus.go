package engine

import (
	"sync/atomic"

	"github.com/vyquocvu/goosie/internal/dom"
)

type focusKeyboardState struct {
	focus                  *dom.Node
	focusTabAfter          *dom.Node
	focusTabBefore         *dom.Node
	focusState             atomic.Pointer[dom.Node]
	removalObservedDoc     *dom.Document
	hovered                *dom.Node
	active                 *dom.Node
	keyboardActive         *dom.Node
	keyboardActiveMarked   []*dom.Node
	keyboardFocusModality  bool
	pendingKey             *heldKey
	keysDown               map[string]bool
	lastKeyDownIdentity    string
	lastKeyDownRepeat      bool
	caret                  int
	controlSelectionAnchor int
	controlSelectionActive bool
	marked                 string
	markedNode             dom.NodeID
	markedHasNode          bool
	markedOffset           int
	imeComposing           bool
	focusValue             string
	focusUserChanged       bool
	focusStylePending      bool
	segmentedFocus         *segmentedInputState
}
