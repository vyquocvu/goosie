package js

import (
	"github.com/dop251/goja"
	"github.com/vyquocvu/goosie/internal/dom"
)

type shadowPathStep struct {
	node       *dom.Node
	shadowRoot *dom.ShadowRoot
	target     *dom.Node
	rootShadow *dom.ShadowRoot
	obj        goja.Value
}

func (r *Runtime) buildShadowEventPath(target *dom.Node, composed bool) ([]shadowPathStep, bool) {
	if r == nil || target == nil {
		return nil, false
	}
	hasShadow := false
	steps := make([]shadowPathStep, 0, 8)
	current := target
	currentTarget := target
	currentRoot := r.shadowRootContainingNode(current)
	if currentRoot != nil {
		hasShadow = true
	}
	seen := make(map[interface{}]bool, 8)
	for current != nil {
		if seen[current] {
			break
		}
		seen[current] = true
		steps = append(steps, shadowPathStep{
			node:       current,
			target:     currentTarget,
			rootShadow: currentRoot,
		})
		if slot := current.AssignedSlot(); slot != nil {
			hasShadow = true
			current = slot
			currentRoot = r.shadowRootContainingNode(slot)
			continue
		}
		parent := current.Parent
		if parent == nil {
			break
		}
		if parent.ShadowRoot != nil && shadowRootContains(parent.ShadowRoot, current) {
			hasShadow = true
			sr := parent.ShadowRoot
			steps = append(steps, shadowPathStep{
				shadowRoot: sr,
				target:     currentTarget,
				rootShadow: sr,
			})
			if !composed && shadowRootContainsDeep(sr, target) {
				break
			}
			if shadowRootContainsDeep(sr, currentTarget) {
				currentTarget = sr.Host
			}
			current = sr.Host
			currentRoot = r.shadowRootContainingNode(current)
			continue
		}
		current = parent
	}
	return steps, hasShadow
}

func (r *Runtime) isShadowIncludingAncestor(ancestor *dom.ShadowRoot, step shadowPathStep) bool {
	if ancestor == nil {
		return true
	}
	if step.shadowRoot == ancestor {
		return true
	}
	for sr := step.rootShadow; sr != nil; sr = r.shadowRootContainingNode(sr.Host) {
		if sr == ancestor {
			return true
		}
	}
	return false
}

func (r *Runtime) stepVisibleFrom(other shadowPathStep, current shadowPathStep) bool {
	for sr := other.rootShadow; sr != nil; sr = r.shadowRootContainingNode(sr.Host) {
		if sr.Mode == "closed" && !r.isShadowIncludingAncestor(sr, current) {
			return false
		}
	}
	return true
}

func (r *Runtime) composedPathForStep(steps []shadowPathStep, includeWindow bool, current shadowPathStep) *goja.Object {
	values := make([]interface{}, 0, len(steps)+1)
	for _, step := range steps {
		if step.obj == nil {
			continue
		}
		if !r.stepVisibleFrom(step, current) {
			continue
		}
		values = append(values, step.obj)
	}
	if includeWindow {
		values = append(values, r.vm.GlobalObject())
	}
	return r.vm.NewArray(values...)
}

