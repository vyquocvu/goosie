// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

package engine

// ExecutionContext binds engine operations to one realm of an agent.
type ExecutionContext struct {
	*agent
	realm *realm

	// realmPart is the storage state of realm.
	*realmPart

	// space is the space of agent.
	*space
}

// Host provides agent-wide operations and the active context for host calls.
// A Host must not be copied.
type Host struct {
	agent
}

// ActiveContext returns the execution context for a host entry.
func (h *Host) ActiveContext() *ExecutionContext {
	return h.active
}

// activate installs cx and returns the context it replaced.
func (cx *ExecutionContext) activate() *ExecutionContext {
	previous := cx.active
	if previous != cx {
		cx.active = cx
	}
	return previous
}

// install makes cx the active context.
func (ag *agent) install(cx *ExecutionContext) {
	ag.active = cx
}

// Run calls f with cx active for host reentry.
func (cx *ExecutionContext) Run(f func()) {
	if previous := cx.activate(); previous != cx {
		defer previous.activate()
	}
	f()
}

// RealmRef identifies a realm that may not be the currently active execution context.
// Built-ins and cross-realm operations must switch into it via [RealmRef.Enter], which
// activates the realm and passes its active [ExecutionContext] to the callback.
type RealmRef struct {
	cx *ExecutionContext
}

// RealmRef returns a [RealmRef] referring to cx's realm.
func (cx *ExecutionContext) RealmRef() RealmRef {
	return RealmRef{cx: cx}
}

// Is reports whether r refers to the same realm as cx.
func (r RealmRef) Is(cx *ExecutionContext) bool {
	return r.cx == cx
}

// Enter activates r's realm and calls f with its active [ExecutionContext].
func (r RealmRef) Enter(f func(cx *ExecutionContext)) {
	r.cx.Run(func() {
		f(r.cx)
	})
}

// JSONDepth returns the agent's active JSON recursion depth.
func (cx *ExecutionContext) JSONDepth() int {
	return cx.jsonDepth
}

// SetJSONDepth sets the agent's active JSON recursion depth.
func (cx *ExecutionContext) SetJSONDepth(depth int) {
	cx.jsonDepth = depth
}

// EnterJSON increments the agent's JSON recursion depth when below limit and reports whether it succeeded.
func (cx *ExecutionContext) EnterJSON(limit int) bool {
	if cx.jsonDepth >= limit {
		return false
	}
	cx.jsonDepth++
	return true
}

// LeaveJSON decrements the agent's JSON recursion depth.
func (cx *ExecutionContext) LeaveJSON() {
	cx.jsonDepth--
}
