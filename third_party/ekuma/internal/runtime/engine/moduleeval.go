// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"cmp"
	"container/list"
	"iter"
	"slices"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/modulegraph"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// asyncDepsCache memoizes asyncTransitiveDependencies results for acyclic linked
// non-TLA modules during a downward evaluation walk.
type asyncDepsCache map[*Module][]*Module

// moduleEvaluations tracks the evaluation order of the modules of an agent.
type moduleEvaluations struct {
	// asyncOrder is the last [[AsyncEvaluationOrder]] that was given out.
	asyncOrder int
}

// nextAsyncOrder returns a new [[AsyncEvaluationOrder]], greater than all the earlier ones.
func (e *moduleEvaluations) nextAsyncOrder() int {
	e.asyncOrder++
	return e.asyncOrder
}

// Evaluate implements Evaluate, after [Module.Link] when m is not linked. It returns the promise of the evaluation. A failure to load or
// link, which comes before any module code runs, is reported as an [*heap.Error].
func (m *Module) Evaluate() (heap.Value, error) {
	cx := &m.ref.realm.context
	return cx.enter(func() heap.Value {
		cx.loadAndLink(m)
		return cx.evaluateModule(m)
	})
}

func (root *Module) evaluationPromise() heap.Value {
	if root.topLevelCapability == nil {
		root.topLevelCapability = root.ref.realm.context.newIntrinsicCapability()
	}
	return heap.RawObjectValue(root.topLevelCapability.promise)
}

func (m *Module) resolveEvaluation() {
	if c := m.topLevelCapability; c != nil {
		m.ref.realm.context.ResolveCapability(c, heap.Undefined)
	}
}

// evaluateModule implements Evaluate: it returns the promise of the evaluation of m.
func (cx *ExecutionContext) evaluateModule(m *Module) heap.Value {
	if !m.isCyclic() {
		c := cx.newIntrinsicCapability()
		cx.ResolveCapability(c, heap.Undefined)
		return heap.RawObjectValue(c.promise)
	}

	if m.cycleRoot != nil {
		m = m.cycleRoot
	}
	if c := m.topLevelCapability; c != nil {
		return heap.RawObjectValue(c.promise)
	}
	promise := m.evaluationPromise()
	var stack []*Module
	if e, ok := cx.innerModuleEvaluation(m, &stack); !ok {
		var pacer poll.Pacer
		for _, s := range stack {
			cx.PollStep()
			pacer.Steps(cx, modulePollStep)
			s.markEvaluated()
			s.evalError = e
			s.hasError = true
			s.unlinkAsyncDeps(cx)
			s.asyncParents.clear()
		}
		m.ref.realm.context.RejectCapability(m.topLevelCapability, e)
	} else if m.asyncOrder <= 0 {
		m.resolveEvaluation()
	}
	return promise
}

type moduleEvaluationFrame struct {
	m    *Module
	deps []*Module
	i    int
}

// The registration list holds strong parents. Retiring a parent moves it
// to the weak list, leaving a link in its place to preserve rejection order.
type asyncParentList struct {
	order   list.List
	retired list.List
	sweepAt int
}

type retiredParent struct {
	parent   weak.Pointer[Module]
	position *list.Element
}

const minWeakParentSweep = 8

func (l *asyncParentList) push(parent *Module) *list.Element {
	return l.order.PushBack(parent)
}

func (l *asyncParentList) weaken(cx *ExecutionContext, link *list.Element) {
	link.Value = l.retired.PushBack(retiredParent{
		parent:   weak.Make(link.Value.(*Module)),
		position: link,
	})
	if l.retired.Len() >= max(minWeakParentSweep, l.sweepAt) {
		l.sweep(cx)
	}
}

func asyncParent(link *list.Element) *Module {
	if m, ok := link.Value.(*Module); ok {
		return m
	}
	return link.Value.(*list.Element).Value.(retiredParent).parent.Value()
}

func (l *asyncParentList) remove(link *list.Element) *Module {
	parent := asyncParent(link)
	l.order.Remove(link)
	if retired, ok := link.Value.(*list.Element); ok {
		l.retired.Remove(retired)
		if n := l.retired.Len(); n == 0 {
			l.sweepAt = 0
		} else if n <= l.sweepAt/4 {
			l.sweepAt = max(minWeakParentSweep, 2*n)
		}
	}
	return parent
}

func (l *asyncParentList) clear() {
	l.order.Init()
	l.retired.Init()
	l.sweepAt = 0
}

