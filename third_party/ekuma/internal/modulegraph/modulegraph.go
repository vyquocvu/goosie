// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

// Package modulegraph resolves the exports of modules.
package modulegraph

import (
	"slices"

	"github.com/hajimehoshi/ekuma/internal/bytecode"
	"github.com/hajimehoshi/ekuma/internal/poll"
	"github.com/hajimehoshi/ekuma/internal/wtf8"
)

// Node is the node of a module in the graph of modules and the modules that they request. M is the
// type that represents modules outside of the graph.
type Node[M comparable] struct {
	// module is the module of the node, which no other node has.
	module M

	// code describes a source text module, and is nil for a synthetic module.
	code *bytecode.Module

	// syntheticExportNames holds the export names of a synthetic module in byte order.
	// Each name's index is its binding index.
	syntheticExportNames []string

	// requested holds the node of the module of each of code.Requests once that is loaded.
	requested []*Node[M]

	// exportIndex maps the name of each local export to its index in code.LocalExports, and
	// that of each indirect export i to -1-i, once a lookup in a long list has built it.
	exportIndex map[string]int
}

// NewSourceNode returns a source text module node for module and code.
func NewSourceNode[M comparable](module M, code *bytecode.Module) Node[M] {
	return Node[M]{
		module:    module,
		code:      code,
		requested: make([]*Node[M], len(code.Requests)),
	}
}

// NewSyntheticNode returns a synthetic module node for module with the sorted exportNames.
func NewSyntheticNode[M comparable](module M, exportNames []string) Node[M] {
	return Node[M]{
		module:               module,
		syntheticExportNames: exportNames,
	}
}

func (n *Node[M]) Module() M              { return n.module }
func (n *Node[M]) Code() *bytecode.Module { return n.code }
func (n *Node[M]) Requested() []*Node[M]  { return n.requested }

// isSourceText reports whether n is the node of a source text module.
func (n *Node[M]) isSourceText() bool {
	return n.code != nil
}

// pollStep advances a [poll.Pacer] so graph traversal loops poll every 1024 steps.
const pollStep = poll.Interval / (1 << 10)

// minExportIndex is the number of exports from which ownExport looks them up in a map.
const minExportIndex = 16

// hasOwnExport reports whether the source text module of n has a local or indirect export name.
func (n *Node[M]) hasOwnExport(poller poll.Poller, pacer *poll.Pacer, name string) bool {
	local, indirect := n.ownExport(poller, pacer, name)
	return local >= 0 || indirect >= 0
}

// ownExport returns the index of the local export name of n in n.code.LocalExports and -1, or
// -1 and the index of the indirect export name in n.code.IndirectExports, or -1 and -1.
func (n *Node[M]) ownExport(poller poll.Poller, pacer *poll.Pacer, name string) (local, indirect int) {
	code := n.code
	if len(code.LocalExports)+len(code.IndirectExports) < minExportIndex {
		if i := slices.IndexFunc(code.LocalExports, func(e bytecode.LocalExport) bool {
			return e.Name == name
		}); i >= 0 {
			return i, -1
		}
		return -1, slices.IndexFunc(code.IndirectExports, func(e bytecode.IndirectExport) bool {
			return e.Name == name
		})
	}
	if n.exportIndex == nil {
		n.exportIndex = make(map[string]int, len(code.LocalExports)+len(code.IndirectExports))
		// An export name is unique in a module.
		for i, e := range code.LocalExports {
			pacer.Steps(poller, pollStep)
			n.exportIndex[e.Name] = i
		}
		for i, e := range code.IndirectExports {
			pacer.Steps(poller, pollStep)
			n.exportIndex[e.Name] = -1 - i
		}
	}
	i, ok := n.exportIndex[name]
	switch {
	case !ok:
		return -1, -1
	case i >= 0:
		return i, -1
	default:
		return -1, -1 - i
	}
}

// resolutionKind is the kind of a [Resolution].
type resolutionKind uint8