func (r *Runtime) dispatchWithShadowPath(target *dom.Node, ev *dom.Event, steps []shadowPathStep) bool {
	if target == nil || len(steps) == 0 {
		return true
	}
	includeWindow := false
	if r.domDoc != nil {
		for _, step := range steps {
			if step.node == &r.domDoc.Node {
				includeWindow = true
				break
			}
		}
	}
	for i := range steps {
		if steps[i].shadowRoot != nil {
			if root := r.shadowRootObjectFor(steps[i].shadowRoot); root != nil {
				steps[i].obj = root
			}
		} else if steps[i].node != nil {
			steps[i].obj = r.wrapNode(steps[i].node)
		}
	}
	defer ev.ClearPropagationFlags()
	ev.SetTarget(target)
	if r.activeEventObjects == nil {
		r.activeEventObjects = make(map[*dom.Event]goja.Value)
	}
	ownedEventObject := r.activeEventObjects[ev] == nil
	if ownedEventObject {
		r.activeEventObjects[ev] = r.wrapEvent(ev)
	}
	wrapped, _ := r.activeEventObjects[ev].(*goja.Object)
	if wrapped != nil {
		_ = wrapped.Set("__dispatching", true)
	}
	defer func() {
		if wrapped != nil {
			_ = wrapped.Set("__dispatching", false)
			_ = wrapped.Set("__composedPath", r.vm.NewArray())
			_ = wrapped.Set("currentTarget", goja.Null())
			_ = wrapped.Set("eventPhase", 0)
			if ev.AsInput() != nil {
				_ = wrapped.Set("__targetRanges", r.vm.NewArray())
			}
		}
		if ownedEventObject {
			delete(r.activeEventObjects, ev)
		}
	}()
	shouldContinue := func() bool {
		return r.isFullyActiveDocument(target.Doc)
	}
	invokeStep := func(step shadowPathStep, capture bool, phase dom.EventPhase) {
		ev.SetTarget(step.target)
		ev.SetPhase(phase)
		if wrapped != nil {
			_ = wrapped.Set("target", r.wrapNode(step.target))
			_ = wrapped.Set("srcElement", r.wrapNode(step.target))
			_ = wrapped.Set("__composedPath", r.composedPathForStep(steps, includeWindow, step))
		}
		if step.shadowRoot != nil {
			r.fireShadowRootEventPhase(step.shadowRoot, ev, capture, phase)
			return
		}
		ev.SetCurrentTarget(step.node)
		dom.FireListenersWhile(step.node, ev, capture, shouldContinue)
	}
	if includeWindow && !ev.PropagationStopped() {
		if wrapped != nil {
			windowStep := shadowPathStep{target: steps[len(steps)-1].target}
			_ = wrapped.Set("target", r.wrapNode(windowStep.target))
			_ = wrapped.Set("srcElement", r.wrapNode(windowStep.target))
			_ = wrapped.Set("__composedPath", r.composedPathForStep(steps, includeWindow, windowStep))
		}
		r.fireWindowListeners(ev, true)
		if ev.PropagationStopped() {
			return !ev.DefaultPrevented()
		}
	}
	for i := len(steps) - 1; i > 0; i-- {
		if ev.PropagationStopped() || !shouldContinue() {
			break
		}
		invokeStep(steps[i], true, dom.CapturingPhase)
	}
	if !ev.PropagationStopped() && shouldContinue() {
		invokeStep(steps[0], true, dom.AtTarget)
		if !ev.PropagationStopped() && shouldContinue() {
			invokeStep(steps[0], false, dom.AtTarget)
		}
	}
	if ev.Bubbles() && !ev.PropagationStopped() && shouldContinue() {
		for i := 1; i < len(steps); i++ {
			if ev.PropagationStopped() || !shouldContinue() {
				break
			}
			if ev.Type == "submit" && steps[i].node != nil && steps[i].node != target && steps[i].node.Element() && steps[i].node.Data == "form" {
				ev.StopPropagation()
				break
			}
			invokeStep(steps[i], false, dom.BubblingPhase)
		}
	}
	if includeWindow && ev.Bubbles() && !ev.PropagationStopped() && shouldContinue() {
		if wrapped != nil {
			windowStep := shadowPathStep{target: steps[len(steps)-1].target}
			_ = wrapped.Set("target", r.wrapNode(windowStep.target))
			_ = wrapped.Set("srcElement", r.wrapNode(windowStep.target))
			_ = wrapped.Set("__composedPath", r.composedPathForStep(steps, includeWindow, windowStep))
		}
		r.fireWindowListeners(ev, false)
	}
	ev.SetPhase(dom.NonePhase)
	ev.SetCurrentTarget(nil)
	return !ev.DefaultPrevented()
}