func (l *asyncParentList) sweep(cx *ExecutionContext) {
	var pacer poll.Pacer
	for link := l.retired.Front(); link != nil; {
		pacer.Step(cx)
		next := link.Next()
		r := link.Value.(retiredParent)
		if r.parent.Value() == nil {
			l.order.Remove(r.position)
			l.retired.Remove(link)
		}
		link = next
	}
	// Wait for the number of live retired parents to double.
	l.sweepAt = max(minWeakParentSweep, l.retired.Len()*2)
}

func (l *asyncParentList) popFront() (*Module, bool) {
	link := l.order.Front()
	if link == nil {
		return nil, false
	}
	return l.remove(link), true
}

func (l *asyncParentList) parents(cx *ExecutionContext) iter.Seq[*Module] {
	return func(yield func(*Module) bool) {
		for link := l.order.Front(); link != nil; link = link.Next() {
			cx.PollStep()
			if parent := asyncParent(link); parent != nil && !yield(parent) {
				return
			}
		}
	}
}

func (m *Module) waitForModule(dep *Module) {
	// Distinct imports can resolve to the same cycle root.
	if m.asyncDeps[dep] != nil {
		return
	}
	if m.asyncDeps == nil {
		m.asyncDeps = make(map[*Module]*list.Element)
	}
	m.asyncDeps[dep] = dep.asyncParents.push(m)
}

func (m *Module) unlinkAsyncDeps(cx *ExecutionContext) {
	for dep, link := range m.asyncDeps {
		cx.PollStep()
		if dep.status != moduleEvaluated {
			dep.asyncParents.remove(link)
		}
	}
	m.asyncDeps = nil
}

// retireFailedCycle releases code that can no longer run. A reachable member
// must still observe its own dependencies' outcomes for static import defer.
// The forward module graph keeps those members alive while observable.
func (root *Module) retireFailedCycle(cx *ExecutionContext) {
	for _, m := range root.cycleAsync {
		cx.PollStep()
		// Members already scheduled by GatherAvailableAncestors still
		// execute and can record their own failures.
		if len(m.asyncDeps) == 0 {
			continue
		}
		m.releaseExecution()
		for dep, link := range m.asyncDeps {
			cx.PollStep()
			dep.asyncParents.weaken(cx, link)
		}
	}
}

// innerModuleEvaluation implements InnerModuleEvaluation for the module root.
// ok is false when the evaluation throws, and the result is the exception then.
func (cx *ExecutionContext) innerModuleEvaluation(root *Module, stack *[]*Module) (heap.Value, bool) {
	var frames []moduleEvaluationFrame

	// A deferred namespace read may evaluate a disjoint synchronous graph
	// while this walk is suspended in a module body.
	var dfsIndex int
	cache := make(asyncDepsCache)
	// enter starts the evaluation of the module m. It returns m's [[EvaluationError]] and false
	// when m was evaluated with an error, and reports in its last result whether it pushed a
	// frame for m.
	enter := func(m *Module) (heap.Value, bool, bool) {
		if !m.isCyclic() {
			return heap.Undefined, true, false
		}
		switch m.status {
		case moduleEvaluatingAsync, moduleEvaluated:
			if m.hasError {
				return m.evalError, false, false
			}
			return heap.Undefined, true, false
		case moduleEvaluating:
			return heap.Undefined, true, false
		}
		m.status = moduleEvaluating

		if _, stale := cache[m]; stale {
			cache = make(asyncDepsCache)
		}
		m.dfsIndex = dfsIndex
		m.dfsAncestorIndex = dfsIndex
		dfsIndex++
		m.asyncDeps = nil
		m.evalEnv = cx.contextJobEnvelope(&m.ref.realm.context)
		*stack = append(*stack, m)
		frames = append(frames, moduleEvaluationFrame{
			m:    m,
			deps: m.evaluationList(cx, cache),
		})
		return heap.Undefined, true, true
	}
	// after continues the importer after the evaluation of its requested module dep.
	after := func(f *moduleEvaluationFrame, dep *Module) (heap.Value, bool) {
		if !dep.isCyclic() {
			return heap.Undefined, true
		}
		m := f.m
		if dep.status == moduleEvaluating {
			m.dfsAncestorIndex = min(m.dfsAncestorIndex, dep.dfsAncestorIndex)
		} else if dep.cycleRoot != nil {
			dep = dep.cycleRoot
			if dep.hasError {
				return dep.evalError, false
			}
		}
		if dep.asyncOrder > 0 {
			m.waitForModule(dep)
		}
		return heap.Undefined, true
	}
	if e, ok, _ := enter(root); !ok {
		return e, false
	}
	var pacer poll.Pacer
	for len(frames) > 0 {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		top := &frames[len(frames)-1]
		m := top.m
		if top.i < len(top.deps) {
			dep := top.deps[top.i]
			top.i++
			e, ok, pushed := enter(dep)
			if !ok {
				return e, false
			}
			if pushed {
				continue
			}
			if e, ok := after(top, dep); !ok {
				return e, false
			}
			continue
		}
		frames = frames[:len(frames)-1]
		if len(m.asyncDeps) > 0 || m.node.Code().HasTLA {
			m.asyncOrder = cx.moduleEvaluations.nextAsyncOrder()
			if len(m.asyncDeps) == 0 {
				cx.executeAsyncModule(m)
			}
		} else if e, ok := cx.Completion(func() {
			cx.Call(m.fn, heap.Undefined)
		}); !ok {
			return e, false
		}
		if m.dfsAncestorIndex == m.dfsIndex {
			for {
				cx.PollStep()
				pacer.Steps(cx, modulePollStep)
				s := (*stack)[len(*stack)-1]
				*stack = (*stack)[:len(*stack)-1]
				s.cycleRoot = m
				if s.asyncOrder <= 0 {
					s.markEvaluated()
				} else {
					s.status = moduleEvaluatingAsync
					if s != m {
						m.cycleAsync = append(m.cycleAsync, s)
					}
				}
				if s == m {
					break
				}
			}
		}
		if n := len(frames); n > 0 {
			if e, ok := after(&frames[n-1], m); !ok {
				return e, false
			}
		}
	}
	return heap.Undefined, true
}

