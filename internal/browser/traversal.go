package browser

type TraverseOutcome uint8

const (
	TraverseNoop TraverseOutcome = iota
	TraversePromptResubmit
	TraverseLocal
	TraverseNavigate
)

func PlanTraverse(delta int, peekOK bool, url string, isPost, sameDocument bool, base, urlCount int) (TraverseOutcome, int) {
	if !peekOK || url == "" {
		return TraverseNoop, 0
	}
	if isPost {
		return TraversePromptResubmit, base + delta
	}
	if sameDocument {
		return TraverseLocal, base + delta
	}
	targetIndex := base + delta
	if targetIndex < 0 || targetIndex >= urlCount {
		return TraverseNoop, 0
	}
	return TraverseNavigate, targetIndex
}

type TraverseExecDeps struct {
	PromptResubmit func() bool
	ApplyLocal     func()
	Navigate       func()
}

type TraverseSeedSource uint8

const (
	TraverseSeedEmpty TraverseSeedSource = iota
	TraverseSeedFirst
	TraverseSeedSnapshot
)

func SelectTraverseSeedSource(hasSeeds bool, snapshotURLCount func() int) TraverseSeedSource {
	if hasSeeds {
		return TraverseSeedFirst
	}
	if snapshotURLCount() > 0 {
		return TraverseSeedSnapshot
	}
	return TraverseSeedEmpty
}

func ExecuteTraverseNavigation(outcome TraverseOutcome, sameDoc bool, deps TraverseExecDeps) {
	switch outcome {
	case TraversePromptResubmit:
		if deps.PromptResubmit() {
			return
		}
		if sameDoc {
			deps.ApplyLocal()
			return
		}
		deps.Navigate()
	case TraverseLocal:
		deps.ApplyLocal()
	case TraverseNavigate:
		deps.Navigate()
	}
}
