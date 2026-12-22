// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

import (
	"maps"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"weak"

	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/runtime/internal/heap"
)

// This file holds the weak collections, WeakRef and FinalizationRegistry.

// NewWeakMapObject returns a WeakMap object without entries with the prototype proto.
func (cx *ExecutionContext) NewWeakMapObject(proto *heap.Object) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassWeakMap, heap.NewWeakTable())
}

// NewWeakSetObject returns a WeakSet object without entries with the prototype proto.
func (cx *ExecutionContext) NewWeakSetObject(proto *heap.Object) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassWeakSet, heap.NewWeakTable())
}

// NewWeakRefObject returns a WeakRef object with the prototype proto whose target is v,
// for which CanBeHeldWeakly must hold.
func (cx *ExecutionContext) NewWeakRefObject(proto *heap.Object, v heap.Value) *heap.Object {
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassWeakRef, weak.Make(heap.ValueRawObject(v)))
}

// FinalizationRegistry is the state of a FinalizationRegistry object.
type FinalizationRegistry struct {
	self weak.Pointer[FinalizationRegistry]

	// callback is the [[CleanupCallback]].
	callback *heap.Object

	// env is the job envelope captured when the registry was created, used to resolve
	// the cleanup job's realm and as its fallback context.
	env jobEnvelope

	queue *finalizationQueue

	// cells are the registrations by their identifiers.
	cells map[uint64]*finalizationCell

	// cleanups are the cleanups of the targets of cells. They are stopped when the registry is
	// collected, as nothing can run its callback any more.
	cleanups *cellCleanups

	// tokens maps an unregister token to the identifiers of its cells.
	tokens map[weak.Pointer[heap.Object]][]uint64

	peakCells  int
	peakTokens int
	lastID     uint64
}

const (
	// minShrinkMapPeak is the peak entry count below which FinalizationRegistry maps are not reallocated to shrink.
	minShrinkMapPeak = 64

	// maxIdleDeadCells is the slice capacity up to which finalizationQueue keeps its dead-cell backing array.
	maxIdleDeadCells = 1024
)

// finalizationCell is a record of the [[Cells]] of a FinalizationRegistry.
type finalizationCell struct {
	held     heap.Value
	token    weak.Pointer[heap.Object]
	hasToken bool

	// tokenIndex is the index of the cell in the identifiers of the cells of its token.
	tokenIndex int
}

// cellCleanups holds the cleanups of the targets and unregister tokens of a FinalizationRegistry.
// It refers to no registry, so that it can outlive its registry.
type cellCleanups struct {
	regCleanup runtime.Cleanup
	m          map[uint64]runtime.Cleanup
	tokens     map[weak.Pointer[heap.Object]]runtime.Cleanup
}

// stopAll stops the cleanups of a registry that was collected or discarded.
func (c *cellCleanups) stopAll() {
	for _, cleanup := range c.m {
		cleanup.Stop()
	}
	c.m = nil
	for _, cleanup := range c.tokens {
		cleanup.Stop()
	}
	c.tokens = nil
}

// finalizationQueue holds the cells whose target was collected and tokens that were collected.
// The cleanup goroutine of the Go runtime adds to it, and the agent takes from it.
type finalizationQueue struct {
	pending       atomic.Bool
	tokensPending atomic.Bool
	mailbox       weak.Pointer[mailbox]

	mu             sync.Mutex
	discarded      bool
	registries     map[*cellCleanups]struct{}
	registriesPeak int
	dead           []deadCell
	head           int
	oversizedDead  bool
	deadTokens     []deadToken
}

// deadCell identifies a cell without keeping its registry alive.
type deadCell struct {
	registry weak.Pointer[FinalizationRegistry]
	id       uint64
}

// deadToken identifies a collected unregister token without keeping its registry or token alive.
type deadToken struct {
	registry weak.Pointer[FinalizationRegistry]
	token    weak.Pointer[heap.Object]
}