// minListedSet is the length from which evaluationList checks for duplicates in a set.
const minListedSet = 16

// evaluationList returns the modules that the evaluation of m evaluates first: those that it
// requests, except that a source-phase import contributes none and a deferred import
// contributes only the asynchronous transitive dependencies of the deferred module.
func (m *Module) evaluationList(cx *ExecutionContext, cache asyncDepsCache) []*Module {
	var list []*Module
	// listed holds the modules of list once it is long.
	var listed map[*Module]bool
	add := func(dep *Module) {
		if listed == nil && len(list) < minListedSet {
			if !slices.Contains(list, dep) {
				list = append(list, dep)
			}
			return
		}
		if listed == nil {
			listed = make(map[*Module]bool, 2*len(list))
			for _, m := range list {
				listed[m] = true
			}
		}
		if !listed[dep] {
			listed[dep] = true
			list = append(list, dep)
		}
	}
	var pacer poll.Pacer
	for i, r := range m.node.Code().Requests {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		dep := m.node.Requested()[i].Module()
		switch r.Phase {
		case bytecode.PhaseDefer:
			for _, d := range dep.asyncTransitiveDependencies(cx, cache) {
				cx.PollStep()
				pacer.Steps(cx, modulePollStep)
				add(d)
			}
		case bytecode.PhaseSource:
		default:
			add(dep)
		}
	}
	return list
}

// isSCCEvaluated implements IsModuleSCCEvaluated.
func (m *Module) isSCCEvaluated() bool {
	if m.cycleRoot != nil {
		m = m.cycleRoot
	}
	return m.status == moduleEvaluated
}

func (m *Module) isAsyncActive() bool {
	return m.node.Code().HasTLA || m.status != moduleLinked
}

