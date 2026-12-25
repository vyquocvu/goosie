package js

import "github.com/vyquocvu/goosie/internal/dom"

type slotChangeSnapshot struct {
	assigned []*dom.Node
	children []*dom.Node
}

func (r *Runtime) registerSlotRoot(sr *dom.ShadowRoot) {
	if r == nil || sr == nil {
		return
	}
	if r.slotRootSet == nil {
		r.slotRootSet = make(map[*dom.ShadowRoot]bool)
	}
	if r.slotRootSet[sr] {
		return
	}
	r.slotRootSet[sr] = true
	r.slotRoots = append(r.slotRoots, sr)
}

func (r *Runtime) discoverSlotRoots(root *dom.Node) {
	if r == nil || root == nil {
		return
	}
	seen := make(map[*dom.Node]bool)
	var visit func(*dom.Node)
	visit = func(n *dom.Node) {
		for ; n != nil; n = n.NextSibling {
			if seen[n] {
				break
			}
			seen[n] = true
			if n.ShadowRoot != nil {
				r.registerSlotRoot(n.ShadowRoot)
				visit(n.ShadowRoot.FirstChild)
			}
			visit(n.FirstChild)
		}
	}
	visit(root)
}

func (r *Runtime) initializeSlotTracking() {
	if r == nil || r.domDoc == nil {
		return
	}
	r.discoverSlotRoots(&r.domDoc.Node)
	if r.slotSnapshots == nil {
		r.slotSnapshots = make(map[*dom.Node]*slotChangeSnapshot)
	}
	for _, slot := range r.collectSlotOrder() {
		if _, exists := r.slotSnapshots[slot]; exists {
			continue
		}
		r.slotSnapshots[slot] = &slotChangeSnapshot{
			assigned: cloneNodeSlice(slot.AssignedNodes()),
			children: cloneNodeSlice(slot.ChildNodes()),
		}
		r.slotOrder = append(r.slotOrder, slot)
	}
	r.slotScannedRoots = len(r.slotRoots)
	r.slotLastFullScanMutations = r.mutations
}

func (r *Runtime) collectSlotOrder() []*dom.Node {
	seen := make(map[*dom.Node]bool)
	var ordered []*dom.Node
	var visit func(*dom.Node)
	visit = func(n *dom.Node) {
		for ; n != nil; n = n.NextSibling {
			if seen[n] {
				break
			}
			seen[n] = true
			if n.Element() && n.Data == "slot" {
				ordered = append(ordered, n)
			}
			if n.ShadowRoot != nil {
				r.registerSlotRoot(n.ShadowRoot)
				visit(n.ShadowRoot.FirstChild)
			}
			visit(n.FirstChild)
		}
	}
	for i := 0; i < len(r.slotRoots); i++ {
		if sr := r.slotRoots[i]; sr != nil {
			visit(sr.FirstChild)
		}
	}
	for _, slot := range r.slotOrder {
		if !seen[slot] {
			seen[slot] = true
			ordered = append(ordered, slot)
		}
	}
	return ordered
}

func cloneNodeSlice(nodes []*dom.Node) []*dom.Node {
	if len(nodes) == 0 {
		return nil
	}
	cloned := make([]*dom.Node, len(nodes))
	copy(cloned, nodes)
	return cloned
}

func sameNodeSlice(a, b []*dom.Node) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (r *Runtime) reconcileSlotChanges() {
	if r == nil || (len(r.slotRoots) == 0 && len(r.slotOrder) == 0) {
		return
	}
	if r.slotSnapshots == nil {
		r.slotSnapshots = make(map[*dom.Node]*slotChangeSnapshot)
	}
	if r.slotFullRescanPending {
		r.slotFullRescanPending = false
		r.slotLastFullScanMutations = r.mutations
		for _, slot := range r.collectSlotOrder() {
			r.reconcileSlot(slot)
		}
		r.slotScannedRoots = len(r.slotRoots)
		r.slotDirtyRoots = nil
		return
	}
	for _, slot := range r.collectNewSlotRoots() {
		r.reconcileSlot(slot)
	}
}

func (r *Runtime) markSlotRootDirty(sr *dom.ShadowRoot) {
	if r == nil || sr == nil {
		return
	}
	if r.slotDirtyRoots == nil {
		r.slotDirtyRoots = make(map[*dom.ShadowRoot]bool)
	}
	r.slotDirtyRoots[sr] = true
}