func (q *finalizationQueue) register(c *cellCleanups, regCleanup runtime.Cleanup) {
	q.mu.Lock()
	defer q.mu.Unlock()
	c.regCleanup = regCleanup
	if q.registries == nil {
		q.registries = map[*cellCleanups]struct{}{}
	}
	q.registries[c] = struct{}{}
	if len(q.registries) > q.registriesPeak {
		q.registriesPeak = len(q.registries)
	}
}

func (q *finalizationQueue) collectRegistry(c *cellCleanups) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.registries[c]; !ok {
		return
	}
	delete(q.registries, c)
	c.stopAll()
	if q.registriesPeak >= 64 && len(q.registries)*4 <= q.registriesPeak {
		if len(q.registries) == 0 {
			q.registries = nil
		} else {
			m := make(map[*cellCleanups]struct{}, len(q.registries))
			maps.Copy(m, q.registries)
			q.registries = m
		}
		q.registriesPeak = len(q.registries)
	}
}

func (q *finalizationQueue) discard() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.discarded = true
	for c := range q.registries {
		c.regCleanup.Stop()
		c.stopAll()
	}
	q.registries = nil
	q.registriesPeak = 0
	q.dead = nil
	q.head = 0
	q.deadTokens = nil
	q.pending.Store(false)
	q.tokensPending.Store(false)
}

func (q *finalizationQueue) push(d deadCell) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.discarded {
		return
	}
	q.dead = append(q.dead, d)
	q.pending.Store(true)
	if mb := q.mailbox.Value(); mb != nil {
		mb.poke()
	}
}

func (q *finalizationQueue) pushToken(d deadToken) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.discarded {
		return
	}
	q.deadTokens = append(q.deadTokens, d)
	q.tokensPending.Store(true)
	if mb := q.mailbox.Value(); mb != nil {
		mb.poke()
	}
}

func (q *finalizationQueue) takeDeadTokens() []deadToken {
	q.mu.Lock()
	defer q.mu.Unlock()
	tokens := q.deadTokens
	q.deadTokens = nil
	q.tokensPending.Store(false)
	return tokens
}

func (q *finalizationQueue) drainDeadTokens(poller poll.Poller) {
	if !q.tokensPending.Load() {
		return
	}
	var pacer poll.Pacer
	for _, dt := range q.takeDeadTokens() {
		pacer.Step(poller)
		if dt.token.Value() != nil {
			continue
		}
		r := dt.registry.Value()
		if r == nil {
			continue
		}
		r.removeDeadToken(poller, dt.token)
	}
}

func (q *finalizationQueue) pop() (deadCell, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.head == len(q.dead) {
		q.pending.Store(false)
		return deadCell{}, false
	}
	d := q.dead[q.head]
	q.dead[q.head] = deadCell{}
	q.head++
	if q.head == len(q.dead) {
		if q.oversizedDead || cap(q.dead) > maxIdleDeadCells {
			q.dead = nil
			q.oversizedDead = false
		} else {
			q.dead = q.dead[:0]
		}
		q.head = 0
	} else if q.head >= maxIdleDeadCells && q.head*2 >= len(q.dead) {
		// The backing array exceeds the idle limit even if only a small
		// suffix remains visible. Release it when the queue drains.
		q.oversizedDead = true
		q.dead = q.dead[q.head:]
		q.head = 0
	}
	return d, true
}

// NewFinalizationRegistryObject returns a FinalizationRegistry object with the prototype proto
// and the cleanup callback callback.
func (cx *ExecutionContext) NewFinalizationRegistryObject(proto *heap.Object, callback *heap.Object) *heap.Object {
	if cx.finalization == nil {
		cx.finalization = &finalizationQueue{
			mailbox:    weak.Make(&cx.mailbox),
			registries: map[*cellCleanups]struct{}{},
		}
	}
	cleanups := &cellCleanups{}
	r := &FinalizationRegistry{
		callback: callback,
		env:      cx.currentJobEnvelope(),
		queue:    cx.finalization,
		cleanups: cleanups,
	}
	r.self = weak.Make(r)
	q := cx.finalization
	q.register(cleanups, runtime.AddCleanup(r, func(c *cellCleanups) {
		q.collectRegistry(c)
	}, cleanups))
	return heap.NewObjectWithState(heap.RealmShapeFor(cx.realmPart, proto), heap.ClassFinalizationRegistry, r)
}