// asyncTransitiveDependencies implements GatherAsynchronousTransitiveDependencies as amended by
// https://github.com/tc39/proposal-defer-import-eval/pull/97.
func (m *Module) asyncTransitiveDependencies(cx *ExecutionContext, cache asyncDepsCache) []*Module {
	if !m.isCyclic() {
		return nil
	}
	if m.isSCCEvaluated() {
		// Per proposal-defer-import-eval PR #97, check the module's own [[HasTLA]] and
		// [[EvaluationError]] rather than the SCC's shared error.
		if m.node.Code().HasTLA && m.hasError {
			return []*Module{m}
		}
		return nil
	}
	if m.isAsyncActive() {
		return []*Module{m}
	}
	if cached, ok := cache[m]; ok {
		return cached
	}

	const (
		stateVisiting uint8 = 1
		stateDone     uint8 = 2
	)
	type frame struct {
		m       *Module
		i       int
		noCache bool
		res     []*Module
		resSet  map[*Module]bool
	}
	appendUnique := func(f *frame, dep *Module) {
		if f.resSet == nil && len(f.res) < minListedSet {
			if !slices.Contains(f.res, dep) {
				f.res = append(f.res, dep)
			}
			return
		}
		if f.resSet == nil {
			f.resSet = make(map[*Module]bool, 2*len(f.res))
			for _, d := range f.res {
				f.resSet[d] = true
			}
		}
		if !f.resSet[dep] {
			f.resSet[dep] = true
			f.res = append(f.res, dep)
		}
	}
	var pacer poll.Pacer
	mergeRes := func(dst *frame, src []*Module) {
		if len(src) == 0 {
			return
		}
		if len(dst.res) == 0 {
			// Cap to len so any later append copies instead of mutating a cached slice.
			dst.res = src[:len(src):len(src)]
			return
		}
		for _, d := range src {
			cx.PollStep()
			pacer.Steps(cx, modulePollStep)
			appendUnique(dst, d)
		}
	}

	state := map[*Module]uint8{m: stateVisiting}
	frames := []frame{{
		m:       m,
		noCache: m.status != moduleLinked,
	}}
	for len(frames) > 0 {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		top := &frames[len(frames)-1]
		if top.i < len(top.m.node.Requested()) {
			i := top.i
			top.i++
			if top.m.node.Code().Requests[i].Phase == bytecode.PhaseSource {
				continue
			}
			dep := top.m.node.Requested()[i].Module()
			if !dep.isCyclic() {
				continue
			}
			if dep.isSCCEvaluated() {
				if dep.node.Code().HasTLA && dep.hasError {
					appendUnique(top, dep)
				}
				continue
			}
			if dep.isAsyncActive() {
				if dep.status == moduleEvaluating {
					top.noCache = true
				}
				appendUnique(top, dep)
				continue
			}
			if dep.status == moduleLinked && cache != nil {
				if cached, ok := cache[dep]; ok {
					mergeRes(top, cached)
					continue
				}
			}
			if st := state[dep]; st != 0 {
				// dep is either on the current stack (a cycle) or already finished with
				// noCache set (not in cache). Either way, top's result cannot be cached.
				top.noCache = true
				continue
			}
			state[dep] = stateVisiting
			frames = append(frames, frame{
				m:       dep,
				noCache: dep.status != moduleLinked,
			})
			continue
		}
		finished := *top
		frames = frames[:len(frames)-1]
		state[finished.m] = stateDone
		if !finished.noCache && cache != nil {
			cache[finished.m] = finished.res
		}
		if len(frames) == 0 {
			return finished.res
		}
		parent := &frames[len(frames)-1]
		if finished.noCache {
			parent.noCache = true
		}
		mergeRes(parent, finished.res)
	}
	return nil
}

// readyForSyncExecution implements ReadyForSyncExecution as amended by
// https://github.com/tc39/proposal-defer-import-eval/pull/97.
func (m *Module) readyForSyncExecution(cx *ExecutionContext) bool {
	seen := map[*Module]bool{}
	work := []*modulegraph.Node[*Module]{&m.node}
	var pacer poll.Pacer
	for len(work) > 0 {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		mod := work[len(work)-1].Module()
		work = work[:len(work)-1]
		if seen[mod] || !mod.isCyclic() {
			continue
		}
		seen[mod] = true
		if mod.isSCCEvaluated() {
			continue
		}
		if mod.status != moduleLinked || mod.node.Code().HasTLA {
			return false
		}
		for i, dep := range mod.node.Requested() {
			cx.PollStep()
			pacer.Steps(cx, modulePollStep)
			if mod.node.Code().Requests[i].Phase != bytecode.PhaseSource {
				work = append(work, dep)
			}
		}
	}
	return true
}

// evaluateModuleSync implements EvaluateModuleSync.
func (cx *ExecutionContext) evaluateModuleSync(m *Module) {
	if !m.isCyclic() {
		return
	}
	if !m.isSCCEvaluated() && !m.readyForSyncExecution(cx) {
		cx.ThrowTypeError("the deferred module cannot be evaluated synchronously")
	}
	p := heap.ValueRawObject(cx.evaluateModule(m))
	if d := promiseOf(p); d.state == PromiseRejected {
		if !d.isHandled {
			cx.hostPromiseRejectionTracker(p, true)
			d.isHandled = true
		}
		cx.Throw(d.result)
	}
}

// executeAsyncModule implements ExecuteAsyncModule.
func (cx *ExecutionContext) executeAsyncModule(m *Module) {
	if heap.PollerInterrupted(&cx.space.Poller) {
		cx.Poll()
	}
	mcx := &m.ref.realm.context
	p := mcx.callAsync(m.fn, heap.Undefined, nil)
	mcx.addReaction(heap.ValueRawObject(p), &pendingReaction{
		action: reactionAction{
			kind:   reactionModule,
			target: m,
		},
		env: cx.contextJobEnvelope(mcx),
	})
}