func (r *Runtime) collectNewSlotRoots() []*dom.Node {
	ordered := append([]*dom.Node(nil), r.slotOrder...)
	known := make(map[*dom.Node]bool, len(ordered))
	for _, slot := range ordered {
		known[slot] = true
	}
	visited := make(map[*dom.Node]bool)
	chainSeen := make(map[*dom.Node]int)
	var chainSeq int
	var visit func(*dom.Node)
	visit = func(n *dom.Node) {
		chainSeq++
		chainID := chainSeq
		for ; n != nil; n = n.NextSibling {
			if chainSeen[n] == chainID {
				break
			}
			chainSeen[n] = chainID
			if visited[n] {
				continue
			}
			visited[n] = true
			if n.Element() && n.Data == "slot" && !known[n] {
				known[n] = true
				ordered = append(ordered, n)
			}
			if n.ShadowRoot != nil {
				r.registerSlotRoot(n.ShadowRoot)
				visit(n.ShadowRoot.FirstChild)
			}
			visit(n.FirstChild)
		}
	}
	for i := r.slotScannedRoots; i < len(r.slotRoots); i++ {
		if sr := r.slotRoots[i]; sr != nil {
			visit(sr.FirstChild)
		}
	}
	r.slotScannedRoots = len(r.slotRoots)
	if len(r.slotDirtyRoots) > 0 {
		dirty := r.slotDirtyRoots
		r.slotDirtyRoots = nil
		for sr := range dirty {
			visit(sr.FirstChild)
		}
		r.slotScannedRoots = len(r.slotRoots)
	}
	return ordered
}

func (r *Runtime) reconcileSlot(slot *dom.Node) {
	if slot == nil {
		return
	}
	assigned := slot.AssignedNodes()
	children := slot.ChildNodes()
	host, shadow := slot.ShadowHost()
	inShadow := host != nil && shadow != nil
	snapshot, exists := r.slotSnapshots[slot]
	if !exists {
		r.slotSnapshots[slot] = &slotChangeSnapshot{
			assigned: cloneNodeSlice(assigned),
			children: cloneNodeSlice(children),
		}
		r.slotOrder = append(r.slotOrder, slot)
		if len(assigned) > 0 {
			r.signalSlotChange(slot)
		}
		return
	}
	oldAssigned := snapshot.assigned
	oldChildren := snapshot.children
	assignedChanged := !sameNodeSlice(oldAssigned, assigned)
	childrenChanged := !sameNodeSlice(oldChildren, children)
	snapshot.assigned = cloneNodeSlice(assigned)
	snapshot.children = cloneNodeSlice(children)
	if assignedChanged {
		r.signalSlotChange(slot)
	} else if childrenChanged && inShadow && len(oldAssigned) == 0 {
		r.signalSlotChange(slot)
	}
}

func (r *Runtime) signalSlotChange(slot *dom.Node) {
	if r == nil || slot == nil {
		return
	}
	if r.slotSignalSet == nil {
		r.slotSignalSet = make(map[*dom.Node]bool)
	}
	if r.slotSignalSet[slot] {
		return
	}
	r.slotSignalSet[slot] = true
	r.slotSignals = append(r.slotSignals, slot)
	r.scheduleSlotSignalNotification()
}

func (r *Runtime) scheduleSlotSignalNotification() {
	if r == nil {
		return
	}
	state := mutationStateOf(r)
	if state == nil {
		if r.slotSignalQueued {
			return
		}
		r.slotSignalQueued = true
		r.queueMicrotask(func() error {
			r.slotSignalQueued = false
			signals := r.takeSlotSignals()
			r.dispatchSlotSignals(signals)
			return nil
		})
		return
	}
	state.mu.Lock()
	shouldSchedule := !state.notifyQueued
	if shouldSchedule {
		state.notifyQueued = true
	}
	state.mu.Unlock()
	if shouldSchedule {
		r.queueMicrotask(func() error {
			return r.runMutationObserverMicrotask()
		})
	}
}

func (r *Runtime) runMutationObserverMicrotask() error {
	state := mutationStateOf(r)
	if state != nil {
		state.mu.Lock()
		state.notifyQueued = false
		state.mu.Unlock()
	}
	signals := r.takeSlotSignals()
	r.DrainMutationObservers()
	r.dispatchSlotSignals(signals)
	return nil
}

func (r *Runtime) takeSlotSignals() []*dom.Node {
	signals := r.slotSignals
	r.slotSignals = nil
	r.slotSignalSet = make(map[*dom.Node]bool)
	return signals
}

func (r *Runtime) dispatchSlotSignals(signals []*dom.Node) {
	for _, target := range signals {
		if target == nil {
			continue
		}
		r.dispatchSlotChangeEvent(target)
	}
}

func slotChangeEventPath(target *dom.Node) []*dom.Node {
	var path []*dom.Node
	seen := make(map[*dom.Node]bool)
	for current := target; current != nil && !seen[current]; {
		seen[current] = true
		path = append(path, current)
		next := current.AssignedSlot()
		if next == nil || seen[next] {
			next = current.Parent
		}
		current = next
	}
	return path
}

func (r *Runtime) dispatchSlotChangeEvent(target *dom.Node) {
	if r == nil || target == nil {
		return
	}
	event := dom.NewTrustedEvent("slotchange", true, false)
	r.dispatchWithEventPath(target, event, slotChangeEventPath(target))
}