const (
	// nullResolution says that the name resolves to no binding, or only circularly.
	nullResolution resolutionKind = iota

	// Ambiguous says that star exports resolve the name to different bindings.
	Ambiguous

	// Found says that the name resolves to a binding.
	Found
)

// The special values of [Resolution.Binding] for the bindings that are not of the environment.
const (
	// BindingNamespace is the [[BindingName]] namespace.
	BindingNamespace = -1

	// BindingSource is the [[BindingName]] source.
	BindingSource = -2

	// BindingDeferredNamespace is the [[BindingName]] deferred-namespace.
	BindingDeferredNamespace = -3
)

// Resolution is the result of ResolveExport. Module and Binding are set when Kind is [Found].
type Resolution[M comparable] struct {
	Kind   resolutionKind
	Module M

	// Binding is the index into [bytecode.Module.Bindings] or [Node.syntheticExportNames], or
	// [BindingNamespace], [BindingSource], or [BindingDeferredNamespace].
	Binding int
}

// ResolveExport implements ResolveExport for the export name of the module of n.
func (n *Node[M]) ResolveExport(poller poll.Poller, name string) Resolution[M] {
	var pacer poll.Pacer
	return n.resolveExport(poller, &pacer, name)
}

func (n *Node[M]) resolveExport(poller poll.Poller, pacer *poll.Pacer, name string) Resolution[M] {
	pacer.Steps(poller, pollStep)
	if !n.isSourceText() {
		if binding, ok := slices.BinarySearch(n.syntheticExportNames, name); ok {
			return Resolution[M]{
				Kind:    Found,
				Module:  n.module,
				Binding: binding,
			}
		}
		return Resolution[M]{}
	}
	local, indirect := n.ownExport(poller, pacer, name)
	if local >= 0 {
		return Resolution[M]{
			Kind:    Found,
			Module:  n.module,
			Binding: int(n.code.LocalExports[local].Binding),
		}
	}
	if indirect < 0 && len(n.code.StarExports) == 0 {
		return Resolution[M]{}
	}
	type pair struct {
		node *Node[M]
		name string
	}
	resolveSet := map[pair]bool{}
	type frame struct {
		node *Node[M]
		name string

		// star is the index of the star export being resolved, or -1 before the star exports.
		star int

		// found is the starResolution.
		found Resolution[M]
	}
	frames := []frame{{
		node: n,
		name: name,
		star: -1,
	}}
	// ret is the result of the frame that returned last.
	var ret Resolution[M]
	for len(frames) > 0 {
		pacer.Steps(poller, pollStep)
		fr := &frames[len(frames)-1]
		node := fr.node
		if fr.star < 0 {
			if !node.isSourceText() {
				ret = Resolution[M]{}
				if binding, ok := slices.BinarySearch(node.syntheticExportNames, fr.name); ok {
					ret = Resolution[M]{
						Kind:    Found,
						Module:  node.module,
						Binding: binding,
					}
				}
				frames = frames[:len(frames)-1]
				continue
			}
			p := pair{
				node: node,
				name: fr.name,
			}
			if resolveSet[p] {
				// A circular import request.
				ret = Resolution[M]{}
				frames = frames[:len(frames)-1]
				continue
			}
			resolveSet[p] = true
			local, indirect := node.ownExport(poller, pacer, fr.name)
			if local >= 0 {
				ret = Resolution[M]{
					Kind:    Found,
					Module:  node.module,
					Binding: int(node.code.LocalExports[local].Binding),
				}
				frames = frames[:len(frames)-1]
				continue
			}
			if j := indirect; j >= 0 {
				e := node.code.IndirectExports[j]
				imported := node.requested[e.Request]
				if e.All || e.DeferAll || e.Source {
					ret = Resolution[M]{
						Kind:    Found,
						Module:  imported.module,
						Binding: BindingNamespace,
					}
					switch {
					case e.DeferAll:
						ret.Binding = BindingDeferredNamespace
					case e.Source:
						ret.Binding = BindingSource
					}
					frames = frames[:len(frames)-1]
					continue
				}
				// The result of the frame is that of the imported module.
				*fr = frame{
					node: imported,
					name: e.ImportName,
					star: -1,
				}
				continue
			}
			if fr.name == "default" {
				// A default export cannot be provided by an export * from.
				ret = Resolution[M]{}
				frames = frames[:len(frames)-1]
				continue
			}
			fr.star = 0
			fr.found = Resolution[M]{}
		} else {
			// The star export fr.star resolved to ret.
			if ret.Kind == Ambiguous {
				frames = frames[:len(frames)-1]
				continue
			}
			if ret.Kind == Found {
				if fr.found.Kind == nullResolution {
					fr.found = ret
				} else if ret.Module != fr.found.Module || ret.Binding != fr.found.Binding {
					ret = Resolution[M]{Kind: Ambiguous}
					frames = frames[:len(frames)-1]
					continue
				}
			}
			fr.star++
		}
		if fr.star < len(node.code.StarExports) {
			frames = append(frames, frame{
				node: node.requested[node.code.StarExports[fr.star]],
				name: fr.name,
				star: -1,
			})
			continue
		}
		ret = fr.found
		frames = frames[:len(frames)-1]
	}
	return ret
}