// FinalizationRegistryData returns the state of the FinalizationRegistry object v,
// or nil when v is not a FinalizationRegistry object.
func FinalizationRegistryData(v heap.Value) *FinalizationRegistry {
	if v.IsObject() && heap.ObjectClass(heap.ValueRawObject(v)) == heap.ClassFinalizationRegistry {
		return heap.ObjectExtState(heap.ValueRawObject(v)).(*FinalizationRegistry)
	}
	return nil
}

// Register adds a cell with the target target, the held value held and the unregister
// token token. target, and token unless it is undefined, must be values for which
// CanBeHeldWeakly holds.
func (r *FinalizationRegistry) Register(poller poll.Poller, target, held, token heap.Value) {
	r.queue.drainDeadTokens(poller)
	r.lastID++
	id := r.lastID
	c := &finalizationCell{held: held}
	q := r.queue
	if !token.IsUndefined() {
		w := weak.Make(heap.ValueRawObject(token))
		c.token = w
		c.hasToken = true
		if r.tokens == nil {
			r.tokens = map[weak.Pointer[heap.Object]][]uint64{}
			r.cleanups.tokens = map[weak.Pointer[heap.Object]]runtime.Cleanup{}
		}
		ids, exists := r.tokens[w]
		c.tokenIndex = len(ids)
		r.tokens[w] = append(ids, id)
		if !exists {
			r.cleanups.tokens[w] = runtime.AddCleanup(heap.ValueRawObject(token), func(d deadToken) {
				q.pushToken(d)
			}, deadToken{
				registry: r.self,
				token:    w,
			})
			if len(r.tokens) > r.peakTokens {
				r.peakTokens = len(r.tokens)
			}
		}
	}
	if r.cells == nil {
		r.cells = map[uint64]*finalizationCell{}
		r.cleanups.m = map[uint64]runtime.Cleanup{}
	}
	r.cleanups.m[id] = runtime.AddCleanup(heap.ValueRawObject(target), func(d deadCell) {
		q.push(d)
	}, deadCell{
		registry: r.self,
		id:       id,
	})
	r.cells[id] = c
	if len(r.cells) > r.peakCells {
		r.peakCells = len(r.cells)
	}
}

// Unregister removes the cells whose unregister token is token and reports whether there was any.
// token must be a value for which CanBeHeldWeakly holds. poller, which may be nil, is called now
// and then over many cells and may stop the removal by panicking, leaving the cells that were
// not removed yet.
func (r *FinalizationRegistry) Unregister(poller poll.Poller, token heap.Value) bool {
	r.queue.drainDeadTokens(poller)
	w := weak.Make(heap.ValueRawObject(token))
	ids, ok := r.tokens[w]
	if !ok {
		return false
	}
	for i, id := range slices.Backward(ids) {
		if poller != nil && i > 0 && i%(1<<12) == 0 {
			poller.Poll()
		}
		r.cleanups.m[id].Stop()
		delete(r.cleanups.m, id)
		delete(r.cells, id)
		r.tokens[w] = ids[:i]
	}
	delete(r.tokens, w)
	if tc, ok := r.cleanups.tokens[w]; ok {
		tc.Stop()
		delete(r.cleanups.tokens, w)
	}
	r.shrinkCells(poller)
	r.shrinkTokens(poller)
	return true
}

