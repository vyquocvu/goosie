package engine

import "sync/atomic"

type animationPendingState struct {
	pendingTransitionEnds []*ActiveTransition
	pendingAnimationEnds  []AnimationEvent
	pendingTransitionEvts []TransitionLifecycleEvent
}

type pipelineState struct {
	workCounts  pipelineWorkCounts
	styleDirty  atomic.Bool
	layoutDirty atomic.Bool
}
