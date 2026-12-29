package engine

import "github.com/vyquocvu/goosie/internal/dom"

type touchState struct {
	touches       map[string]*dom.Touch
	touchGestures map[string]*touchGesture
	touchSeq      int
}