// asyncModuleExecutionFulfilled implements AsyncModuleExecutionFulfilled.
func (cx *ExecutionContext) asyncModuleExecutionFulfilled(m *Module) {
	if m.status == moduleEvaluated {
		return
	}
	m.asyncOrder = asyncOrderDone
	m.markEvaluated()
	m.resolveEvaluation()

	// GatherAvailableAncestors. Keep each ancestor's parents until its
	// execution succeeds so rejection still reaches them if it throws.
	work := []*Module{m}
	var pacer poll.Pacer
	var execList []*Module
	inList := map[*Module]bool{}
	for len(work) > 0 {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		mod := work[len(work)-1]
		work = work[:len(work)-1]
		for p := range mod.asyncParents.parents(cx) {
			pacer.Steps(cx, modulePollStep)
			delete(p.asyncDeps, mod)
			if inList[p] || p.hasError || p.asyncOrder == asyncOrderDone {
				continue
			}

			if len(p.asyncDeps) != 0 {
				continue
			}
			p.asyncDeps = nil
			if p.cycleRoot != nil && p.cycleRoot.hasError {
				p.asyncOrder = asyncOrderDone
				p.markEvaluated()
				work = append(work, p)
				continue
			}
			execList = append(execList, p)
			inList[p] = true
			if !p.node.Code().HasTLA {
				work = append(work, p)
			}
		}
		if mod.status == moduleEvaluated || mod.asyncOrder == asyncOrderDone {
			mod.asyncParents.clear()
		}
	}
	slices.SortFunc(execList, func(a, b *Module) int {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		return cmp.Compare(a.asyncOrder, b.asyncOrder)
	})
	for _, p := range execList {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		switch {
		case p.status == moduleEvaluated:
			// An error of an earlier module in the list rejected it.
		case p.node.Code().HasTLA:
			env := p.evalEnv
			env.enter(func(pcx *ExecutionContext) {
				pcx.executeAsyncModule(p)
			})
		default:
			var e heap.Value
			var ok bool
			env := p.evalEnv
			env.enter(func(pcx *ExecutionContext) {
				e, ok = pcx.Completion(func() {
					pcx.Call(p.fn, heap.Undefined)
				})
			})
			if !ok {
				cx.asyncModuleExecutionRejected(p, e)
				continue
			}
			p.asyncOrder = asyncOrderDone
			p.markEvaluated()

			p.resolveEvaluation()
			p.asyncParents.clear()
		}
	}
}

// asyncModuleExecutionRejected implements AsyncModuleExecutionRejected.
func (cx *ExecutionContext) asyncModuleExecutionRejected(m *Module, e heap.Value) {
	var frames []*Module
	reject := func(m *Module) {
		if m.status == moduleEvaluated {
			return
		}
		m.unlinkAsyncDeps(cx)
		m.evalError = e
		m.hasError = true
		if m == m.cycleRoot {
			m.retireFailedCycle(cx)
		}
		m.markEvaluated()
		m.asyncOrder = asyncOrderDone
		// The promise of a module is rejected before those of the modules that wait for it.

		if c := m.topLevelCapability; c != nil {
			m.ref.realm.context.RejectCapability(c, e)
		}
		frames = append(frames, m)
	}
	reject(m)
	var pacer poll.Pacer
	for len(frames) > 0 {
		cx.PollStep()
		pacer.Steps(cx, modulePollStep)
		top := frames[len(frames)-1]
		if parent, ok := top.asyncParents.popFront(); ok {
			if parent != nil {
				reject(parent)
			}
			continue
		}
		frames = frames[:len(frames)-1]
	}
}

// evaluateAll evaluates the modules and returns a promise that is fulfilled when all of them
// are, as PerformPromiseAll does for their promises.
func (cx *ExecutionContext) evaluateAll(modules []*Module) heap.Value {
	c := cx.newIntrinsicCapability()
	if len(modules) == 0 {
		cx.ResolveCapability(c, heap.Undefined)
		return heap.RawObjectValue(c.promise)
	}
	// Evaluation can enqueue jobs that must precede even the first reaction.
	promises := make([]*heap.Object, len(modules))
	for i, m := range modules {
		cx.PollAt(int64(i))
		promises[i] = heap.ValueRawObject(cx.evaluateModule(m))
	}
	cx.waitForAll(c, promises)
	return heap.RawObjectValue(c.promise)
}