// removeDeadToken detaches a collected unregister token from its live cells and drops its entry.
func (r *FinalizationRegistry) removeDeadToken(poller poll.Poller, w weak.Pointer[heap.Object]) {
	ids, ok := r.tokens[w]
	if !ok {
		return
	}
	var pacer poll.Pacer
	for i, id := range slices.Backward(ids) {
		pacer.Step(poller)
		if c, ok := r.cells[id]; ok {
			c.hasToken = false
			c.token = weak.Pointer[heap.Object]{}
			c.tokenIndex = 0
		}
		r.tokens[w] = ids[:i]
	}
	delete(r.tokens, w)
	delete(r.cleanups.tokens, w)
	r.shrinkTokens(poller)
}

// remove removes the cell id, whose target was collected.
func (r *FinalizationRegistry) remove(poller poll.Poller, id uint64, c *finalizationCell) {
	delete(r.cells, id)
	delete(r.cleanups.m, id)
	if c.hasToken {
		// The last cell of the token takes the place of the removed one.
		ids := r.tokens[c.token]
		last := len(ids) - 1
		if moved := ids[last]; moved != id {
			ids[c.tokenIndex] = moved
			r.cells[moved].tokenIndex = c.tokenIndex
		}
		ids[last] = 0
		if last == 0 {
			delete(r.tokens, c.token)
			if tc, ok := r.cleanups.tokens[c.token]; ok {
				tc.Stop()
				delete(r.cleanups.tokens, c.token)
			}
			r.shrinkTokens(poller)
		} else {
			r.tokens[c.token] = poll.ShrinkSlice(poller, ids[:last], minShrinkMapPeak)
		}
	}
	r.shrinkCells(poller)
}

func (r *FinalizationRegistry) shrinkCells(p poll.Poller) {
	n := len(r.cells)
	if !poll.ShouldShrinkMap(n, r.peakCells, minShrinkMapPeak) {
		return
	}
	r.cells = poll.ShrinkMap(p, r.cells, r.peakCells, minShrinkMapPeak)
	r.cleanups.m = poll.ShrinkMap(p, r.cleanups.m, r.peakCells, minShrinkMapPeak)
	r.peakCells = n
}

func (r *FinalizationRegistry) shrinkTokens(p poll.Poller) {
	n := len(r.tokens)
	if !poll.ShouldShrinkMap(n, r.peakTokens, minShrinkMapPeak) {
		return
	}
	r.tokens = poll.ShrinkMap(p, r.tokens, r.peakTokens, minShrinkMapPeak)
	r.cleanups.tokens = poll.ShrinkMap(p, r.cleanups.tokens, r.peakTokens, minShrinkMapPeak)
	r.peakTokens = n
}

// finalizationPending reports whether a target or unregister token of a FinalizationRegistry may
// have been collected without being processed yet.
func (ag *agent) finalizationPending() bool {
	q := ag.finalization
	return q != nil && (q.pending.Load() || q.tokensPending.Load())
}

// runFinalizationCleanups calls the cleanup callbacks for the targets that were collected,
// and reports whether any callback ran.
func (cx *ExecutionContext) runFinalizationCleanups() bool {
	if !cx.finalizationPending() {
		return false
	}
	q := cx.finalization
	q.drainDeadTokens(cx)
	ran := false
	for {
		if heap.PollerInterrupted(&cx.space.Poller) {
			cx.Poll()
		}
		d, ok := q.pop()
		if !ok {
			return ran
		}
		r := d.registry.Value()
		if r == nil {
			continue
		}
		c, ok := r.cells[d.id]
		if !ok {
			continue
		}
		r.remove(cx, d.id, c)
		cleanupEnv := r.env.forCallback(r.callback)
		if !cleanupEnv.runIfAttached(func(jobCx *ExecutionContext) {
			if !jobCx.protect(func() {
				jobCx.Call(r.callback, heap.Undefined, c.held)
			}) {
				thrown := jobCx.takeThrown()
				jobCx.reportUncaughtException(thrown, jobCx.thrownAt)
			}
		}) {
			continue
		}
		ran = true
		cx.ResumeInterruption()
		heap.SpaceClearKeptObjects(cx.space)
		cx.clearStale()
		if !cx.jobs.isEmpty() || !cx.mailbox.isEmpty() {
			return true
		}
	}
}