// exportedNames implements GetExportedNames for the module of n.
func (n *Node[M]) exportedNames(poller poll.Poller, pacer *poll.Pacer) []string {
	if !n.isSourceText() {
		return n.syntheticExportNames
	}
	visited := map[*Node[M]]bool{}
	seen := map[string]bool{}
	var names []string
	add := func(name string, root bool) {
		pacer.Steps(poller, pollStep)
		if (root || name != "default") && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	stack := []*Node[M]{n}
	for len(stack) > 0 {
		pacer.Steps(poller, pollStep)
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if visited[node] {
			continue
		}
		visited[node] = true
		root := node == n
		if !node.isSourceText() {
			for _, name := range node.syntheticExportNames {
				add(name, root)
			}
			continue
		}
		for _, e := range node.code.LocalExports {
			add(e.Name, root)
		}
		for _, e := range node.code.IndirectExports {
			add(e.Name, root)
		}
		for _, r := range slices.Backward(node.code.StarExports) {
			pacer.Steps(poller, pollStep)
			stack = append(stack, node.requested[r])
		}
	}
	return names
}

// Export is a name that a module exports and the binding that it resolves to.
type Export[M comparable] struct {
	Name       string
	Resolution Resolution[M]
}

// Exports returns the exported names of the module of n that resolve to a binding, sorted in code
// unit order.
func (n *Node[M]) Exports(poller poll.Poller) []Export[M] {
	var pacer poll.Pacer
	var exports []Export[M]
	names := n.exportedNames(poller, &pacer)
	var star map[string]Resolution[M]
	if len(names) >= minStarTable && n.isSourceText() && len(n.code.StarExports) > 0 {
		star = n.starTable(poller, &pacer)
	}
	for _, name := range names {
		pacer.Steps(poller, pollStep)
		var r Resolution[M]
		if star != nil && !n.hasOwnExport(poller, &pacer, name) {
			// The default export is never provided by a star export, so name is not "default".
			r = star[name]
		} else {
			r = n.resolveExport(poller, &pacer, name)
		}
		if r.Kind == Found {
			exports = append(exports, Export[M]{
				Name:       name,
				Resolution: r,
			})
		}
	}
	slices.SortFunc(exports, func(a, b Export[M]) int {
		pacer.Steps(poller, pollStep)
		return wtf8.Compare(poller, wtf8.String(a.Name), wtf8.String(b.Name))
	})
	return exports
}

// minStarTable is the number of export names from which Exports resolves the names that star
// exports provide all at once.
const minStarTable = 32

// starTable returns what ResolveExport gives for each name that the star exports of the module
// of n provide: the names that it lacks resolve to null. It returns nil when the modules that
// star exports reach from n form a cycle, which the table cannot represent.
func (n *Node[M]) starTable(poller poll.Poller, pacer *poll.Pacer) map[string]Resolution[M] {
	// parents counts the star exports of the reached modules that refer to each module, and post
	// lists the reached modules after the modules that their star exports refer to.
	parents := map[*Node[M]]int{}
	var post []*Node[M]
	const (
		visiting = 1
		visited  = 2
	)
	state := map[*Node[M]]int8{n: visiting}
	type frame struct {
		node *Node[M]
		i    int
	}
	frames := []frame{{node: n}}
	for len(frames) > 0 {
		pacer.Steps(poller, pollStep)
		fr := &frames[len(frames)-1]
		node := fr.node
		if !node.isSourceText() || fr.i == len(node.code.StarExports) {
			state[node] = visited
			post = append(post, node)
			frames = frames[:len(frames)-1]
			continue
		}
		dep := node.requested[node.code.StarExports[fr.i]]
		fr.i++
		parents[dep]++
		switch state[dep] {
		case visiting:
			return nil
		case 0:
			state[dep] = visiting
			frames = append(frames, frame{node: dep})
		}
	}

	// provided holds, for each module that another module's star exports refer to and still
	// need, the resolutions of the names that it provides to them.
	provided := map[*Node[M]]map[string]Resolution[M]{}
	for _, node := range post {
		pacer.Steps(poller, pollStep)
		var t map[string]Resolution[M]
		if node.isSourceText() {
			for _, r := range node.code.StarExports {
				pacer.Steps(poller, pollStep)
				t = mergeStarTable(poller, t, provided, parents, node.requested[r], pacer)
			}
		}
		if node == n {
			return t
		}
		if !node.isSourceText() {
			for binding, name := range node.syntheticExportNames {
				pacer.Steps(poller, pollStep)
				if name != "default" {
					t = setStarEntry(t, name, Resolution[M]{
						Kind:    Found,
						Module:  node.module,
						Binding: binding,
					})
				}
			}
			if t != nil {
				provided[node] = t
			}
			continue
		}
		// The own exports of node hide those of its star exports.
		for _, e := range node.code.LocalExports {
			pacer.Steps(poller, pollStep)
			if e.Name != "default" {
				t = setStarEntry(t, e.Name, Resolution[M]{
					Kind:    Found,
					Module:  node.module,
					Binding: int(e.Binding),
				})
			}
		}
		for _, e := range node.code.IndirectExports {
			pacer.Steps(poller, pollStep)
			if e.Name != "default" {
				t = setStarEntry(t, e.Name, node.resolveExport(poller, pacer, e.Name))
			}
		}
		provided[node] = t
	}
	panic("not reached")
}

// setStarEntry sets the resolution r of name in the table t, creating t when it is nil, and
// returns t. A null resolution removes name.
func setStarEntry[M comparable](t map[string]Resolution[M], name string, r Resolution[M]) map[string]Resolution[M] {
	if r.Kind == nullResolution {
		delete(t, name)
		return t
	}
	if t == nil {
		t = map[string]Resolution[M]{}
	}
	t[name] = r
	return t
}

// mergeStarTable merges the table that dep provides into t by the rules of the star exports of
// ResolveExport, and returns the merged table. The table of dep is taken over by the last module
// that needs it.
func mergeStarTable[M comparable](poller poll.Poller, t map[string]Resolution[M], provided map[*Node[M]]map[string]Resolution[M], parents map[*Node[M]]int, dep *Node[M], pacer *poll.Pacer) map[string]Resolution[M] {
	d := provided[dep]
	parents[dep]--
	last := parents[dep] == 0
	if last {
		delete(provided, dep)
	}
	if t == nil && last {
		return d
	}
	for name, r := range d {
		pacer.Steps(poller, pollStep)
		cur, ok := t[name]
		switch {
		case !ok:
			if t == nil {
				t = map[string]Resolution[M]{}
			}
			t[name] = r
		case cur.Kind == Ambiguous:
		case r.Kind == Ambiguous || r.Module != cur.Module || r.Binding != cur.Binding:
			t[name] = Resolution[M]{Kind: Ambiguous}
		}
	}
	return t
}
